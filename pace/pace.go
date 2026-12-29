// Package pace says how long a narrator takes to read something out, measured
// from a recording of the narrator and not from a words-a-minute rule.
package pace

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"strings"
	"unicode"
)

// Pace is a reading, as three costs in seconds: one for each letter, one
// for each comma or other short stop, and one for each sentence, which is
// the breath and the pause around it.
type Pace struct {
	Letter, Comma, Sentence float64
}

// Sentence is one sentence she read, and how long until the next began.
type Sentence struct {
	Text    string
	Seconds float64
}

// digit is how many letters a digit is worth when it is said aloud: "7" is
// "seven", "40" is "forty".
const digit = 4

// letters is how much there is to say in s.
func letters(s string) float64 {
	n := 0.0
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			n += digit
		case unicode.IsLetter(r):
			n++
		}
	}
	return n
}

// commas is how many short stops there are inside s.
func commas(s string) float64 {
	return float64(strings.Count(s, ",") + strings.Count(s, ":") +
		strings.Count(s, ";"))
}

// ends says whether a word closes a sentence.
func ends(word string) bool {
	w := strings.TrimRight(strings.TrimSpace(word), `"'”’`)
	return strings.HasSuffix(w, ".") || strings.HasSuffix(w, "?") ||
		strings.HasSuffix(w, "!")
}

// Sentences splits text into its sentences.
func Sentences(text string) []string {
	var out []string
	var now []string
	for _, w := range strings.Fields(text) {
		now = append(now, w)
		if ends(w) {
			out = append(out, strings.Join(now, " "))
			now = nil
		}
	}
	if len(now) > 0 {
		out = append(out, strings.Join(now, " "))
	}
	return out
}

// Of is how long she would take over text.
func (p Pace) Of(text string) float64 {
	total := 0.0
	for _, s := range Sentences(text) {
		total += letters(s)*p.Letter + commas(s)*p.Comma + p.Sentence
	}
	return total
}

// Read takes the sentences out of a whisper transcript that has a time for
// every word.
func Read(r io.Reader) ([]Sentence, error) {
	var t struct {
		Segments []struct {
			Words []struct {
				Word  string
				Start float64
			}
		}
	}
	if err := json.NewDecoder(r).Decode(&t); err != nil {
		return nil, err
	}
	var out []Sentence
	var words []string
	began := 0.0
	closed := false
	for _, seg := range t.Segments {
		for _, w := range seg.Words {
			if closed {
				out = append(out, Sentence{strings.Join(words, " "), w.Start - began})
				words, closed = nil, false
			}
			if len(words) == 0 {
				began = w.Start
			}
			words = append(words, strings.TrimSpace(w.Word))
			closed = ends(w.Word)
		}
	}
	return out, nil
}

// errThin is a recording with too little in it to measure.
var errThin = errors.New("pace: too few sentences to measure")

// Fit finds the three costs that best explain the sentences, by least
// squares. Sentences far off the first fit, which are section breaks and
// retakes and not reading, are left out of the second.
func Fit(all []Sentence) (Pace, error) {
	p, err := fit(all)
	if err != nil {
		return p, err
	}
	var near []Sentence
	for _, s := range all {
		if math.Abs(p.Of(s.Text)-s.Seconds) <= 2.5 {
			near = append(near, s)
		}
	}
	return fit(near)
}

// fit is one least squares, by the normal equations.
func fit(all []Sentence) (Pace, error) {
	if len(all) < 10 {
		return Pace{}, errThin
	}
	var a [3][4]float64
	for _, s := range all {
		row := [3]float64{letters(s.Text), commas(s.Text), 1}
		for i := range row {
			for j := range row {
				a[i][j] += row[i] * row[j]
			}
			a[i][3] += row[i] * s.Seconds
		}
	}
	for i := range a {
		best := i
		for k := i + 1; k < 3; k++ {
			if math.Abs(a[k][i]) > math.Abs(a[best][i]) {
				best = k
			}
		}
		a[i], a[best] = a[best], a[i]
		if math.Abs(a[i][i]) < 1e-9 {
			return Pace{}, errThin
		}
		for k := range a {
			if k == i {
				continue
			}
			f := a[k][i] / a[i][i]
			for j := i; j < 4; j++ {
				a[k][j] -= f * a[i][j]
			}
		}
	}
	return Pace{a[0][3] / a[0][0], a[1][3] / a[1][1], a[2][3] / a[2][2]}, nil
}
