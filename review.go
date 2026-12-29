package tonloc

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
)

//go:embed review.html
var page string

// Review makes a local, seekable player beside its media. The original notes are read only.
func Review(media, captions, notes, out string) error {
	if filepath.Ext(out) != ".html" {
		return fmt.Errorf("expected an html review path")
	}
	path, err := filepath.Abs(media)
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(filepath.Dir(out))
	if err != nil {
		return err
	}
	if filepath.Dir(path) != dir {
		return fmt.Errorf("place the review beside its media")
	}
	info, err := os.Stat(media)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected a media file")
	}
	base := filepath.Base(media)
	data := struct {
		Media, MediaURL string
		Captions, Notes []map[string]any
	}{Media: base, MediaURL: url.PathEscape(base)}
	for i, file := range []string{captions, notes} {
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		dest := &data.Captions
		key := "start"
		if i == 1 {
			dest = &data.Notes
			key = "time"
		}
		if err = json.Unmarshal(raw, dest); err != nil {
			return err
		}
		for _, item := range *dest {
			start, ok := item[key].(float64)
			text, _ := item["text"].(string)
			end, has := item["end"].(float64)
			if !ok || start < 0 || text == "" || (!has && (i == 0 || item["end"] != nil)) || has && end < start {
				return fmt.Errorf("invalid %s or text in %s", key, file)
			}
		}
	}
	t, err := template.New("review").Parse(page)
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
