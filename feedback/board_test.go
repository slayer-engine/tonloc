package feedback

import (
	"bytes"
	"context"
	"encoding/json"

	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newBoard opens a real config with a space in the filename.
func newBoard(t *testing.T) *board {
	t.Helper()
	dir := t.TempDir()
	for path, data := range map[string]string{"a clip.mp4": "0123456789", "cover.png": "image", "review": "listen 127.0.0.1:0\nstore notes\nitem cut :: a clip.mp4\nitem cover :: cover.png\n"} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := Open(filepath.Join(dir, "review"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// post submits the same request as the local player.
func post(b *board, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/feedback/cut", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	b.Handler(r.Host).ServeHTTP(w, r)
	return w
}

// TestFeedback
//
// tests: Open, item.SetLine, board.load, board.comments, board.append, board.Handler, board.Close
// behaviour: an interval and decisions survive a new server instance and stay on their original cut
// added: 2026-12-29
func TestFeedback(t *testing.T) {
	b := newBoard(t)
	rev := b.order[0].Revision
	for _, data := range []string{`"kind":"note","time":0,"end":2,"text":"heater"`, `"kind":"keep"`, `"kind":"clear"`} {
		if w := post(b, `{"revision":"`+rev+`",`+data+"}"); w.Code != 201 {
			t.Fatal(w.Code, w.Body)
		}
	}
	path := b.order[0].file.Name()
	for _, changed := range []bool{false, true} {
		if changed {
			if err := os.WriteFile(path, []byte("next cut"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		again, err := Open(filepath.Join(filepath.Dir(path), "review"))
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		again.Handler("example.com").ServeHTTP(w, httptest.NewRequest("GET", "/api/feedback/cut", nil))
		if err = again.Close(); err != nil || w.Code != 200 {
			t.Fatal(err, w.Code)
		}
		if changed {
			if w.Body.Len() != 0 || post(b, `{"kind":"keep","revision":"`+rev+`"}`).Code != 409 {
				t.Fatal("crossed cuts")
			}
		} else {
			var got record
			if err = json.NewDecoder(w.Body).Decode(&got); err != nil || got.Text != "heater" || got.Time == nil || *got.Time != 0 || got.End == nil || *got.End != 2 || got.Created.IsZero() {
				t.Fatal(err, got)
			}
		}
	}
}

// TestGuard
//
// tests: board.Handler, board.comments, board.append, entry.current
// behaviour: malformed or foreign submissions cannot change a cut
// anti-test of: TestFeedback
// added: 2026-12-29
func TestGuard(t *testing.T) {
	b := newBoard(t)
	rev := b.order[0].Revision
	for _, data := range []string{`"kind":"bad"`, `"kind":"note","text":" "`, `"kind":"redo","time":-1`, `"kind":"note","text":"a","end":3`, `"kind":"note","text":"a","time":2,"end":1`, `"kind":"keep","unexpected":0`, `"kind":"keep"}{`, `"kind":"note","text":"` + strings.Repeat("x", 18000) + `"`} {
		if w := post(b, `{"revision":"`+rev+`",`+data+"}"); w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
	if post(b, `{"revision":"old","kind":"keep"}`).Code != 409 {
		t.Fatal("accepted stale vote")
	}
	for _, origin := range []string{"http://elsewhere", "null", ""} {
		r := httptest.NewRequest("POST", "/api/feedback/cut", nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		b.Handler("example.com").ServeHTTP(w, r)
		if origin != "" && w.Code != 403 || origin == "" && w.Code != 415 {
			t.Fatal(w.Code)
		}
	}
	if err := b.root.Close(); err != nil {
		t.Fatal(err)
	}
	if post(b, `{"revision":"`+rev+`","kind":"keep"}`).Code != 500 {
		t.Fatal("acknowledged a failed write")
	}
}

// TestMedia
//
// tests: board.media, board.Handler, entry.current
// behaviour: byte ranges use the requested revision and no parent files are exposed
// added: 2026-12-29
func TestMedia(t *testing.T) {
	b := newBoard(t)
	path := "/media/cut/" + b.order[0].Revision
	for route, status := range map[string]int{"/": 200, "/api/items": 200, path: 206, path + "a": 409, "/media/unknown/a": 404, "/review": 404, "/api/feedback/no": 404, "http://evil.test/": 403} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", route, nil)
		r.Header.Set("Range", "bytes=2-4")
		b.Handler("example.com").ServeHTTP(w, r)
		if w.Code != status || status == 206 && w.Body.String() != "234" || strings.Contains(w.Body.String(), "a clip.mp4") {
			t.Fatal(route, w.Code)
		}
	}
}

// TestSettings
//
// tests: Open, item.SetLine, board.load, board.Close
// behaviour: refuse external listeners and unsafe or missing inputs
// anti-test of: TestMedia
// added: 2026-12-29
func TestSettings(t *testing.T) {
	b := newBoard(t)
	cfg := filepath.Join(filepath.Dir(b.order[0].file.Name()), "review")
	for _, body := range []string{"listen 0.0.0.0:80\nitem a :: cover.png", "listen 127.0.0.1:1\nitem a :: cover.png\nitem a :: cover.png", "listen 127.0.0.1:1\nitem .. :: cover.png", "listen 127.0.0.1:1\nitem a :: review", "listen 127.0.0.1:1\nitem a :: absent.png", "unknown setting"} {
		if err := os.WriteFile(cfg, []byte("store notes\n"+body+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(cfg); err == nil {
			t.Fatal(body)
		}
	}
}

// TestServe
//
// tests: board.Serve
// behaviour: cancellation closes the listener and a second bind on an invalid address fails
// added: 2026-12-29
func TestServe(t *testing.T) {
	b := newBoard(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var buf bytes.Buffer
	if err := b.Serve(ctx, &buf); err != nil || !strings.HasPrefix(buf.String(), "http://127.0.0.1:") {
		t.Fatal(err, buf.String())
	}
	b.listen = "bad"
	if b.Serve(ctx, &buf) == nil {
		t.Fatal("accepted invalid address")
	}
}
