package main

import "testing"

func TestClean(t *testing.T) {
	for raw, want := range map[string]string{
		"Um, I I think the the plan is, uh, fine.": "I think the plan is, fine.",
		"Okay, um, here it is, uh.":                "Okay, here it is.",
		"Uh, hmm, okay.":                           "Okay.",
		"Hello there er friend":                    "Hello there friend",
		"Go. Go now, Parakeet, i.e. Q3.":           "Go. Go now, Parakeet, i.e. Q3.",
	} {
		if got := clean(raw); got != want {
			t.Errorf("clean(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestChunks(t *testing.T) {
	for _, seconds := range []int{1, 30, 50, 95, 600} {
		s := make([]float32, seconds*sampleRate)
		total := 0
		for _, c := range chunks(s) {
			if len(c) > 36*sampleRate || (seconds > 36 && len(c) < 15*sampleRate) {
				t.Errorf("%d s: chunk of %d samples", seconds, len(c))
			}
			total += len(c)
		}
		if total != len(s) {
			t.Errorf("%d s: chunks cover %d of %d samples", seconds, total, len(s))
		}
	}
}
