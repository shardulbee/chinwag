// Package transcribe calls transcribe.cpp (artifacts/transcribe-native-macos-arm64-metal) on Apple Metal.
package transcribe

/*
#cgo CFLAGS: -I${SRCDIR}
#cgo LDFLAGS: -L${SRCDIR}/../../artifacts/transcribe-native-macos-arm64-metal -ltranscribe
#include "parakeet.h"
#include <stdlib.h>

static int cw_init(const char * libs) {
    transcribe_log_set(NULL, NULL);
    return transcribe_init_backends(libs);
}

static int cw_load(const char * path, struct transcribe_model ** out) {
    struct transcribe_model_load_params p;
    transcribe_model_load_params_init(&p);
    p.backend = TRANSCRIBE_BACKEND_METAL;
    return transcribe_model_load_file(path, &p, out);
}

static void cw_run_params(struct transcribe_run_params * run, const char * language) {
    transcribe_run_params_init(run);
    run->timestamps = TRANSCRIBE_TIMESTAMPS_NONE;
    run->language = language;
}

// Runs count chunks laid end to end in samples; texts[i] is valid until the session is freed.
static int cw_batch(struct transcribe_session * session, const float * samples, const int * lengths, int count,
                    const char * language, const char ** texts) {
    const float * chunks[6];
    for (int i = 0, offset = 0; i < count; offset += lengths[i++]) chunks[i] = samples + offset;
    struct transcribe_run_params run;
    cw_run_params(&run, language);
    int status = transcribe_run_batch(session, chunks, lengths, count, &run);
    for (int i = 0; status == TRANSCRIBE_OK && i < count; i++) {
        status = transcribe_batch_status(session, i);
        texts[i] = transcribe_batch_full_text(session, i);
    }
    return status;
}

// Parakeet Unified's (left, chunk, right) = 5.6 s / 0.56 s / 0.56 s: first words after 1.12 s and updates every
// 0.56 s instead of the 2.08 s / 1.04 s default, at the same published WER (1.40% vs 1.44%).
static int cw_stream_begin(struct transcribe_model * model, struct transcribe_session * session, const char * language) {
    struct transcribe_run_params run;
    cw_run_params(&run, language);
    struct transcribe_parakeet_buffered_stream_ext buffered;
    transcribe_parakeet_buffered_stream_ext_init(&buffered);
    buffered.left_ms = 5600; buffered.chunk_ms = 560; buffered.right_ms = 560;
    struct transcribe_stream_params stream;
    transcribe_stream_params_init(&stream);
    if (transcribe_model_accepts_ext_kind(model, TRANSCRIBE_EXT_SLOT_STREAM, TRANSCRIBE_EXT_KIND_PARAKEET_BUFFERED_STREAM))
        stream.family = &buffered.ext;
    return transcribe_stream_begin(session, &run, &stream);
}

static int cw_session(struct transcribe_model * model, struct transcribe_session ** out) {
    struct transcribe_session_params p;
    transcribe_session_params_init(&p);
    return transcribe_session_init(model, &p, out);
}
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"
)

// MaxBatch is how many chunks one Batch call takes.
const MaxBatch = 6

// compute serializes every call into transcribe.cpp: it allows one compute call per model at a time, and all
// models share the GPU anyway. Live sessions interleave here between their feeds.
var compute sync.Mutex

type Model struct{ p *C.struct_transcribe_model }

func fail(action string, status C.int) error {
	return fmt.Errorf("%s: %s (status %d)", action, C.GoString(C.transcribe_status_string(status)), int(status))
}

func cstring(s string) *C.char { // nil for "", so the model picks the language
	if s == "" {
		return nil
	}
	return C.CString(s)
}

var initOnce sync.Once

// Load reads a GGUF model; libs is the directory holding the ggml backend libraries.
func Load(libs, path string) (*Model, error) {
	cl, cp := C.CString(libs), C.CString(path)
	defer C.free(unsafe.Pointer(cl))
	defer C.free(unsafe.Pointer(cp))
	compute.Lock()
	defer compute.Unlock()
	var err error
	initOnce.Do(func() {
		if s := C.cw_init(cl); s != C.TRANSCRIBE_OK {
			err = fail("initialize backends in "+libs, s)
		}
	})
	if err != nil {
		return nil, err
	}
	var m *C.struct_transcribe_model
	if s := C.cw_load(cp, &m); s != C.TRANSCRIBE_OK {
		return nil, fail("load "+path, s)
	}
	return &Model{m}, nil
}

// Batch transcribes up to MaxBatch chunks of 16 kHz mono samples, one text per chunk.
func (m *Model) Batch(chunks [][]float32, language string) ([]string, error) {
	var all []float32
	lengths := make([]C.int, len(chunks))
	for i, c := range chunks {
		all = append(all, c...)
		lengths[i] = C.int(len(c))
	}
	cl := cstring(language)
	defer C.free(unsafe.Pointer(cl))
	compute.Lock()
	defer compute.Unlock()
	var session *C.struct_transcribe_session
	if s := C.cw_session(m.p, &session); s != C.TRANSCRIBE_OK {
		return nil, fail("create session", s)
	}
	defer C.transcribe_session_free(session)
	texts := make([]*C.char, len(chunks))
	if s := C.cw_batch(session, (*C.float)(&all[0]), &lengths[0], C.int(len(chunks)), cl, &texts[0]); s != C.TRANSCRIBE_OK {
		return nil, fail("transcribe", s)
	}
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = C.GoString(t)
	}
	return out, nil
}

// Stream is one live transcript; Close it when done.
type Stream struct {
	session  *C.struct_transcribe_session
	language *C.char
}

func (m *Model) Stream(language string) (*Stream, error) {
	compute.Lock()
	defer compute.Unlock()
	s := &Stream{language: cstring(language)}
	if st := C.cw_session(m.p, &s.session); st != C.TRANSCRIBE_OK {
		return nil, fail("create live session", st)
	}
	if st := C.cw_stream_begin(m.p, s.session, s.language); st != C.TRANSCRIBE_OK {
		s.close()
		return nil, fail("begin live stream", st)
	}
	return s, nil
}

// Feed adds samples and returns the whole transcript so far.
func (s *Stream) Feed(samples []float32) (string, error) {
	compute.Lock()
	defer compute.Unlock()
	if st := C.transcribe_stream_feed(s.session, (*C.float)(&samples[0]), C.int(len(samples)), nil); st != C.TRANSCRIBE_OK {
		return "", fail("transcribe live audio", C.int(st))
	}
	return C.GoString(C.transcribe_full_text(s.session)), nil
}

// Finish flushes the stream and returns the final transcript.
func (s *Stream) Finish() (string, error) {
	compute.Lock()
	defer compute.Unlock()
	if st := C.transcribe_stream_finalize(s.session, nil); st != C.TRANSCRIBE_OK {
		return "", fail("finalize live audio", C.int(st))
	}
	return C.GoString(C.transcribe_full_text(s.session)), nil
}

func (s *Stream) Close() {
	compute.Lock()
	defer compute.Unlock()
	s.close()
}

func (s *Stream) close() {
	C.transcribe_session_free(s.session)
	C.free(unsafe.Pointer(s.language))
}
