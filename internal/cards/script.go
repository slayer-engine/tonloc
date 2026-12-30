package cards

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/slayer-engine/tonloc/pace"
)

// Cue is one card in the script: when it comes up, and how long until the
// next picture replaces it, both in seconds. Quiet is how much of that is
// silence the script asks for.
type Cue struct {
	Card             string
	At, Holds, Quiet float64
}

// Part is one numbered section, and when it starts.
type Part struct {
	Name  string
	At    float64
	Words int
}

// Timing is a whole script against the clock.
type Timing struct {
	Parts []Part
	Cues  []Cue
	Total float64
}

// Block is one ordered item in a script for teleprompter playback.
type Block struct {
	Kind     string  `json:"kind"`
	At       float64 `json:"at"`
	Duration float64 `json:"duration"`
	Text     string  `json:"text"`
	Card     string  `json:"card,omitempty"`
}

var cueLine = regexp.MustCompile(`^\[CARD ([a-z0-9][a-z0-9_-]*)\]$`)

// holdLine is some seconds of quiet, on whatever is up.
var holdLine = regexp.MustCompile(`^\[HOLD ([0-9]+)(:[^\]]*)?\]$`)

// breath is the gap she leaves between one line of the script and the
// next, on top of the end of the sentence.
const breath = 0.35

// Time reads a script and says when everything in it happens.
func Time(script string, p pace.Pace) (Timing, error) {
	_, t, err := Script(script, p)
	return t, err
}

// Script reads a script into ordered timed blocks alongside its cue timing.
func Script(script string, p pace.Pace) ([]Block, Timing, error) {
	var t Timing
	var blocks []Block
	open := false
	change := func() {
		if open {
			t.Cues[len(t.Cues)-1].Holds = t.Total - t.Cues[len(t.Cues)-1].At
			open = false
		}
	}
	for _, block := range strings.Split(script, "\n\n") {
		block = strings.TrimSpace(block)
		switch {
		case strings.HasPrefix(block, "## "):
			change()
			name := strings.TrimPrefix(block, "## ")
			t.Parts = append(t.Parts, Part{Name: name, At: t.Total})
			blocks = append(blocks, Block{Kind: "part", At: t.Total, Text: name})
		case len(t.Parts) == 0 || block == "---" || block == "":
		case strings.HasPrefix(block, "[SHOW"):
			change()
			blocks = append(blocks, Block{Kind: "show", At: t.Total, Text: strings.Trim(block, "[]")})
		case cueLine.MatchString(block):
			change()
			id := cueLine.FindStringSubmatch(block)[1]
			t.Cues = append(t.Cues, Cue{Card: id, At: t.Total})
			blocks = append(blocks, Block{Kind: "card", At: t.Total, Card: id, Text: id})
			open = true
		case holdLine.MatchString(block):
			m := holdLine.FindStringSubmatch(block)
			quiet, err := strconv.Atoi(m[1])
			if err != nil {
				return nil, t, err
			}
			at := t.Total
			t.Total += float64(quiet)
			if open {
				t.Cues[len(t.Cues)-1].Quiet += float64(quiet)
			}
			note := strings.TrimSpace(strings.TrimPrefix(m[2], ":"))
			blocks = append(blocks, Block{Kind: "hold", At: at, Duration: float64(quiet), Text: note})
		case strings.HasPrefix(block, "[CARD"), strings.HasPrefix(block, "[HOLD"):
			return nil, t, fmt.Errorf("not a cue: %s", block)
		case strings.HasPrefix(block, "["):
		default:
			dur := p.Of(block) + breath
			at := t.Total
			t.Total += dur
			t.Parts[len(t.Parts)-1].Words += len(strings.Fields(block))
			blocks = append(blocks, Block{Kind: "say", At: at, Duration: dur, Text: block})
		}
	}
	change()
	return blocks, t, nil
}

// Reads is how long a card has to be up to be read by somebody who is also
// listening: a moment to find it, then three words a second.
func (c Card) Reads() float64 {
	words := len(strings.Fields(c.Text + " " + c.Note))
	for _, r := range c.Rows {
		words += len(strings.Fields(r.Head + " " + r.Text))
	}
	return 1 + float64(words)/3
}

// Clock is seconds as minutes and seconds.
func Clock(s float64) string {
	return fmt.Sprintf("%d:%02d", int(s)/60, int(s)%60)
}

// Sheet is the timing as a page to edit from.
func (t Timing) Sheet(d *Deck) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# timing\n\nAt the selected reading pace: %s, with the quiet\nthe script asks for, before any picture is left to play on its own.\n\n## sections\n\n", Clock(t.Total))
	for _, p := range t.Parts {
		fmt.Fprintf(&b, "- %s  %s, %d words\n", Clock(p.At), p.Name, p.Words)
	}
	b.WriteString("\n## cards\n\n")
	by := map[string]Card{}
	for _, c := range d.Cards {
		by[c.ID] = c
	}
	for _, c := range t.Cues {
		need := by[c.Card].Reads()
		after := ""
		if c.Holds < need {
			after = fmt.Sprintf(". SHORT: it takes %.0f s to read", need)
		}
		up := min(c.Holds, max(6, need*1.5)+c.Quiet)
		if open := c.Holds - up; open >= 4 {
			after = fmt.Sprintf(", then %.0f s that want a picture", open)
		}
		fmt.Fprintf(&b, "- %s  %s, %.0f s%s\n", Clock(c.At), c.Card, up, after)
	}
	return b.String()
}
