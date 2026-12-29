package cards

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/slayer-engine/tonloc/pace"
	"image/color"
	"path"
	"regexp"
	"strings"
)

// Style carries production choices independently of the script and its deck.
type Style struct {
	Palette                []string
	HostIndex, AccentIndex int
	Cell                   []float64
	Sources                string
	Host, Accent           string
	Voices                 map[string]string
	Scripts                []string
	Pace                   pace.Pace
	Thresholds             []struct {
		Count int
		Limit float64
	}
	Labels  []string
	Scale   float64
	Reveals map[string][]string
}

// editorial is the source-card interchange. Extra provenance stays in the manifest.
type editorial struct {
	ID, Type, Text, Title, Meta, Detail, Value, Unit, Left, Right, Excerpt, Fallback string
	Highlight                                                                        []string
	LeftLabel                                                                        string  `json:"left_label"`
	RightLabel                                                                       string  `json:"right_label"`
	LeftValue                                                                        string  `json:"left_value"`
	RightValue                                                                       string  `json:"right_value"`
	Seconds                                                                          float64 `json:"duration_seconds"`
}

// importCards converts a versioned source deck to the shared drawing vocabulary.
func (d *Deck) importCards(raw []byte) error {
	var m struct {
		Version, FPS int
		Canvas       []int
		Cards        []editorial
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if m.Version != 1 || m.FPS != 30 || len(m.Canvas) != 2 || m.Canvas[0] != W || m.Canvas[1] != H {
		return fmt.Errorf("unsupported card manifest")
	}
	for _, entry := range m.Cards {
		c, err := d.convert(entry)
		if err != nil {
			return err
		}
		d.Cards = append(d.Cards, c)
	}
	return nil
}

// convert retains exact quoted text and source line breaks.
func (d *Deck) convert(e editorial) (Card, error) {
	c := Card{ID: e.ID, Voice: d.style.Host, Who: e.Meta, Text: e.Text, Kind: "said", Note: e.Title, Seconds: e.Seconds}
	switch e.Type {
	case "quote":
	case "code":
		c.Kind = "code"
		if e.Excerpt == "" {
			e.Excerpt = e.Fallback
		}
		lines := strings.Split(e.Excerpt, "\n")
		for i, l := range lines {
			for _, h := range e.Highlight {
				if strings.Contains(l, h) {
					lines[i] = ">" + l
					break
				}
			}
		}
		c.Text = strings.Join(lines, "\n")
	case "metric":
		c.Text = e.Value + " " + e.Unit + "\n" + e.Detail
	case "metric_pair":
		c.Text = e.LeftLabel + "   " + e.LeftValue + "\n" + e.RightLabel + "   " + e.RightValue + "\n" + e.Detail
	case "comparison":
		c.Asked = e.Left
		c.Text = e.Right
		c.Who = e.RightLabel
		c.Speaker = e.LeftLabel
	case "equation":
		stages := d.style.Reveals[e.ID]
		if len(stages) == 0 || e.Seconds <= 0 {
			return c, fmt.Errorf("missing reveal for %s", e.ID)
		}
		c.Text = stages[len(stages)-1]
	default:
		return c, fmt.Errorf("unknown editorial type %q", e.Type)
	}
	if c.Text == "" {
		return c, fmt.Errorf("empty card %q", e.ID)
	}
	return c, nil
}

// identifier excludes separators, traversal and the contact sheet name.
var identifier = regexp.MustCompile("^[a-z0-9][a-z0-9_-]*$")

// check validates row counts and palette entries before drawing.
func (d *Deck) check() error {
	if len(d.Cards) == 0 {
		return fmt.Errorf("empty deck")
	}
	if err := d.palette(); err != nil {
		return err
	}
	for name, value := range d.style.Voices {
		rgb, err := hex.DecodeString(value)
		if err != nil || len(rgb) != 3 {
			return fmt.Errorf("bad colour for %s", name)
		}
		d.voices[name] = color.RGBA{rgb[0], rgb[1], rgb[2], 255}
	}
	seen := map[string]bool{"all": true}
	for _, c := range d.Cards {
		if !identifier.MatchString(c.ID) || seen[c.ID] || kinds[c.Kind] == nil || c.At < 0 || c.At > 1 {
			return fmt.Errorf("invalid or repeated card %q (%s)", c.ID, c.Kind)
		}
		seen[c.ID] = true
		if !strings.Contains(strings.ReplaceAll(c.Text, "\n", " "), c.Lit) {
			return fmt.Errorf("%s: missing highlight", c.ID)
		}
		n := len(c.Rows)
		switch c.Kind {
		case "span", "field":
			if n < 2 || c.Kind == "span" && d.style.Scale <= 0 {
				return fmt.Errorf("%s: incomplete comparison", c.ID)
			}
		case "stars":
			if len(d.style.Thresholds) != 2 || len(d.style.Labels) != 2 {
				return fmt.Errorf("%s: need two thresholds and labels", c.ID)
			}
		case "bars", "list", "times", "tally":
			if n == 0 {
				return fmt.Errorf("%s: missing rows", c.ID)
			}
			for _, r := range c.Rows {
				if c.Kind == "bars" && r.Value <= 0 || c.Kind == "tally" && (r.Value < 0 || r.Value > 1000) {
					return fmt.Errorf("%s: invalid count", c.ID)
				}
			}
		}
	}
	scriptSeen := map[string]bool{}
	for _, name := range d.style.Scripts {
		base := strings.TrimSuffix(path.Base(name), path.Ext(name))
		if base == "" || scriptSeen[base] {
			return fmt.Errorf("duplicate or empty script timing prefix %q", name)
		}
		scriptSeen[base] = true
	}
	for id, stages := range d.style.Reveals {
		if id == "all" || !seen[id] {
			return fmt.Errorf("reveal %q has no matching card", id)
		}
		for i := range stages {
			stageID := fmt.Sprintf("%s-%03d", id, i)
			if seen[stageID] {
				return fmt.Errorf("reveal stage %q collides with card id", stageID)
			}
		}
	}
	return nil
}

// palette can bind by order of first appearance without publishing speaker names.
func (d *Deck) palette() error {
	s := &d.style
	if len(s.Cell) > 0 && (len(s.Cell) != 2 || s.Cell[0] <= 0 || s.Cell[1] <= 0) {
		return fmt.Errorf("invalid cell dimensions")
	}
	if len(s.Palette) == 0 {
		return nil
	}
	if len(s.Voices) != 0 {
		return fmt.Errorf("choose named or ordered colours")
	}
	s.Voices = make(map[string]string)
	var cast []string
	for _, c := range d.Cards {
		if c.Voice == "" {
			continue
		}
		if _, ok := s.Voices[c.Voice]; ok {
			continue
		}
		if len(cast) == len(s.Palette) {
			return fmt.Errorf("missing colour for %s", c.Voice)
		}
		s.Voices[c.Voice] = s.Palette[len(cast)]
		cast = append(cast, c.Voice)
	}
	if s.HostIndex < 1 || s.HostIndex > len(cast) || s.AccentIndex < 1 || s.AccentIndex > len(cast) {
		return fmt.Errorf("invalid host or accent index")
	}
	s.Host, s.Accent = cast[s.HostIndex-1], cast[s.AccentIndex-1]
	return nil
}
