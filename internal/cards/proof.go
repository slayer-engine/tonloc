package cards

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// insertion is an editorial letter absent from the original.
var insertion = regexp.MustCompile(`\[[[:alpha:]]\]`)

// plain folds layout characters in source transcripts.
func plain(s string) string {
	s = strings.NewReplacer("\\n", " ", "\\\"", "\"", "’", "'", "“", "\"", "”", "\"", "*", "", "\x60", "", "// ", "").Replace(s)
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// Sources checks each quoted passage against one document at a time.
func (d *Deck) Sources() error {
	if d.style.Sources == "" {
		return nil
	}
	matches, err := fs.Glob(d.files, d.style.Sources)
	if err != nil || len(matches) == 0 {
		return fmt.Errorf("no source documents for %q", d.style.Sources)
	}
	var corpus []string
	for _, name := range matches {
		raw, err := fs.ReadFile(d.files, name)
		if err != nil {
			return err
		}
		corpus = append(corpus, plain(string(raw)))
	}
	for _, c := range d.Cards {
		if c.Kind != "said" {
			continue
		}
		for _, q := range []string{c.Text, c.Asked} {
			if q == "" {
				continue
			}
			needle := plain(insertion.ReplaceAllString(q, ""))
			found := false
			for _, doc := range corpus {
				if needle != "" && strings.Contains(doc, needle) {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("unverified quote on %s", c.ID)
			}
		}
	}
	return nil
}

// Gallery indexes the output by stable id in manuscript order.
func (d *Deck) Gallery(out string) error {
	const page = `<!doctype html><html lang="en"><meta charset="utf-8">
 <meta name="viewport" content="width=device-width"><title>ton-loc · proof</title>
 <style>body{margin:4vw;background:#171422;color:#ece6d6;font:16px system-ui}
 main{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,420px),1fr));gap:2rem}
 img{width:100%;display:block;margin-bottom:.5rem}a{color:#90ded4}h1{font:3rem Georgia}</style>
 <h1>ton-loc · {{len .Cards}} cards</h1><main>{{range .Cards}}<article>
 <a href="{{.ID}}.png"><img loading="lazy" alt="{{.Who}} {{.Text}}" src="{{.ID}}.png">{{.ID}}</a>
 {{if index $.Style.Reveals .ID}} · <a href="{{.ID}}.mp4">reveal</a>{{end}}
 </article>{{end}}</main></html>`
	raw, err := json.MarshalIndent(d.Cards, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(out, "manifest.json"), raw, 0600); err != nil {
		return err
	}
	t, err := template.New("gallery").Parse(page)
	if err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(out, "index.html"))
	if err != nil {
		return err
	}
	if err = t.Execute(f, struct {
		Cards []Card
		Style Style
	}{d.Cards, d.style}); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
