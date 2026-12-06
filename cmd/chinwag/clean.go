package main

import (
	"regexp"
	"strings"
	"unicode"
)

var filler = regexp.MustCompile(`^(u+m+|u+h+|e+r+|a+h+|h+m+)$`)

func isPunct(r rune) bool { return unicode.IsPunct(r) }

func endsSentence(word string) bool { return strings.ContainsAny(word[len(word)-1:], ".?!") }

// clean drops spoken fillers and immediate word repeats while keeping the model's punctuation and casing.
func clean(text string) string {
	var kept []string
	capitalizeNext := false
	for _, token := range strings.Fields(text) {
		core := strings.ToLower(strings.TrimFunc(token, isPunct))
		trailing := token[len(strings.TrimRightFunc(token, isPunct)):]
		sentenceStart := len(kept) == 0 || endsSentence(kept[len(kept)-1])
		if filler.MatchString(core) {
			if sentenceStart && unicode.IsUpper([]rune(token)[0]) {
				capitalizeNext = true
			}
			// A filler that ended a sentence hands its terminal mark to the previous word.
			if i := strings.LastIndexAny(trailing, ".?!"); i >= 0 && len(kept) > 0 && !endsSentence(kept[len(kept)-1]) {
				last := strings.TrimSuffix(kept[len(kept)-1], ",")
				kept[len(kept)-1] = last + trailing[i:i+1]
			}
			continue
		}
		if n := len(kept); n > 0 {
			last := kept[n-1]
			lastRunes := []rune(last)
			if !isPunct(lastRunes[len(lastRunes)-1]) && strings.IndexFunc(core, unicode.IsLetter) >= 0 &&
				strings.ToLower(strings.TrimFunc(last, isPunct)) == core {
				kept[n-1] = last + trailing
				continue
			}
		}
		if capitalizeNext {
			r := []rune(token)
			token = string(unicode.ToUpper(r[0])) + string(r[1:])
		}
		kept = append(kept, token)
		capitalizeNext = false
	}
	return strings.Join(kept, " ")
}
