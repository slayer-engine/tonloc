// Package tonloc prepares narrated films from timed media and editorial decisions.
package tonloc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	xdraw "golang.org/x/image/draw"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// production is the versioned editorial interchange, in edited seconds.
type production struct {
	Version, FPS         int
	Canvas               []int
	Duration             float64 `json:"audio_duration_seconds"`
	Audio                string
	Background, Overlays []event
	Notes                []string
}

// event places a source at its beginning. End is exclusive.
// Still marks an intentional still overlay even when an animated reveal exists.
type event struct {
	Start, End                        float64
	Asset, Scene, Note, Purpose, Type string
	ID                                string `json:"asset_id"`
	Context                           string `json:"transcript_context"`
	Still                             bool   `json:"still,omitempty"`
}

// isVideo reports whether a resolved overlay path names a video clip.
func isVideo(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mov", ".mkv", ".webm":
		return true
	default:
		return false
	}
}

// timeline requires complete background coverage but permits gaps between overlays.
func timeline(events []event, total float64, base bool) error {
	cursor := 0.0
	for i, e := range events {
		if e.Start < cursor || e.End <= e.Start || e.End > total || base && e.Start != cursor {
			return fmt.Errorf("event %d (%s): invalid interval %g..%g after %g", i, e.Asset, e.Start, e.End, cursor)
		}
		if base && int(math.Round(e.End*30)) <= int(math.Round(e.Start*30)) {
			return fmt.Errorf("event %d (%s): interval %g..%g rounds to zero frames", i, e.Asset, e.Start, e.End)
		}
		cursor = e.End
	}
	if base && cursor != total {
		return fmt.Errorf("background ends at %g, want %g", cursor, total)
	}
	return nil
}

// asset confines references to regular files inside the production directory.
func asset(root, name string) (string, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\r\n\x00") {
		return "", fmt.Errorf("invalid asset %q", name)
	}
	p, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("asset escapes project: %s", name)
	}
	info, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular asset: %s", name)
	}
	return p, nil
}

// readPlan checks the whole cut before creating any output.
func readPlan(path string) (*production, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p production
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid(raw) {
		return nil, fmt.Errorf("invalid edit list")
	}
	if err = dec.Decode(&p); err != nil {
		return nil, err
	}
	if p.Version != 1 || p.FPS != 30 || len(p.Canvas) != 2 || p.Canvas[0] != 1920 || p.Canvas[1] != 1080 || p.Duration <= 0 || p.Duration > 86400 {
		return nil, fmt.Errorf("expected version 1, 1920 by 1080 at 30 fps, up to one day")
	}
	if err = timeline(p.Background, p.Duration, true); err != nil {
		return nil, err
	}
	if err = timeline(p.Overlays, p.Duration, false); err != nil {
		return nil, err
	}
	return &p, nil
}

// resolve substitutes new narration and regenerated editorial cards when supplied.
func (p *production) resolve(root, deck, master string) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	if master != "" {
		p.Audio, err = filepath.Abs(master)
		if err == nil {
			var st os.FileInfo
			st, err = os.Stat(p.Audio)
			if err == nil && !st.Mode().IsRegular() {
				return fmt.Errorf("expected master file")
			}
		}
	} else {
		p.Audio, err = asset(root, p.Audio)
	}
	if err != nil {
		return err
	}
	if deck != "" {
		deck, err = filepath.Abs(deck)
		if err != nil {
			return err
		}
		deck, err = filepath.EvalSymlinks(deck)
		if err != nil {
			return err
		}
	}
	for k, track := range [][]event{p.Background, p.Overlays} {
		for i, e := range track {
			dir, name := root, e.Asset
			if k == 1 && deck != "" {
				switch e.Type {
				case "quote", "code", "comparison", "metric", "metric_pair", "equation":
					dir, name = deck, e.ID+".png"
					if !e.Still {
						clip, clipErr := asset(deck, e.ID+".mp4")
						if clipErr == nil {
							track[i].Asset = clip
							continue
						}
						if !errors.Is(clipErr, os.ErrNotExist) {
							return fmt.Errorf("overlay %d (%s): %w", i, e.ID, clipErr)
						}
					}
				}
			}
			track[i].Asset, err = asset(dir, name)
			if err != nil {
				return err
			}
			if k == 1 && e.Still && isVideo(track[i].Asset) {
				return fmt.Errorf("overlay %d (%s): still event cannot use video asset", i, e.ID)
			}
		}
	}
	return nil
}

// preparePNG keeps full-frame alpha and letterboxes smaller stills.
func preparePNG(source, target string) error {
	dst := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
	if source != "" {
		f, err := os.Open(source)
		if err != nil {
			return err
		}
		defer f.Close()
		pic, err := png.Decode(f)
		if err != nil {
			return err
		}
		b := pic.Bounds()
		if b != dst.Bounds() {
			draw.Draw(dst, dst.Bounds(), image.NewUniform(color.RGBA{13, 18, 29, 255}), image.Point{}, draw.Src)
			ratio := min(1, 1920/float64(b.Dx()), 1080/float64(b.Dy()))
			w, h := int(float64(b.Dx())*ratio), int(float64(b.Dy())*ratio)
			x, y := (1920-w)/2, (1080-h)/2
			xdraw.CatmullRom.Scale(dst, image.Rect(x, y, x+w, y+h), pic, b, draw.Over, nil)
		} else {
			draw.Draw(dst, b, pic, b.Min, draw.Src)
		}
	}
	return save(target, layer{dst})
}

// save reports delayed disk errors too.
func save(path string, img image.Image) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if err = png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// frameBytes is the byte length of one 1920 by 1080 yuv420p frame.
const frameBytes = 1920 * 1080 * 3 / 2

// tracks builds the overlay concat stream. Background slots are decoded per slot
// in presentation order to avoid concat demuxer decode-time cuts and scratch-audio truncation.
func (p *production) tracks(dir string) error {
	var art strings.Builder
	if err := preparePNG("", filepath.Join(dir, "blank.png")); err != nil {
		return err
	}
	art.WriteString("ffconcat version 1.0\n")
	cursor := 0.0
	for i, e := range p.Overlays {
		if e.Start > cursor {
			fmt.Fprintf(&art, "file blank.png\noption framerate 30\nduration %.6f\n", e.Start-cursor)
		}
		if isVideo(e.Asset) {
			fmt.Fprintf(&art, "file blank.png\noption framerate 30\nduration %.6f\n", e.End-e.Start)
		} else {
			name := fmt.Sprintf("art-%04d.png", i)
			if err := preparePNG(e.Asset, filepath.Join(dir, name)); err != nil {
				return err
			}
			fmt.Fprintf(&art, "file %s\noption framerate 30\nduration %.6f\n", name, e.End-e.Start)
		}
		cursor = e.End
	}
	if cursor < p.Duration {
		fmt.Fprintf(&art, "file blank.png\noption framerate 30\nduration %.6f\n", p.Duration-cursor)
	}
	art.WriteString("file blank.png\noption framerate 30\n")
	return os.WriteFile(filepath.Join(dir, "overlays.ffconcat"), []byte(art.String()), 0600)
}

// decodeSlot decodes one background clip into exact 30fps raw frames in presentation order.
// Scratch audio is ignored and clips shorter than their slot fail instead of freezing.
func decodeSlot(ctx context.Context, asset string, frames int, dst io.Writer) error {
	slotCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	vf := fmt.Sprintf("setpts=PTS-STARTPTS,fps=30:start_time=0,trim=start_frame=0:end_frame=%d,scale=1920:1080:force_original_aspect_ratio=decrease:flags=lanczos,pad=1920:1080:(ow-iw)/2:(oh-ih)/2:color=0x0d121d,setsar=1,format=yuv420p", frames)
	cmd := exec.CommandContext(slotCtx, "ffmpeg", "-nostdin", "-v", "error", "-an", "-i", asset, "-vf", vf, "-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "yuv420p", "-")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		return err
	}
	n, copyErr := io.Copy(dst, stdout)
	if copyErr != nil {
		cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		return fmt.Errorf("decode %s: %w", asset, copyErr)
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("decode %s: %w: %s", asset, err, log.String())
	}
	want := int64(frames) * frameBytes
	if n != want {
		return fmt.Errorf("slot %s: decoded %d frames (%d bytes), want %d", asset, n/frameBytes, n, frames)
	}
	return nil
}

// command never interprets filenames or captions as shell input.
func command(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-nostdin", "-v", "error", "-n", "-filter_complex_threads", "2"}, args...)...)
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, log.String())
	}
	return nil
}

// encode takes sound only from the narration. Each background slot is decoded in
// presentation order and verified for exact frame count before reaching the encoder.
func (p *production) encode(ctx context.Context, dir string) error {
	encCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := []string{"-nostdin", "-v", "error", "-n", "-filter_complex_threads", "2", "-f", "rawvideo", "-pix_fmt", "yuv420p", "-s", "1920x1080", "-r", "30", "-i", "pipe:0", "-f", "concat", "-safe", "0", "-i", filepath.Join(dir, "overlays.ffconcat"), "-i", p.Audio}
	var graph strings.Builder
	graph.WriteString("[0:v]setpts=PTS-STARTPTS[base];[1:v]format=rgba[art];[base][art]overlay=eof_action=pass:format=yuv420[v0]")
	cur := "v0"
	animIdx := 0
	for i, e := range p.Overlays {
		if !isVideo(e.Asset) {
			continue
		}
		startFrame := int(math.Round(e.Start * 30))
		endFrame := int(math.Round(e.End * 30))
		slotFrames := endFrame - startFrame
		if slotFrames <= 0 {
			return fmt.Errorf("overlay %d (%s): interval rounds to zero frames", i, e.Asset)
		}
		if err := decodeSlot(encCtx, e.Asset, slotFrames, io.Discard); err != nil {
			return fmt.Errorf("overlay %d: %w", i, err)
		}
		inIdx := 3 + animIdx
		args = append(args, "-an", "-i", e.Asset)
		next := fmt.Sprintf("v%d", animIdx+1)
		fmt.Fprintf(&graph, ";[%d:v]setpts=PTS-STARTPTS,fps=30:start_time=0,trim=start_frame=0:end_frame=%d,scale=1920:1080:force_original_aspect_ratio=decrease:flags=lanczos,pad=1920:1080:(ow-iw)/2:(oh-ih)/2:color=0x0d121d,setsar=1,setpts=PTS+%d/30/TB[ov%d];[%s][ov%d]overlay=eof_action=pass:enable='between(n,%d,%d)':format=yuv420[%s]", inIdx, slotFrames, startFrame, animIdx, cur, animIdx, startFrame, endFrame-1, next)
		cur = next
		animIdx++
	}
	fmt.Fprintf(&graph, ";[%s]format=yuv420p[v]", cur)
	args = append(args, "-filter_complex", graph.String(), "-map", "[v]", "-map", "2:a:0", "-t", fmt.Sprint(p.Duration), "-fps_mode", "cfr", "-r", "30", "-c:v", "libx264", "-threads", "2", "-preset", "ultrafast", "-crf", "17", "-c:a", "aac", "-ar", "48000", "-b:a", "192k", "-movflags", "+faststart", filepath.Join(dir, "review.mp4"))
	cmd := exec.CommandContext(encCtx, "ffmpeg", args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		return err
	}
	for i, e := range p.Background {
		frames := int(math.Round(e.End*30)) - int(math.Round(e.Start*30))
		if err := decodeSlot(encCtx, e.Asset, frames, stdin); err != nil {
			stdin.Close()
			cancel()
			_ = cmd.Wait()
			if log.Len() > 0 {
				return fmt.Errorf("background %d: %w (encoder: %s)", i, err, log.String())
			}
			return fmt.Errorf("background %d: %w", i, err)
		}
	}
	if err := stdin.Close(); err != nil {
		cancel()
		_ = cmd.Wait()
		return err
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, log.String())
	}
	return nil
}

// verify rejects silent, truncated or off-clock exports.
func (p *production) verify(ctx context.Context, path string) error {
	data, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_streams", "-of", "json", path).Output()
	if err != nil {
		return err
	}
	var probe struct {
		Streams []struct {
			Codec         string `json:"codec_name"`
			Frames        string `json:"nb_frames"`
			Width, Height int
			Duration      string
		}
	}
	if err = json.Unmarshal(data, &probe); err != nil {
		return err
	}
	if len(probe.Streams) != 2 {
		return fmt.Errorf("expected picture and narration")
	}
	v, a := probe.Streams[0], probe.Streams[1]
	seconds, err := strconv.ParseFloat(a.Duration, 64)
	if err != nil || a.Codec != "aac" || math.Abs(seconds-p.Duration) > 0.04 || v.Width != 1920 || v.Height != 1080 || v.Codec != "h264" || v.Frames != fmt.Sprint(int(math.Round(30*p.Duration))) {
		return fmt.Errorf("export does not match plan: %+v", probe.Streams)
	}
	return nil
}

// Assemble renders a version-one edit list into a new review directory.
func Assemble(ctx context.Context, root, plan, out string) error {
	return Conform(ctx, root, plan, "", "", out)
}

// Conform uses an optional deck and narration in place of the editorial references.
func Conform(ctx context.Context, root, plan, deck, master, out string) error {
	p, err := readPlan(plan)
	if err == nil {
		err = p.resolve(root, deck, master)
	}
	if err != nil {
		return err
	}
	if err = os.Mkdir(out, 0700); err != nil {
		return err
	}
	if err = p.tracks(out); err != nil {
		return err
	}
	if err = p.encode(ctx, out); err != nil {
		return err
	}
	return p.verify(ctx, filepath.Join(out, "review.mp4"))
}

// layer keeps one pixel format across opaque stills and transparent gaps.
// Alternating rgb and rgba restarts the overlay filter and loses held cards.
type layer struct{ *image.NRGBA }

// Opaque asks the png encoder to retain alpha even for solid artwork.
func (layer) Opaque() bool { return false }
