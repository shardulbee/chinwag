package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shardulbee/chinwag/internal/transcribe"
)

type spec struct {
	ID, Name, File, SHA, URL, Language string
	Bytes                              int64
	Live                               bool
}

var (
	parakeet = spec{ID: "parakeet-unified-en-0.6b", Name: "Parakeet Unified 0.6B · Q8", Live: true, Language: "en",
		File: "parakeet-unified-en-0.6b-Q8_0.gguf", Bytes: 731_357_568,
		SHA: "4b50b6dd862bf6e346929aaf4f5eaacec003bfa3f56462d6c874b41ef2f38795",
		URL: "https://huggingface.co/handy-computer/parakeet-unified-en-0.6b-gguf/resolve/843b1b175ace04f5a89d379c79e2518c0d065b25/parakeet-unified-en-0.6b-Q8_0.gguf?download=true"}
	cohere = spec{ID: "cohere-transcribe-03-2026-Q4_K_M", Name: "Cohere Transcribe 03-2026 · Q4",
		File: "cohere-transcribe-03-2026-Q4_K_M.gguf", Bytes: 1_558_162_944,
		SHA: "0ea56826d8bd5d74b7143a4a04e022dc1bb75452cfae49d98b6acb0c1d16a1fb",
		URL: "https://huggingface.co/handy-computer/cohere-transcribe-03-2026-gguf/resolve/dfa4adebb64f3076b7b6b90b721275cc069cb421/cohere-transcribe-03-2026-Q4_K_M.gguf?download=true"}
	specs = []spec{parakeet, cohere}
)

var (
	mu     sync.Mutex
	loaded = map[string]*transcribe.Model{}
	states = map[string]string{} // loading, ready or error
	errs   = map[string]string{}
)

// prepare downloads a model if its verified file is missing (retrying a minute later on failure), then loads it.
func prepare(s spec, dir, libs string) {
	path := filepath.Join(dir, s.File)
	for {
		err := install(s, path)
		if err == nil {
			break
		}
		log.Printf("model %s: %v; retrying in 60 s", s.ID, err)
		time.Sleep(time.Minute)
	}
	m, err := transcribe.Load(libs, path)
	mu.Lock()
	defer mu.Unlock()
	if err != nil {
		states[s.ID], errs[s.ID] = "error", err.Error()
		log.Printf("model %s: %v", s.ID, err)
		return
	}
	loaded[s.ID], states[s.ID] = m, "ready"
	log.Printf("model %s: ready", s.ID)
}

// install leaves the model at path with a .sha256 marker; a file of the right size is kept if its hash matches.
func install(s spec, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	marker := path + ".sha256"
	saved, _ := os.ReadFile(marker)
	if info, err := os.Stat(path); err == nil && info.Size() == s.Bytes {
		if strings.TrimSpace(string(saved)) == s.SHA {
			return nil
		}
		if sum, err := digest(path); err == nil && sum == s.SHA {
			return os.WriteFile(marker, []byte(s.SHA), 0o600)
		}
	}
	log.Printf("model %s: downloading %d MB", s.ID, s.Bytes/1_000_000)
	os.Remove(marker)
	res, err := http.Get(s.URL)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("download: %s", res.Status)
	}
	tmp := path + ".download"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), res.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if sum := hex.EncodeToString(h.Sum(nil)); n != s.Bytes || sum != s.SHA {
		return fmt.Errorf("download was %d bytes with SHA-256 %s", n, sum)
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return os.WriteFile(marker, []byte(s.SHA), 0o600)
}

func digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// model returns a loaded model, or the message for a 503.
func model(id string) (*transcribe.Model, string) {
	mu.Lock()
	defer mu.Unlock()
	if m := loaded[id]; m != nil {
		return m, ""
	}
	if e := errs[id]; e != "" {
		return nil, e
	}
	return nil, "the model " + id + " is still loading"
}

func catalog(liveOnly bool) []map[string]any {
	mu.Lock()
	defer mu.Unlock()
	out := []map[string]any{}
	for _, s := range specs {
		if liveOnly && !s.Live {
			continue
		}
		modes := []string{"batch"}
		if s.Live {
			modes = []string{"live", "batch"}
		}
		state := states[s.ID]
		if state == "" {
			state = "loading"
		}
		out = append(out, map[string]any{"id": s.ID, "name": s.Name, "modes": modes, "state": state, "default": s.ID == parakeet.ID})
		if s.ID == parakeet.ID { // dictate is live too, on Cohere
			if state = states[cohere.ID]; state == "" {
				state = "loading"
			}
			out = append(out, map[string]any{"id": dictateID, "name": "Sharkey", "modes": modes, "state": state, "default": false})
		}
	}
	return out
}
