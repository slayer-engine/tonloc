package tonloc

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/slayer-engine/tonloc/internal/cards"
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// file writes only under the current test's temporary directory.
func file(t *testing.T, name, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

const header = "source_in\tsource_out\tedit_in\tedit_out\n"
const cuts = header + "1\t2\t0\t1\n3\t4\t1\t2\n"

// TestIndex
//
//	tests: Index, readCuts, stamp, Review
//	behaviour: retained words seek on edited time with source references and safe markup
//	added: 2026-12-29
func TestIndex(t *testing.T) {
	source := file(t, "words", `{"segments":[{"words":[{"start":1.1,"end":1.4,"word":" hi"},{"start":1.9,"end":2.1,"word":"cut"},{"start":3.3,"end":3.8,"word":"there"}]}]}`)
	out := filepath.Join(t.TempDir(), "index")
	if err := Index(file(t, "map", cuts), source, out); err != nil {
		t.Fatal(err)
	}
	if stamp(59.9999) != "00:01:00,000" {
		t.Fatal("rounding")
	}
	data, err := os.ReadFile(filepath.Join(out, "captions.srt"))
	if err != nil || strings.Contains(string(data), "cut") || !strings.Contains(string(data), "00:00:01,300 --> 00:00:01,800\nthere") {
		t.Fatal(string(data), err)
	}
	media := file(t, "test.mp4", "media")
	path := filepath.Join(filepath.Dir(media), "index.html")
	notes := file(t, "notes", `[{"time":0.1,"text":"</script><script>bad()"}]`)
	if err = Review(media, filepath.Join(out, "captions.json"), notes, path); err != nil {
		t.Fatal(err)
	}
	html, err := os.ReadFile(path)
	if err != nil || bytes.Contains(html, []byte("</script><script>bad")) || !bytes.Contains(html, []byte("test.mp4")) {
		t.Fatal("unsafe page", err)
	}
	if err = Review(media, filepath.Join(out, "captions.json"), notes, path); err == nil {
		t.Fatal("replaced notes")
	}
	special := file(t, "take#2?v=100%.mp4", "media")
	specialOut := filepath.Join(filepath.Dir(special), "special.html")
	if err = Review(special, filepath.Join(out, "captions.json"), notes, specialOut); err != nil {
		t.Fatal(err)
	}
	specialHTML, err := os.ReadFile(specialOut)
	if err != nil || !bytes.Contains(specialHTML, []byte(`src="take%232%3Fv=100%25.mp4"`)) || !bytes.Contains(specialHTML, []byte("take#2?v=100%.mp4")) {
		t.Fatalf("unescaped review media src: %v", err)
	}
}

// TestParseCuts
//
//	tests: parseCuts, readCuts, mute, Index, validateTranscript, Review
//	behaviour: inconsistent clocks, invalid transcripts and unsafe review intervals fail
//	anti-test of: TestIndex
//	added: 2026-12-29
func TestParseCuts(t *testing.T) {
	for _, raw := range []string{"", header, header + "0\t2\t0\t1", header + "NaN\t2\t0\t1", cuts + "2\t3\t3\t4"} {
		if _, _, err := parseCuts(strings.NewReader(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	if _, err := mute(file(t, "mute", "[[1,3]]"), 2); err == nil {
		t.Fatal("overrun")
	}
	if err := Index(file(t, "cuts", cuts), file(t, "words", "{}"), ""); err == nil {
		t.Fatal("empty transcript")
	}
	badTranscripts := []string{
		`{"segments":[{"words":[{"end":1.4,"word":"missing-start"}]}]}`,
		`{"segments":[{"words":[{"start":1.1,"word":"missing-end"}]}]}`,
		`{"segments":[{"words":[{"start":1.5,"end":1.5,"word":"zero"}]}]}`,
		`{"segments":[{"words":[{"start":1.5,"end":1.2,"word":"backwards"}]}]}`,
		`{"segments":[{"words":[{"start":1.1,"end":1.5,"word":"a"},{"start":1.4,"end":1.8,"word":"overlap"}]}]}`,
		`{"segments":[{"words":[{"start":1.1,"end":1.8,"word":"a"}]},{"words":[{"start":1.5,"end":1.9,"word":"cross-seg-overlap"}]}]}`,
		`{"segments":[{"words":[{"start":1.5,"end":1.8,"word":"late"}]},{"words":[{"start":1.1,"end":1.3,"word":"earlier"}]}]}`,
	}
	for i, bad := range badTranscripts {
		out := filepath.Join(t.TempDir(), "bad")
		if err := Index(file(t, "cuts", cuts), file(t, "words", bad), out); err == nil {
			t.Fatalf("case %d accepted invalid transcript: %s", i, bad)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatalf("case %d created output dir on invalid transcript", i)
		}
	}
	touching := file(t, "touch", `{"segments":[{"words":[{"start":1.1,"end":1.5,"word":"one"},{"start":1.5,"end":1.5,"word":"a"}]},{"words":[{"start":1.5,"end":1.8,"word":"two"}]}]}`)
	touchOut := filepath.Join(t.TempDir(), "touch-out")
	if err := Index(file(t, "cuts", cuts), touching, touchOut); err != nil {
		t.Fatalf("touching boundary or interior zero-dur word rejected: %v", err)
	}
	touchJSON, err := os.ReadFile(filepath.Join(touchOut, "captions.json"))
	if err != nil || !strings.Contains(string(touchJSON), `"one a"`) {
		t.Fatalf("interior zero-dur word dropped: %s %v", touchJSON, err)
	}
	media := file(t, "clip.wav", "")
	if err := Review(media, file(t, "c", `[{"start":3,"end":2,"text":"x"}]`), file(t, "n", "[]"), media+".html"); err == nil {
		t.Fatal("backward interval")
	}
}

// TestFilm
//
//	tests: Assemble, Conform, Narrate, parseCuts, mute, readPlan, production.resolve, production.tracks, production.encode, production.verify, command, layer.Opaque, preparePNG, save, asset, timeline
//	behaviour: a real two-cut film holds an opaque red inset between transparent gaps
//	added: 2026-12-29
func TestFilm(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	ctx := t.Context()
	video := filepath.Join(dir, "clip.mp4")
	if err := command(ctx, "-f", "lavfi", "-i", "color=blue:s=160x90:r=24:d=2", "-f", "lavfi", "-i", "sine=duration=5", "-c:v", "libx264", "-threads", "2", video); err != nil {
		t.Fatal(err)
	}
	if err := Narrate(ctx, video, file(t, "cuts", cuts), file(t, "mute", "[[1.1,1.2]]"), filepath.Join(dir, "audio")); err != nil {
		t.Fatal(err)
	}
	pic := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for x := range 100 {
		for y := range 100 {
			pic.SetRGBA(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	if err := save(filepath.Join(dir, "card.png"), pic); err != nil {
		t.Fatal(err)
	}
	plan := file(t, "edit", `{"version":1,"fps":30,"canvas":[1920,1080],"audio_duration_seconds":2,"audio":"audio/narration.wav","background":[{"asset":"clip.mp4","start":0,"end":2}],"overlays":[{"asset":"card.png","start":0.5,"end":1.5}]}`)
	out := filepath.Join(dir, "review")
	if err := Assemble(ctx, dir, plan, out); err != nil {
		t.Fatal(err)
	}
	film := filepath.Join(out, "review.mp4")
	raw, err := exec.Command("ffmpeg", "-v", "error", "-i", film, "-vf", "crop=2:2:960:540", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(raw) != 60*12 {
		t.Fatal(len(raw), err)
	}
	for i := range 60 {
		red := raw[i*12] > 180
		if red != (i >= 15 && i < 45) {
			t.Fatalf("frame %d red=%v", i, red)
		}
	}
	if err := Assemble(ctx, dir, plan, out); err == nil {
		t.Fatal("overwrote review")
	}
}

// makeCodedClip encodes an identifiable H.264 clip with B-frames and scratch audio.
// Top half holds the clip identity color; bottom half ramps luminance by frame index.
func makeCodedClip(t *testing.T, path string, w, h, frames int, top color.RGBA, freq int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-y",
		"-f", "rawvideo", "-pix_fmt", "rgb24", "-s", fmt.Sprintf("%dx%d", w, h), "-r", "30", "-i", "pipe:0",
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:duration=4", freq),
		"-shortest", "-c:v", "libx264", "-bf", "2", "-g", "30", "-crf", "12", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-ar", "48000", "-b:a", "128k", "-threads", "2", path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	row := make([]byte, w*3)
	for f := range frames {
		ramp := byte(30 + f*3)
		for y := range h {
			var r, g, b byte
			if y < h/2 {
				r, g, b = top.R, top.G, top.B
			} else {
				r, g, b = ramp, ramp, ramp
			}
			for x := range w {
				row[x*3], row[x*3+1], row[x*3+2] = r, g, b
			}
			if _, err := stdin.Write(row); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("encode test clip %s: %v: %s", path, err, log.String())
	}
}

// toneEnergy measures narrow-band energy at freq Hz in a 48kHz signed 16-bit mono pcm buffer.
func toneEnergy(pcm []byte, startSample, count int, freq float64) float64 {
	var re, im float64
	step := 2 * math.Pi * freq / 48000
	for i := range count {
		idx := (startSample + i) * 2
		s := float64(int16(binary.LittleEndian.Uint16(pcm[idx : idx+2])))
		ang := step * float64(i)
		re += s * math.Cos(ang)
		im += s * math.Sin(ang)
	}
	return math.Hypot(re, im) / float64(count)
}

// failWriter accepts up to limit bytes and then fails with a fixed error.
type failWriter struct {
	limit, n int
	err      error
}

// Write enforces the byte limit before returning err.
func (w *failWriter) Write(p []byte) (int, error) {
	if w.n >= w.limit {
		return 0, w.err
	}
	take := min(len(p), w.limit-w.n)
	w.n += take
	if take < len(p) {
		return take, w.err
	}
	return take, nil
}

// TestFilmSplice
//
//	tests: Assemble, Conform, decodeSlot, production.tracks, production.encode, production.verify
//	behaviour: two B-frame clips with scratch audio splice cleanly without bleed or freeze
//	added: 2026-12-29
func TestFilmSplice(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	ctx := t.Context()
	makeCodedClip(t, filepath.Join(dir, "clip1.mp4"), 160, 90, 75, color.RGBA{220, 20, 20, 255}, 440)
	makeCodedClip(t, filepath.Join(dir, "clip2.mp4"), 320, 180, 66, color.RGBA{20, 20, 220, 255}, 880)
	audio := filepath.Join(dir, "narration.wav")
	if err := command(ctx, "-f", "lavfi", "-i", "sine=frequency=220:duration=2", "-ar", "48000", "-ac", "1", "-c:a", "pcm_s24le", audio); err != nil {
		t.Fatal(err)
	}
	plan := file(t, "edit", `{"version":1,"fps":30,"canvas":[1920,1080],"audio_duration_seconds":2,"audio":"narration.wav","background":[{"asset":"clip1.mp4","start":0,"end":1},{"asset":"clip2.mp4","start":1,"end":2}]}`)
	out := filepath.Join(dir, "review")
	if err := Assemble(ctx, dir, plan, out); err != nil {
		t.Fatal(err)
	}
	film := filepath.Join(out, "review.mp4")
	topRaw, err := exec.Command("ffmpeg", "-v", "error", "-i", film, "-vf", "crop=2:2:960:270", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(topRaw) != 60*12 {
		t.Fatal(len(topRaw), err)
	}
	botRaw, err := exec.Command("ffmpeg", "-v", "error", "-i", film, "-vf", "crop=2:2:960:810", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(botRaw) != 60*12 {
		t.Fatal(len(botRaw), err)
	}
	for i := range 60 {
		r, b := topRaw[i*12], topRaw[i*12+2]
		luma := int(botRaw[i*12])
		slotIdx := i
		if i < 30 {
			if r < 180 || b > 60 {
				t.Fatalf("frame %d expected clip1 red, got r=%d b=%d", i, r, b)
			}
		} else {
			slotIdx = i - 30
			if b < 180 || r > 60 {
				t.Fatalf("frame %d expected clip2 blue, got r=%d b=%d", i, r, b)
			}
		}
		want := 30 + slotIdx*3
		if math.Abs(float64(luma-want)) > 6 {
			t.Fatalf("frame %d (slot frame %d) luma=%d, want %d", i, slotIdx, luma, want)
		}
		if slotIdx > 0 {
			prev := int(botRaw[(i-1)*12])
			if luma <= prev {
				t.Fatalf("frame %d frozen or repeated: luma=%d <= prev=%d", i, luma, prev)
			}
		}
	}
	pcm, err := exec.Command("ffmpeg", "-v", "error", "-i", film, "-vn", "-ac", "1", "-ar", "48000", "-f", "s16le", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	dur := float64(len(pcm)/2) / 48000.0
	if math.Abs(dur-2.0) > 0.04 {
		t.Fatalf("decoded narration duration=%g, want 2.0", dur)
	}
	for _, off := range []int{4000, 52000} {
		nar := toneEnergy(pcm, off, 40000, 220)
		s1 := toneEnergy(pcm, off, 40000, 440)
		s2 := toneEnergy(pcm, off, 40000, 880)
		if nar < 1000 || s1 > nar*0.05 || s2 > nar*0.05 {
			t.Fatalf("audio at sample %d: nar(220)=%g scratch1(440)=%g scratch2(880)=%g", off, nar, s1, s2)
		}
	}
}

// TestFilmShortClip
//
//	tests: Assemble, decodeSlot, production.encode, timeline
//	behaviour: short clips and failing writers terminate cleanly without freezing or deadlocking
//	anti-test of: TestFilmSplice
//	added: 2026-12-29
func TestFilmShortClip(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	ctx := t.Context()
	shortClip := filepath.Join(dir, "short.mp4")
	makeCodedClip(t, shortClip, 160, 90, 15, color.RGBA{220, 20, 20, 255}, 440)
	audio := filepath.Join(dir, "narration.wav")
	if err := command(ctx, "-f", "lavfi", "-i", "sine=frequency=220:duration=1", "-ar", "48000", "-ac", "1", "-c:a", "pcm_s24le", audio); err != nil {
		t.Fatal(err)
	}
	plan := file(t, "edit", `{"version":1,"fps":30,"canvas":[1920,1080],"audio_duration_seconds":1,"audio":"narration.wav","background":[{"asset":"short.mp4","start":0,"end":1}]}`)
	if err := Assemble(ctx, dir, plan, filepath.Join(dir, "review")); err == nil {
		t.Fatal("accepted short background clip")
	}
	if err := timeline([]event{{Start: 0, End: 0.01}}, 0.01, true); err == nil {
		t.Fatal("accepted zero-frame background slot")
	}
	wantErr := errors.New("writer closed")
	boundCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := decodeSlot(boundCtx, shortClip, 15, &failWriter{limit: 1024, err: wantErr})
	if err == nil || !errors.Is(err, wantErr) {
		t.Fatalf("failing writer returned %v, want %v", err, wantErr)
	}
	if boundCtx.Err() != nil {
		t.Fatalf("decodeSlot timed out: %v", boundCtx.Err())
	}
}

// TestIndexEdits
//
//	tests: IndexEdits, readEdits, applyEdits, sourceTime, sourceRange, baselineDigest
//	behaviour: boundary-aware mapping, crossing spans and guarded edits preserve exact clocks
//	added: 2026-12-29
func TestIndexEdits(t *testing.T) {
	adjCuts := file(t, "adj", header+"1\t2\t0\t1\n2\t3\t1\t2\n")
	adjWords := file(t, "adjw", `{"segments":[{"words":[{"start":1.1,"end":1.9,"word":"first"},{"start":2.0,"end":2.0,"word":"at"},{"start":2.0,"end":2.8,"word":"second"}]}]}`)
	adjOut := filepath.Join(t.TempDir(), "adj-out")
	if err := Index(adjCuts, adjWords, adjOut); err != nil {
		t.Fatal(err)
	}
	var got []caption
	raw, err := os.ReadFile(filepath.Join(adjOut, "captions.json"))
	if err != nil || json.Unmarshal(raw, &got) != nil || len(got) != 2 {
		t.Fatalf("adj captions: %s %v", raw, err)
	}
	if got[0].Text != "first" || got[1].Text != "at second" {
		t.Fatalf("boundary zero-dur word duplicated or lost: %+v", got)
	}
	digest, err := baselineDigest(got)
	if err != nil {
		t.Fatal(err)
	}
	edits := file(t, "edits", fmt.Sprintf(`{"version":1,"baseline":%q,"edits":[{"cue":1,"action":"replace","expect_text":"first","text":"First!"},{"cue":2,"action":"split","at":1.4,"text":"at","right_text":"second"},{"cue":2,"action":"insert","start":1.85,"end":1.95,"text":"tail"}]}`, digest))
	revOut := filepath.Join(t.TempDir(), "rev-out")
	if err := IndexEdits(adjCuts, adjWords, edits, revOut); err != nil {
		t.Fatal(err)
	}
	got = nil
	raw, err = os.ReadFile(filepath.Join(revOut, "captions.json"))
	if err != nil || json.Unmarshal(raw, &got) != nil || len(got) != 4 {
		t.Fatalf("revised captions: %s %v", raw, err)
	}
	if got[0].Text != "First!" || !got[0].Edited || *got[1].SourceOut != 2.4 || *got[2].SourceIn != 2.4 || got[3].Text != "tail" || math.Abs(*got[3].SourceIn-2.85) > 1e-6 {
		t.Fatalf("unexpected revised captions: %+v", got)
	}
	// Noncontiguous and reordered source spans: source 50..51 -> edit 0..1, source 10..11 -> edit 1..2.
	reordered := file(t, "reord", header+"50\t51\t0\t1\n10\t11\t1\t2\n")
	boundWords := file(t, "bw", `{"segments":[{"words":[{"start":0.0,"end":1.0,"word":"left"}]},{"words":[{"start":1.0,"end":2.0,"word":"right"}]}]}`)
	emptyEd := file(t, "ed0", `{"version":1,"timeline":"edited","edits":[]}`)
	boundOut := filepath.Join(t.TempDir(), "bound-out")
	if err := IndexEdits(reordered, boundWords, emptyEd, boundOut); err != nil {
		t.Fatal(err)
	}
	got = nil
	raw, err = os.ReadFile(filepath.Join(boundOut, "captions.json"))
	if err != nil || json.Unmarshal(raw, &got) != nil || len(got) != 2 {
		t.Fatalf("boundary captions: %s %v", raw, err)
	}
	if *got[0].SourceIn != 50 || *got[0].SourceOut != 51 || *got[1].SourceIn != 10 || *got[1].SourceOut != 11 {
		t.Fatalf("interior cut boundary mis-mapped: %+v", got)
	}
	// Crossing caption across reordered noncontiguous spans preserves explicit per-span provenance.
	crossWords := file(t, "cw", `{"segments":[{"words":[{"start":0.5,"end":1.5,"word":"bridge"}]}]}`)
	crossOut := filepath.Join(t.TempDir(), "cross-out")
	if err := IndexEdits(reordered, crossWords, emptyEd, crossOut); err != nil {
		t.Fatal(err)
	}
	got = nil
	raw, err = os.ReadFile(filepath.Join(crossOut, "captions.json"))
	if err != nil || json.Unmarshal(raw, &got) != nil || len(got) != 1 {
		t.Fatalf("crossing caption: %s %v", raw, err)
	}
	if got[0].SourceIn != nil || got[0].SourceOut != nil || len(got[0].SourceSpans) != 2 || got[0].SourceSpans[0] != (sourceSpan{50.5, 51}) || got[0].SourceSpans[1] != (sourceSpan{10, 10.5}) {
		t.Fatalf("crossing caption provenance wrong: %+v", got[0])
	}
	// Splitting the crossing caption at the cut yields two single-span cues.
	splitCross := file(t, "sc", `{"version":1,"timeline":"edited","edits":[{"cue":1,"action":"split","expect_text":"bridge","at":1.0,"text":"bri","right_text":"dge"}]}`)
	splitOut := filepath.Join(t.TempDir(), "split-out")
	if err := IndexEdits(reordered, crossWords, splitCross, splitOut); err != nil {
		t.Fatal(err)
	}
	got = nil
	raw, err = os.ReadFile(filepath.Join(splitOut, "captions.json"))
	if err != nil || json.Unmarshal(raw, &got) != nil || len(got) != 2 {
		t.Fatalf("split crossing caption: %s %v", raw, err)
	}
	if *got[0].SourceIn != 50.5 || *got[0].SourceOut != 51 || *got[1].SourceIn != 10 || *got[1].SourceOut != 10.5 || len(got[0].SourceSpans) != 0 || len(got[1].SourceSpans) != 0 {
		t.Fatalf("split crossing provenance wrong: %+v", got)
	}
}

// TestIndexEditsReject
//
//	tests: IndexEdits, readEdits, applyEdits, sourceTime, sourceRange, baselineDigest
//	behaviour: trailing JSON, unguarded, stale, overlapping or crossing edits fail before output
//	anti-test of: TestIndexEdits
//	added: 2026-12-29
func TestIndexEditsReject(t *testing.T) {
	cPath := file(t, "cuts", cuts)
	wPath := file(t, "words", `{"segments":[{"words":[{"start":1.1,"end":1.8,"word":"hi"}]}]}`)
	bad := []string{
		`{"version":1,"edits":[]}{}`,
		`{"version":2,"edits":[]}`,
		`{"version":1,"timeline":"bad","edits":[]}`,
		`{"version":1,"baseline":"sha256:0000","edits":[]}`,
		`{"version":1,"edits":[{"cue":1,"action":"replace","text":"unguarded"}]}`,
		`{"version":1,"edits":[{"cue":1,"action":"replace","expect_text":"wrong","text":"x"}]}`,
		`{"version":1,"edits":[{"cue":1,"action":"bogus"}]}`,
		`{"version":1,"edits":[{"cue":9,"action":"delete","expect_text":"hi"}]}`,
		`{"version":1,"edits":[{"cue":1,"action":"replace","expect_text":"hi","text":"a"},{"cue":1,"action":"delete","expect_text":"hi"}]}`,
		`{"version":1,"edits":[{"cue":1,"action":"split","expect_text":"hi","at":0.9,"text":"a","right_text":"b"}]}`,
		`{"version":1,"edits":[{"cue":1,"action":"insert","expect_text":"hi","start":0.5,"end":0.9,"text":"overlap"}]}`,
		`{"version":1,"edits":[{"cue":1,"action":"insert","expect_text":"hi","start":1.5,"end":3.0,"text":"overrun"}]}`,
		`{"version":1,"edits":[{"cue":1,"action":"replace","expect_text":"hi","start":0.5,"end":1.5,"text":"crosses-cut"}]}`,
	}
	for i, b := range bad {
		out := filepath.Join(t.TempDir(), fmt.Sprintf("bad-%d", i))
		if err := IndexEdits(cPath, wPath, file(t, fmt.Sprintf("e-%d", i), b), out); err == nil {
			t.Fatalf("case %d accepted bad edit sheet: %s", i, b)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatalf("case %d created output dir", i)
		}
	}
}

// makeStageReveal encodes a 3-stage colored clip (10 frames each = 30 frames at 30fps).
func makeStageReveal(t *testing.T, path string, stages [3]color.RGBA) {
	t.Helper()
	const w, h = 160, 90
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-y",
		"-f", "rawvideo", "-pix_fmt", "rgb24", "-s", "160x90", "-r", "30", "-i", "pipe:0",
		"-c:v", "libx264", "-crf", "12", "-pix_fmt", "yuv420p", "-threads", "2", path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	row := make([]byte, w*3)
	for f := range 30 {
		c := stages[f/10]
		for x := range w {
			row[x*3], row[x*3+1], row[x*3+2] = c.R, c.G, c.B
		}
		for range h {
			if _, err := stdin.Write(row); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("encode reveal %s: %v: %s", path, err, log.String())
	}
}

// TestConformAnimatedReveal
//
//	tests: Conform, production.resolve, production.tracks, production.encode, isVideo
//	behaviour: conform animates reveal overlays across two backgrounds and honors explicit stills
//	added: 2026-12-29
func TestConformAnimatedReveal(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	deck := filepath.Join(dir, "deck")
	if err := os.Mkdir(deck, 0700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	makeCodedClip(t, filepath.Join(dir, "bg1.mp4"), 160, 90, 45, color.RGBA{220, 20, 20, 255}, 440)
	makeCodedClip(t, filepath.Join(dir, "bg2.mp4"), 160, 90, 45, color.RGBA{20, 20, 220, 255}, 880)
	audio := filepath.Join(dir, "narration.wav")
	if err := command(ctx, "-f", "lavfi", "-i", "sine=frequency=220:duration=2", "-ar", "48000", "-ac", "1", "-c:a", "pcm_s24le", audio); err != nil {
		t.Fatal(err)
	}
	stages := [3]color.RGBA{{20, 220, 20, 255}, {220, 220, 20, 255}, {20, 220, 220, 255}}
	makeStageReveal(t, filepath.Join(deck, "eq1.mp4"), stages)
	stillImg := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for x := range 160 {
		for y := range 90 {
			stillImg.SetRGBA(x, y, color.RGBA{240, 240, 240, 255})
		}
	}
	if err := save(filepath.Join(deck, "eq1.png"), stillImg); err != nil {
		t.Fatal(err)
	}
	animPlan := file(t, "anim", `{"version":1,"fps":30,"canvas":[1920,1080],"audio_duration_seconds":2,"audio":"narration.wav","background":[{"asset":"bg1.mp4","start":0,"end":1},{"asset":"bg2.mp4","start":1,"end":2}],"overlays":[{"asset":"unused.png","asset_id":"eq1","type":"equation","start":0.5,"end":1.5}]}`)
	animOut := filepath.Join(dir, "anim-out")
	if err := Conform(ctx, dir, animPlan, deck, "", animOut); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command("ffmpeg", "-v", "error", "-i", filepath.Join(animOut, "review.mp4"), "-vf", "crop=2:2:960:270", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(raw) != 60*12 {
		t.Fatal(len(raw), err)
	}
	checkColor := func(frame int, want color.RGBA, label string) {
		t.Helper()
		r, g, b := int(raw[frame*12]), int(raw[frame*12+1]), int(raw[frame*12+2])
		if math.Abs(float64(r-int(want.R))) > 35 || math.Abs(float64(g-int(want.G))) > 35 || math.Abs(float64(b-int(want.B))) > 35 {
			t.Fatalf("frame %d (%s): got rgb(%d,%d,%d), want ~(%d,%d,%d)", frame, label, r, g, b, want.R, want.G, want.B)
		}
	}
	for _, f := range []int{0, 14} {
		checkColor(f, color.RGBA{220, 20, 20, 255}, "bg1")
	}
	for _, f := range []int{15, 24} {
		checkColor(f, stages[0], "stage0")
	}
	for _, f := range []int{25, 30, 34} {
		checkColor(f, stages[1], "stage1")
	}
	for _, f := range []int{35, 44} {
		checkColor(f, stages[2], "stage2")
	}
	for _, f := range []int{45, 59} {
		checkColor(f, color.RGBA{20, 20, 220, 255}, "bg2")
	}
	stillPlan := file(t, "still", `{"version":1,"fps":30,"canvas":[1920,1080],"audio_duration_seconds":2,"audio":"narration.wav","background":[{"asset":"bg1.mp4","start":0,"end":1},{"asset":"bg2.mp4","start":1,"end":2}],"overlays":[{"asset":"unused.png","asset_id":"eq1","type":"equation","still":true,"start":0.5,"end":1.5}]}`)
	stillOut := filepath.Join(dir, "still-out")
	if err := Conform(ctx, dir, stillPlan, deck, "", stillOut); err != nil {
		t.Fatal(err)
	}
	raw, err = exec.Command("ffmpeg", "-v", "error", "-i", filepath.Join(stillOut, "review.mp4"), "-vf", "crop=2:2:960:540", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(raw) != 60*12 {
		t.Fatal(len(raw), err)
	}
	for _, f := range []int{15, 30, 44} {
		checkColor(f, color.RGBA{240, 240, 240, 255}, "explicit-still")
	}
	badStillPlan := file(t, "badstill", `{"version":1,"fps":30,"canvas":[1920,1080],"audio_duration_seconds":2,"audio":"narration.wav","background":[{"asset":"bg1.mp4","start":0,"end":1},{"asset":"bg2.mp4","start":1,"end":2}],"overlays":[{"asset":"deck/eq1.mp4","still":true,"start":0.5,"end":1.5}]}`)
	if err := Assemble(ctx, dir, badStillPlan, filepath.Join(dir, "bad-out")); err == nil {
		t.Fatal("accepted still event pointing at video asset")
	}
	if err := save(filepath.Join(deck, "badvid.png"), stillImg); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(deck, "badvid.mp4"), 0700); err != nil {
		t.Fatal(err)
	}
	badVidPlan := file(t, "badvid", `{"version":1,"fps":30,"canvas":[1920,1080],"audio_duration_seconds":2,"audio":"narration.wav","background":[{"asset":"bg1.mp4","start":0,"end":1},{"asset":"bg2.mp4","start":1,"end":2}],"overlays":[{"asset":"unused.png","asset_id":"badvid","type":"equation","start":0.5,"end":1.5}]}`)
	if err := Conform(ctx, dir, badVidPlan, deck, "", filepath.Join(dir, "badvid-out")); err == nil {
		t.Fatal("silently fell back to png when mp4 path was invalid")
	}
}

// TestPrompt
//
//	tests: Prompt, relURL
//	behaviour: prompt writes a paced, escaped standalone teleprompter with verified card previews
//	added: 2026-12-29
func TestPrompt(t *testing.T) {
	dir := t.TempDir()
	deck := filepath.Join(dir, "proof#1")
	if err := os.Mkdir(deck, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deck, "card_one.png"), []byte("png"), 0600); err != nil {
		t.Fatal(err)
	}
	script := file(t, "script.md", "## 1. Intro\n\n[CARD card_one]\n\nHello </script><script>bad()</script>.\n\n[HOLD 3: beat]")
	style := file(t, "style.json", `{"Pace":{"Letter":0.1,"Comma":0.1,"Sentence":0.2}}`)
	out := filepath.Join(dir, "prompt.html")
	if err := Prompt(script, style, deck, out); err != nil {
		t.Fatal(err)
	}
	html, err := os.ReadFile(out)
	if err != nil || bytes.Contains(html, []byte("</script><script>bad")) || !bytes.Contains(html, []byte("proof%231/card_one.png")) {
		t.Fatalf("bad teleprompter html: %v", err)
	}
	if err := Prompt(script, style, deck, out); err == nil {
		t.Fatal("overwrote existing prompter html")
	}
}

// TestPromptReject
//
//	tests: Prompt
//	behaviour: prompt refuses non-html paths, invalid pace, empty scripts and missing cards
//	anti-test of: TestPrompt
//	added: 2026-12-29
func TestPromptReject(t *testing.T) {
	dir := t.TempDir()
	script := file(t, "s.md", "## 1. Intro\n\n[CARD missing_card]\n\nHello.")
	style := file(t, "st.json", `{"Pace":{"Letter":0.1}}`)
	if err := Prompt(script, style, "", filepath.Join(dir, "out.txt")); err == nil {
		t.Fatal("accepted non-html output")
	}
	if err := Prompt(script, file(t, "badpace.json", `{"Pace":{"Letter":0}}`), "", filepath.Join(dir, "p1.html")); err == nil {
		t.Fatal("accepted zero pace")
	}
	if err := Prompt(file(t, "nosec.md", "no heading"), style, "", filepath.Join(dir, "p2.html")); err == nil {
		t.Fatal("accepted script without sections")
	}
	if err := Prompt(script, style, dir, filepath.Join(dir, "p3.html")); err == nil {
		t.Fatal("accepted missing deck card")
	}
}

// TestTimeline
//
//	tests: timeline, asset, readPlan, production.resolve, save
//	behaviour: gaps, overlaps, missing sources and escaped paths never reach the encoder
//	anti-test of: TestFilm
//	added: 2026-12-29
func TestTimeline(t *testing.T) {
	for _, track := range [][]event{nil, {{Start: 1, End: 2}}, {{End: 3}}, {{End: 1}, {Start: .5, End: 2}}, {{End: 1}}} {
		if timeline(track, 2, true) == nil {
			t.Fatal(track)
		}
	}
	root := t.TempDir()
	if err := os.Symlink(file(t, "outside", ""), filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"escape", "../x", "/x", "missing", ".", "x\ny"} {
		if _, err := asset(root, name); err == nil {
			t.Fatal(name)
		}
	}
	if _, err := readPlan(file(t, "edl", `{"version":2}`)); err == nil {
		t.Fatal("unknown version")
	}
	p := production{Audio: "missing"}
	if err := p.resolve(root, "", ""); err == nil {
		t.Fatal("missing audio")
	}
	if err := save(root, nil); err == nil {
		t.Fatal("overwrote directory")
	}
}

// TestCards
//
//	tests: Cards, writeSheet, saveCards, writeFrames, reveal
//	behaviour: a new deck produces a film frame, a reveal and a cue sheet using the named font
//	added: 2026-12-29
func TestCards(t *testing.T) {
	font := os.Getenv("TONLOC_FONT")
	if font == "" {
		t.Skip("set TONLOC_FONT to an Iosevka collection")
	}
	deck := filepath.Dir(file(t, "cards.json", `[{"ID":"one","Text":"hello","Kind":"said","Seconds":1}]`))
	if err := os.WriteFile(filepath.Join(deck, "page.md"), []byte("## section\n\n[CARD one]\n\nhello"), 0600); err != nil {
		t.Fatal(err)
	}
	style := file(t, "style", `{"Scripts":["page.md"],"Pace":{"Letter":1},"Reveals":{"one":["h","hello"]}}`)
	out := filepath.Join(t.TempDir(), "proof")
	if err := Cards(t.Context(), deck, style, font, out); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"page-timing.json", "one.png", "one.mp4", "all.png"} {
		if st, err := os.Stat(filepath.Join(out, name)); err != nil || st.Size() == 0 {
			t.Fatal(name, err)
		}
	}
	if err := Cards(t.Context(), deck, style, font, out); err == nil {
		t.Fatal("overwrote deck")
	}
}

// TestLegacyClock
//
//	tests: writeSheet
//	behaviour: the previous script reproduces the previous timing and the edited page runs longer
//	added: 2026-12-29
func TestLegacyClock(t *testing.T) {
	path := os.Getenv("TONLOC_OLD_SCRIPT")
	if path == "" {
		t.Skip("requires original production")
	}
	dir := os.Getenv("TONLOC_LAMB")
	raw, err := os.ReadFile("testdata/lamb.json")
	if err != nil {
		t.Fatal(err)
	}
	var style cards.Style
	if err = json.Unmarshal(raw, &style); err != nil {
		t.Fatal(err)
	}
	d, err := cards.Load(os.DirFS(dir), nil, style)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, filepath.Join(dir, "script.md")} {
		root, err := os.OpenRoot(filepath.Dir(p))
		if err != nil {
			t.Fatal(err)
		}
		out := t.TempDir()
		if err = writeSheet(root, d, style, filepath.Base(p), out); err != nil {
			t.Fatal(err)
		}
		root.Close()
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		timing, err := cards.Time(string(data), style.Pace)
		if err != nil {
			t.Fatal(err)
		}
		if p == path {
			old, err := os.ReadFile(filepath.Join(dir, "../out/timing.md"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.SplitN(string(old), "with the quiet", 2)[1] != strings.SplitN(timing.Sheet(d), "with the quiet", 2)[1] || cards.Clock(timing.Total) != "26:04" {
				t.Fatal(timing.Total)
			}
		} else if len(timing.Cues) != 56 || math.Abs(timing.Total-1641.6337) > .00001 {
			t.Fatal(timing.Total)
		}
	}
}

// TestFixtureDecks
//
//	tests: Cards, writeFrames, saveCards, writeSheet, reveal
//	behaviour: both input formats render complete decks and the approved stills keep their bytes
//	added: 2026-12-29
func TestFixtureDecks(t *testing.T) {
	l, m, f := os.Getenv("TONLOC_LAMB"), os.Getenv("TONLOC_MIAMI"), os.Getenv("TONLOC_FONT")
	if l == "" || m == "" || f == "" {
		t.Skip("private production roots required")
	}
	for _, fixture := range []struct {
		folder, style string
		count         int
	}{{l, "lamb", 56}, {filepath.Join(m, "miami-production/card-generator"), "miami", 36}} {
		out := filepath.Join(t.TempDir(), "proof")
		if err := Cards(t.Context(), fixture.folder, "testdata/"+fixture.style+".json", f, out); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(out, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var list []cards.Card
		if err = json.Unmarshal(raw, &list); err != nil || len(list) != fixture.count {
			t.Fatal(err, len(list))
		}
		for _, c := range list {
			img, err := os.ReadFile(filepath.Join(out, c.ID+".png"))
			if err != nil || len(img) < 2000 {
				t.Fatal(c.ID, err)
			}
			if fixture.folder == l {
				ref, err := os.ReadFile(filepath.Join(l, "../out", c.ID+".png"))
				if err != nil || !bytes.Equal(img, ref) {
					t.Fatal(c.ID, err)
				}
			}
		}
		if fixture.folder == l {
			entries, err := os.ReadDir(filepath.Join(out, "plates"))
			if err != nil || len(entries) != 72 {
				t.Fatal(err, len(entries))
			}
			for _, entry := range entries {
				a, err := os.ReadFile(filepath.Join(out, "plates", entry.Name()))
				if err != nil {
					t.Fatal(err)
				}
				b, err := os.ReadFile(filepath.Join(l, "../out/lamb", entry.Name()))
				if err != nil || !bytes.Equal(a, b) {
					t.Fatal(entry.Name(), err)
				}
			}
		} else {
			p, err := readPlan(filepath.Join(m, "miami-production/composite/edit-decision-list.json"))
			if err != nil || len(p.Background) != 74 || len(p.Overlays) != 46 || p.Duration != 1472.1 {
				t.Fatal(err)
			}
			if err = p.resolve(m, out, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
}
