package feedback

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"
)

type vote struct {
	Revision string   `json:"revision"`
	Kind     string   `json:"kind"`
	Text     string   `json:"text,omitempty"`
	Time     *float64 `json:"time,omitempty"`
	End      *float64 `json:"end,omitempty"`
}
type record struct {
	vote
	Created time.Time `json:"created"`
}

// comments keeps previous decisions, including explicit reversals.
func (b *board) comments(w http.ResponseWriter, r *http.Request) {
	e, ok := b.entries[r.PathValue("id")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	path := e.ID + "-" + e.Revision + ".jsonl"
	if !e.current() {
		http.Error(w, "media changed, restart", http.StatusConflict)
		return
	}
	if r.Method != http.MethodPost {
		b.mu.Lock()
		data, err := b.root.ReadFile(path)
		b.mu.Unlock()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			http.Error(w, "cannot read feedback", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Write(data)
		return
	}
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
		http.Error(w, "expected JSON", http.StatusUnsupportedMediaType)
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	var v vote
	if dec.Decode(&v) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if v.Revision != e.Revision {
		http.Error(w, "stale revision", http.StatusConflict)
		return
	}
	v.Text = strings.TrimSpace(v.Text)
	switch v.Kind {
	case "keep", "redo", "clear":
	case "note":
		if v.Text == "" {
			http.Error(w, "empty note", http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "invalid kind", http.StatusBadRequest)
		return
	}
	if v.Time != nil && (*v.Time < 0 || strings.HasPrefix(e.Type, "image/")) || v.End != nil && (v.Time == nil || *v.End <= *v.Time) {
		http.Error(w, "invalid interval", http.StatusBadRequest)
		return
	}
	if err := b.append(path, v); err != nil {
		http.Error(w, "cannot save feedback", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// append serializes complete lines and acknowledges a flushed record.
func (b *board) append(path string, v vote) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, err := b.root.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(record{v, time.Now().UTC()})
	return errors.Join(err, f.Sync(), f.Close())
}
