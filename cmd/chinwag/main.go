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
	flag.Parse()
	home, _ := os.UserHomeDir()
	data := filepath.Join(home, ".local/share/chinwag")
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

// batch is OpenAI's POST /v1/audio/transcriptions: multipart file, model (?model= wins), language, response_format.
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
		if specs[i].ID == id {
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
	all := chunks(pcm)
	var parts []string
	for i := 0; i < len(all); i += transcribe.MaxBatch {
		texts, err := m.Batch(all[i:min(len(all), i+transcribe.MaxBatch)], language)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		for _, t := range texts {
			if t = strings.TrimSpace(t); t != "" {
				parts = append(parts, t)
			}
		}
	}
	text := clean(strings.Join(parts, " "))
	if text == "" {
		fail(w, 422, "no speech was detected")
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

// live is the WebSocket /v1/live?model=: binary 16 kHz mono PCM16 LE frames, then {"type":"end"}. It sends
// {"type":"partial","text"} as the transcript changes, then one {"type":"final","text"} and closes, or one
// {"type":"error","message"}. Browsers (Choux) may connect.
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
	if id != parakeet.ID {
		stop(websocket.StatusPolicyViolation, "unknown live model "+id+"; see /v1/live/models")
		return
	}
	m, why := model(id)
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
			if stream == nil {
				if stream, err = m.Stream(parakeet.Language); err != nil {
					stop(websocket.StatusInternalError, err.Error())
					return
				}
			}
			text, err := stream.Feed(samples(msg))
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
		var control struct{ Type string }
		if json.Unmarshal(msg, &control) != nil || control.Type != "end" {
			stop(websocket.StatusUnsupportedData, `expected {"type":"end"}`)
			return
		}
		final := ""
		if stream != nil {
			if final, err = stream.Finish(); err != nil {
				stop(websocket.StatusInternalError, err.Error())
				return
			}
		}
		send(map[string]string{"type": "final", "text": clean(final)})
		c.Close(websocket.StatusNormalClosure, "")
		return
	}
}
