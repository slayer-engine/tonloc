package pace

import (
	"math"
	"strings"
	"testing"
)

// read is sentences of many lengths, read at a pace.
func read(p Pace) []Sentence {
	var out []Sentence
	for i := 1; i < 30; i++ {
		text := strings.Repeat("word ", i) + strings.Repeat("so, ", i%4) + "end."
		out = append(out, Sentence{text, p.Of(text)})
	}
	return out
}

// TestFitFindsThePaceItWasReadAt
//
//	tests: Fit, fit, Pace.Of, letters, commas, Sentences, ends
//	behaviour: fit finds the pace it was read at
//	added: 2026-12-29
func TestFitFindsThePaceItWasReadAt(t *testing.T) {
	want := Pace{Letter: 0.07, Comma: 0.2, Sentence: 0.5}
	got, err := Fit(read(want))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got.Letter-want.Letter)+math.Abs(got.Comma-want.Comma)+
		math.Abs(got.Sentence-want.Sentence) > 1e-6 {
		t.Errorf("the pace is %+v, and was %+v", got, want)
	}
}

// TestFitLeavesARetakeOut
//
//	tests: Fit, fit, Pace.Of, letters, commas, Sentences, ends
//	behaviour: fit leaves aretake out
//	added: 2026-12-29
func TestFitLeavesARetakeOut(t *testing.T) {
	want := Pace{Letter: 0.07, Comma: 0.2, Sentence: 0.5}
	all := read(want)
	all[7].Seconds += 40
	got, err := Fit(all)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got.Letter-want.Letter) > 0.01 {
		t.Errorf("one long silence moved the pace to %+v", got)
	}
}

// TestFitRefusesTooLittle
//
//	tests: Fit, fit, Pace.Of, letters, commas, Sentences, ends
//	behaviour: fit refuses too little
//	added: 2026-12-29
func TestFitRefusesTooLittle(t *testing.T) {
	if _, err := Fit(read(Pace{Letter: 1})[:5]); err == nil {
		t.Error("five sentences were enough to measure by")
	}
}

// TestReadTakesSentencesFromWordTimes
//
//	tests: Read, ends
//	behaviour: read takes sentences from word times
//	added: 2026-12-29
func TestReadTakesSentencesFromWordTimes(t *testing.T) {
	const said = `{"segments":[{"words":[{"word":" Hi","start":1},{"word":" there.","start":1.5},
		{"word":" Next.","start":4},{"word":" Last.","start":5}]}]}`
	got, err := Read(strings.NewReader(said))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Text != "Hi there." || got[0].Seconds != 3 {
		t.Errorf("the sentences are %+v", got)
	}
}

// TestReadRefusesWhatIsNotATranscript
//
//	tests: Read
//	behaviour: read refuses what is not atranscript
//	added: 2026-12-29
func TestReadRefusesWhatIsNotATranscript(t *testing.T) {
	if _, err := Read(strings.NewReader("1:00 hello")); err == nil {
		t.Error("a page that is not json was read")
	}
}
