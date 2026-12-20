// Chinwag: Parakeet and Cohere speech to text on Apple Metal. It joins the tailnet as its own node and serves
// https://<hostname>.<tailnet>.ts.net, and also 127.0.0.1:<port> on the Mac. Run by launchd (Homelab's Turbogadget config).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/coder/websocket"
	"tailscale.com/tsnet"

	"github.com/shardulbee/chinwag/internal/transcribe"
)

const maxUpload = 25 << 20

// libDir holds transcribe.cpp's ggml backend libraries; package.nix sets it.
var libDir string

func main() {
	port := flag.String("port", "3212", "loopback port")
	hostname := flag.String("hostname", "chinwag", "tailnet node name; empty serves loopback only")
	home, _ := os.UserHomeDir()
	flag.StringVar(&dataDir, "data", filepath.Join(home, ".local/share/chinwag"), "where models, the tailnet node, notes and kept dictations live")
	flag.StringVar(&cleanupURL, "cleanup-url", "https://maitre.li-werner.ts.net/fireworks/v1/chat/completions", "the chat completions endpoint that cleans up dictate's text")
	flag.StringVar(&cleanupModel, "cleanup-model", "accounts/fireworks/routers/deepseek-v4p1-flash-1017-ultrafast", "its model")
	flag.IntVar(&keepDays, "keep-days", 30, "days to keep each dictation's audio and text; 0 keeps none")
	flag.Parse()
	data := dataDir
	for _, s := range specs {
		go prepare(s, filepath.Join(data, "models"), libDir)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"models": catalog(false)})
	})
	for _, path := range []string{"/v1/models", "/v1/live/models"} {
		mux.HandleFunc(path, models(path == "/v1/live/models"))
	}
	mux.HandleFunc("POST /v1/audio/transcriptions", batch)
	for _, name := range []string{"vocabulary", "style"} {
		mux.HandleFunc("GET /v1/"+name, notes(name))
		mux.HandleFunc("PUT /v1/"+name, notes(name))
	}
	mux.HandleFunc("POST /v1/vocabulary", notes("vocabulary"))
	mux.HandleFunc("GET /v1/dictations", dictations)
	mux.Handle("GET /v1/dictations/", http.StripPrefix("/v1/dictations/", http.FileServer(http.Dir(filepath.Join(dataDir, "dictations")))))
	mux.HandleFunc("GET /v1/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, openapi)
	})
	mux.HandleFunc("GET /v1/live", live)

	local, err := net.Listen("tcp", "127.0.0.1:"+*port)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("serving on 127.0.0.1:%s", *port)
	if *hostname == "" {
		log.Fatal(http.Serve(local, mux))
	}
	go func() { log.Fatal(http.Serve(local, mux)) }()
	// The first start prints a login URL here; open it once to add the node to the tailnet.
	ts := &tsnet.Server{Hostname: *hostname, Dir: filepath.Join(data, "tailnet"), Logf: func(string, ...any) {}}
	tailnet, err := ts.ListenTLS("tcp", ":443")
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("serving on the tailnet as %s", *hostname)
	log.Fatal(http.Serve(tailnet, mux))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, message string) {
	kind := "invalid_request_error"
	if status >= 500 {
		kind = "server_error"
	}
	writeJSON(w, status, map[string]any{"error": map[string]string{"message": message, "type": kind}})
}

// models serves the catalog; browsers may read it.
func models(liveOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		switch r.Method {
		case "OPTIONS":
			w.WriteHeader(204)
		case "GET":
			writeJSON(w, 200, map[string]any{"object": "list", "data": catalog(liveOnly)})
		default:
			fail(w, 405, "method not allowed")
		}
	}
}

// batch is OpenAI's POST /v1/audio/transcriptions: multipart file, model (?model= wins), language, response_format,
// and for dictate (as Function's API has them) context and keyterms[].
func batch(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
		fail(w, 403, "browser requests are not allowed")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+1<<20)
	if err := r.ParseMultipartForm(maxUpload + 1<<20); err != nil {
		fail(w, 400, "request body must be multipart form data with an audio file of at most 25 MB")
		return
	}
	id := r.FormValue("model")
	if q, ok := r.URL.Query()["model"]; ok {
		if len(q) != 1 {
			fail(w, 400, "duplicate model query")
			return
		}
		id = q[0]
	} else if _, sent := r.MultipartForm.Value["model"]; !sent {
		id = parakeet.ID
	}
	if id == "whisper-1" {
		id = parakeet.ID
	}
	var s *spec
	for i := range specs {
		if specs[i].ID == id || (id == dictateID && specs[i].ID == cohere.ID) {
			s = &specs[i]
		}
	}
	if s == nil {
		fail(w, 400, "unknown batch model; see /v1/models")
		return
	}
	m, why := model(s.ID)
	if m == nil {
		fail(w, 503, why)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "file must contain exactly one audio upload")
		return
	}
	defer file.Close()
	audio, err := io.ReadAll(file)
	if err != nil || len(audio) == 0 {
		fail(w, 400, "audio upload was empty")
		return
	}
	mimeType, _, _ := mime.ParseMediaType(header.Header.Get("Content-Type"))
	pcm, err := decode(audio, mimeType)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	language := r.FormValue("language")
	if language == "" {
		language = s.Language
	}
	rec := record{Time: time.Now(), Model: id, Mode: "batch", Seconds: float64(len(pcm)) / sampleRate,
		hints: hints{Context: r.FormValue("context"), Keyterms: r.MultipartForm.Value["keyterms[]"]}}
	text, err := whole(m, pcm, language)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	rec.Raw, rec.SpeechMS = text, time.Since(rec.Time).Milliseconds()
	if text == "" {
		fail(w, 422, "no speech was detected")
		return
	}
	if id == dictateID {
		began := time.Now()
		text, err = polish(r.Context(), text, rec.hints)
		rec.CleanupMS = time.Since(began).Milliseconds()
	}
	if rec.Text = text; err != nil {
		rec.Error = err.Error()
	}
	keep(rec, pcm)
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	switch r.FormValue("response_format") {
	case "text":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, text+"\n")
	case "verbose_json":
		writeJSON(w, 200, map[string]any{"text": text, "language": r.FormValue("language"),
			"duration": float64(len(pcm)) / sampleRate})
	default:
		writeJSON(w, 200, map[string]string{"text": text})
	}
}

// whole transcribes a finished clip in one pass.
func whole(m *transcribe.Model, pcm []float32, language string) (string, error) {
	all := chunks(pcm)
	var parts []string
	for i := 0; i < len(all); i += transcribe.MaxBatch {
		texts, err := m.Batch(all[i:min(len(all), i+transcribe.MaxBatch)], language)
		if err != nil {
			return "", err
		}
		for _, t := range texts {
			if t = strings.TrimSpace(t); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return clean(strings.Join(parts, " ")), nil
}

// live is the WebSocket /v1/live?model=: binary 16 kHz mono PCM16 LE frames, then {"type":"end"}. It sends
// {"type":"partial","text"} as the transcript changes, then one {"type":"final","text"} and closes, or one
// {"type":"error","message"}. Browsers (Choux) may connect. dictate sends no partials: it transcribes the whole clip
// at the end, which hears more than the stream does, and reads the hints of a
// {"type":"session.update","context","keyterms"} sent any time before the end.
func live(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	ctx := r.Context()
	send := func(v map[string]string) { b, _ := json.Marshal(v); c.Write(ctx, websocket.MessageText, b) }
	stop := func(code websocket.StatusCode, message string) {
		send(map[string]string{"type": "error", "message": message})
		c.Close(code, "")
	}
	id := r.URL.Query().Get("model")
	if id == "" {
		id = parakeet.ID
	}
	if id != parakeet.ID && id != dictateID {
		stop(websocket.StatusPolicyViolation, "unknown live model "+id+"; see /v1/live/models")
		return
	}
	speech := parakeet
	if id == dictateID {
		speech = cohere
	}
	m, why := model(speech.ID)
	if m == nil {
		stop(websocket.StatusPolicyViolation, why)
		return
	}
	var stream *transcribe.Stream
	defer func() {
		if stream != nil {
			stream.Close()
		}
	}()
	last := ""
	rec := record{Time: time.Now(), Model: id, Mode: "live"}
	var heard []float32
	for {
		read, cancel := context.WithTimeout(ctx, 30*time.Second)
		kind, msg, err := c.Read(read)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) {
			stop(websocket.StatusPolicyViolation, "the live stream was idle for 30 seconds")
			return
		}
		if err != nil {
			return
		}
		if kind == websocket.MessageBinary {
			if len(msg) == 0 || len(msg)%2 != 0 {
				stop(websocket.StatusUnsupportedData, "expected nonempty 16 kHz mono PCM16 little-endian frames")
				return
			}
			if id == dictateID {
				heard = append(heard, samples(msg)...)
				continue
			}
			if stream == nil {
				if stream, err = m.Stream(parakeet.Language); err != nil {
					stop(websocket.StatusInternalError, err.Error())
					return
				}
			}
			piece := samples(msg)
			heard = append(heard, piece...)
			text, err := stream.Feed(piece)
			if err != nil {
				stop(websocket.StatusInternalError, err.Error())
				return
			}
			if text = clean(text); text != "" && text != last {
				last = text
				send(map[string]string{"type": "partial", "text": text})
			}
			continue
		}
		var control struct {
			Type string
			hints
		}
		if json.Unmarshal(msg, &control) == nil && control.Type == "session.update" {
			rec.hints = control.hints
			continue
		}
		if json.Unmarshal(msg, &control) != nil || control.Type != "end" {
			stop(websocket.StatusUnsupportedData, `expected {"type":"end"}`)
			return
		}
		ended := time.Now()
		final := ""
		if stream != nil {
			final, err = stream.Finish()
			final = clean(final)
		} else if len(heard) > 0 {
			final, err = whole(m, heard, speech.Language)
		}
		if err != nil {
			stop(websocket.StatusInternalError, err.Error())
			return
		}
		rec.Raw, rec.Seconds, rec.SpeechMS = final, float64(len(heard))/sampleRate, time.Since(ended).Milliseconds()
		if id == dictateID && final != "" {
			final, err = polish(ctx, final, rec.hints)
			rec.CleanupMS = time.Since(ended).Milliseconds() - rec.SpeechMS
		}
		if rec.Text = final; err != nil {
			rec.Error = err.Error()
		}
		keep(rec, heard)
		if err != nil {
			stop(websocket.StatusInternalError, err.Error())
			return
		}
		send(map[string]string{"type": "final", "text": final})
		c.Close(websocket.StatusNormalClosure, "")
		return
	}
}
