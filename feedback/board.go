// Package feedback serves a local list of media and revision-bound annotations.
package feedback

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/janearc/puzzlemouth/config"
)

//go:embed board.html
var page string

type settings struct {
	Listen string `config:"listen,1" help:"IPv4 loopback address and port"`
	Store  string `config:"store,1" help:"private directory for feedback"`
	Items  []item `config:"item,1,tail" help:"id followed by a media path"`
}
type item struct{ id, path string }

var validID = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,79}$")

// SetLine preserves spaces in the media path.
func (i *item) SetLine(line config.Line) error {
	i.id, i.path = line.Words()[0], line.Tail()
	if !validID.MatchString(i.id) || i.path == "" {
		return fmt.Errorf("expected a lowercase item id and path")
	}
	return nil
}

type entry struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Type     string `json:"type"`
	file     *os.File
	info     os.FileInfo
}
type board struct {
	listen  string
	root    *os.Root
	entries map[string]entry
	order   []entry
	mu      sync.Mutex
}

// Open pins each input file for the lifetime of the board. Call Close after serving.
func Open(path string) (*board, error) {
	schema, err := config.NewSchema[settings]()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s settings
	if err = schema.Read(path, data, &s); err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(s.Listen)
	_, bad := strconv.ParseUint(port, 10, 16)
	if err != nil || bad != nil || host != "127.0.0.1" || s.Store == "" || len(s.Items) == 0 {
		return nil, fmt.Errorf("provide listen 127.0.0.1:PORT, store and at least one item")
	}
	dir := filepath.Dir(path)
	if !filepath.IsAbs(s.Store) {
		s.Store = filepath.Join(dir, s.Store)
	}
	if err = os.MkdirAll(s.Store, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.Store)
	if err != nil {
		return nil, err
	}
	b := &board{listen: s.Listen, root: root, entries: make(map[string]entry)}
	for _, i := range s.Items {
		if err = b.load(dir, i); err != nil {
			b.Close()
			return nil, err
		}
	}
	return b, nil
}

// load fingerprints the exact file served by byte range requests.
func (b *board) load(dir string, i item) error {
	if _, ok := b.entries[i.id]; ok {
		return fmt.Errorf("duplicate item %s", i.id)
	}
	if !filepath.IsAbs(i.path) {
		i.path = filepath.Join(dir, i.path)
	}
	ext := strings.ToLower(filepath.Ext(i.path))
	kind := mime.TypeByExtension(ext)
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".mp3", ".m4a", ".wav", ".mp4", ".webm", ".mov", ".flac":
		if kind == "" {
			return fmt.Errorf("unknown media type %s", ext)
		}
	default:
		return fmt.Errorf("unsupported media %s", ext)
	}
	f, err := os.Open(i.path)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return fmt.Errorf("expected regular media for %s", i.id)
	}
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		f.Close()
		return err
	}
	e := entry{i.id, fmt.Sprintf("%x", h.Sum(nil)), kind, f, info}
	b.entries[i.id] = e
	b.order = append(b.order, e)
	return nil
}

// Close releases the input files and feedback directory.
func (b *board) Close() error {
	err := b.root.Close()
	for _, e := range b.order {
		err = errors.Join(err, e.file.Close())
	}
	return err
}

// Serve binds locally, prints the chosen URL and stops on context cancellation.
func (b *board) Serve(ctx context.Context, w io.Writer) error {
	l, err := net.Listen("tcp4", b.listen)
	if err != nil {
		return err
	}
	host := l.Addr().String()
	if _, err = fmt.Fprintln(w, "http://"+host+"/"); err != nil {
		l.Close()
		return err
	}
	s := &http.Server{Handler: b.Handler(host), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: time.Minute}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); _ = s.Shutdown(context.Background()) })
	err = s.Serve(l)
	if !stop() {
		<-done
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Handler accepts a single authority and exposes no filesystem routes.
func (b *board) Handler(host string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
	})
	m.HandleFunc("GET /api/items", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(b.order)
	})
	m.HandleFunc("GET /media/{id}/{revision}", b.media)
	m.HandleFunc("GET /api/feedback/{id}", b.comments)
	m.HandleFunc("POST /api/feedback/{id}", b.comments)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		if origin := r.Header.Get("Origin"); r.Host != host || origin != "" && origin != "http://"+host || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "local requests only", http.StatusForbidden)
			return
		}
		m.ServeHTTP(w, r)
	})
}

// current detects in-place edits. Atomic replacements retain the open cut.
func (e entry) current() bool {
	i, err := e.file.Stat()
	return err == nil && i.Size() == e.info.Size() && i.ModTime().Equal(e.info.ModTime())
}

// media gives each seeker its own independent cursor.
func (b *board) media(w http.ResponseWriter, r *http.Request) {
	e, ok := b.entries[r.PathValue("id")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.PathValue("revision") != e.Revision || !e.current() {
		http.Error(w, "reload changed cut", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", e.Type)
	http.ServeContent(w, r, e.ID, e.info.ModTime(), io.NewSectionReader(e.file, 0, e.info.Size()))
}
