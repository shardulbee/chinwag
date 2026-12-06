package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
)

const (
	sampleRate = 16_000
	maxSeconds = 30 * 60
)

var extensions = map[string]string{
	"audio/aac": "aac", "audio/flac": "flac", "audio/mp4": "m4a", "audio/mpeg": "mp3", "audio/ogg": "ogg",
	"audio/opus": "opus", "audio/wav": "wav", "audio/webm": "webm", "audio/x-caf": "caf", "audio/x-flac": "flac",
	"audio/x-m4a": "m4a",
}

// decode converts an upload to 16 kHz mono samples with macOS's afconvert.
func decode(data []byte, mime string) ([]float32, error) {
	ext, ok := extensions[mime]
	if !ok {
		return nil, fmt.Errorf("unsupported audio type %q", mime)
	}
	dir, err := os.MkdirTemp("", "chinwag-decode-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "input."+ext), filepath.Join(dir, "decoded.wav")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, err
	}
	if err := exec.Command("/usr/bin/afconvert", in, "-f", "WAVE", "-d", "LEI16@16000", "-c", "1", out).Run(); err != nil {
		return nil, fmt.Errorf("audio conversion failed: %v", err)
	}
	wav, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	pcm, err := wavData(wav)
	if err != nil {
		return nil, err
	}
	if len(pcm)/2 > maxSeconds*sampleRate {
		return nil, errors.New("audio recording exceeds the 30 minute limit")
	}
	return samples(pcm), nil
}

// wavData returns the data chunk of the WAV afconvert wrote.
func wavData(b []byte) ([]byte, error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errors.New("decoded audio was not a WAV file")
	}
	for i := 12; i+8 <= len(b); {
		id, size := string(b[i:i+4]), int(binary.LittleEndian.Uint32(b[i+4:]))
		start, end := i+8, i+8+size
		if end > len(b) {
			break
		}
		if id == "data" && size >= 2 {
			return b[start : end-size%2], nil
		}
		i = end + size%2
	}
	return nil, errors.New("decoded audio contained no samples")
}

func samples(pcm []byte) []float32 {
	out := make([]float32, len(pcm)/2)
	for i := range out {
		out[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
	}
	return out
}

// chunks splits audio into 15–36 s pieces near 30 s, cutting at the quietest 0.1 s within 6 s of each target.
func chunks(s []float32) [][]float32 {
	n := len(s)
	count := max(1, int(float64(n)/sampleRate/30+0.5), (n+36*sampleRate-1)/(36*sampleRate))
	if count == 1 {
		return [][]float32{s}
	}
	const frame = sampleRate / 100
	frames := (n + frame - 1) / frame
	energy := make([]float64, frames+1) // prefix sums of mean squared amplitude per 10 ms frame
	for f := 0; f < frames; f++ {
		a, b := f*frame, min(n, (f+1)*frame)
		sum := 0.0
		for _, v := range s[a:b] {
			x := float64(v) * 32768
			sum += x * x
		}
		energy[f+1] = energy[f] + sum/float64(b-a)
	}
	bounds, start := []int{0}, 0
	for remaining := count; remaining > 1; remaining-- {
		target := start + (n-start+remaining/2)/remaining
		lower := max(start+15*sampleRate, n-(remaining-1)*36*sampleRate, target-6*sampleRate)
		upper := min(start+36*sampleRate, n-(remaining-1)*15*sampleRate, target+6*sampleRate)
		best, bestEnergy, bestDistance := (lower+frame-1)/frame, math.MaxFloat64, math.MaxInt
		for f := (lower + frame - 1) / frame; f <= upper/frame; f++ {
			a, b := max(0, f-5), min(frames, f+5)
			e, d := (energy[b]-energy[a])/float64(b-a), abs(f*frame-target)
			if e < bestEnergy || (e == bestEnergy && d < bestDistance) {
				best, bestEnergy, bestDistance = f, e, d
			}
		}
		start = best * frame
		bounds = append(bounds, start)
	}
	bounds = append(bounds, n)
	out := make([][]float32, 0, count)
	for i := 1; i < len(bounds); i++ {
		out = append(out, s[bounds[i-1]:bounds[i]])
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
