package tonloc

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/slayer-engine/tonloc/internal/cards"
)

//go:embed prompt.html
var prompter string

// relURL turns a relative file path into a slash-separated, path-escaped url.
func relURL(fromDir, target string) (string, error) {
	rel, err := filepath.Rel(fromDir, target)
	if err != nil {
		return "", err
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			continue
		}
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/"), nil
}

// Prompt writes a standalone local teleprompter html page paced to the speaker.
// An optional deck directory attaches verified card previews to each card cue.
func Prompt(script, style, deck, out string) error {
	if filepath.Ext(out) != ".html" {
		return fmt.Errorf("expected an html prompter path")
	}
	rawStyle, err := os.ReadFile(style)
	if err != nil {
		return err
	}
	var look cards.Style
	if err = json.Unmarshal(rawStyle, &look); err != nil {
		return err
	}
	if look.Pace.Letter <= 0 || look.Pace.Comma < 0 || look.Pace.Sentence < 0 {
		return fmt.Errorf("invalid reading pace")
	}
	rawScript, err := os.ReadFile(script)
	if err != nil {
		return err
	}
	blocks, timing, err := cards.Script(string(rawScript), look.Pace)
	if err != nil {
		return err
	}
	if len(timing.Parts) == 0 {
		return fmt.Errorf("no sections in %s", script)
	}
	outAbs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	outDir := filepath.Dir(outAbs)
	previews := map[string]string{}
	if deck != "" {
		deckAbs, err := filepath.Abs(deck)
		if err != nil {
			return err
		}
		deckAbs, err = filepath.EvalSymlinks(deckAbs)
		if err != nil {
			return err
		}
		for _, cue := range timing.Cues {
			if _, ok := previews[cue.Card]; ok {
				continue
			}
			pic, err := asset(deckAbs, cue.Card+".png")
			if err != nil {
				return fmt.Errorf("card %s: %w", cue.Card, err)
			}
			u, err := relURL(outDir, pic)
			if err != nil {
				return err
			}
			previews[cue.Card] = u
		}
	}
	data := struct {
		Title    string
		Total    float64
		Blocks   []cards.Block
		Previews map[string]string
	}{
		Title:    filepath.Base(script),
		Total:    timing.Total,
		Blocks:   blocks,
		Previews: previews,
	}
	t, err := template.New("prompt").Parse(prompter)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = t.Execute(f, data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
