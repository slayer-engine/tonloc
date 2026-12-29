package tonloc

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/slayer-engine/tonloc/internal/cards"
	xdraw "golang.org/x/image/draw"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Cards draws a contact sheet, the full deck, plates and script cue sheets.
// The code face is a caller-supplied Iosevka collection.
func Cards(ctx context.Context, folder, style, font, out string) error {
	raw, err := os.ReadFile(style)
	if err != nil {
		return err
	}
	var look cards.Style
	if err = json.Unmarshal(raw, &look); err != nil {
		return err
	}
	fonts, err := cards.Open(font)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer root.Close()
	d, err := cards.Load(root.FS(), fonts, look)
	if err != nil {
		return err
	}
	if err = d.Sources(); err != nil {
		return err
	}
	if err = os.Mkdir(out, 0700); err != nil {
		return err
	}
	for _, name := range look.Scripts {
		if err = writeSheet(root, d, look, name, out); err != nil {
			return err
		}
	}
	if err = saveCards(ctx, d, look, out); err != nil {
		return err
	}
	if err = writeFrames(root, d, out); err != nil {
		return err
	}
	return d.Gallery(out)
}

// writeSheet keeps exact seconds beside the editor's rounded copy.
func writeSheet(root *os.Root, d *cards.Deck, look cards.Style, name, out string) error {
	data, err := root.ReadFile(name)
	if err != nil {
		return err
	}
	if look.Pace.Letter <= 0 || look.Pace.Comma < 0 || look.Pace.Sentence < 0 {
		return fmt.Errorf("invalid reading pace")
	}
	t, err := cards.Time(string(data), look.Pace)
	if err != nil {
		return err
	}
	if len(t.Parts) == 0 {
		return fmt.Errorf("no sections in %s", name)
	}
	ids := map[string]bool{}
	for _, c := range d.Cards {
		ids[c.ID] = true
	}
	for _, cue := range t.Cues {
		if !ids[cue.Card] {
			return fmt.Errorf("unknown cue %s", cue.Card)
		}
	}
	prefix := filepath.Join(out, strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))+"-timing")
	raw, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(prefix+".json", raw, 0600); err != nil {
		return err
	}
	return os.WriteFile(prefix+".md", []byte(t.Sheet(d)), 0600)
}

// saveCards lays out five thumbnails per row, in manuscript order.
func saveCards(ctx context.Context, d *cards.Deck, look cards.Style, out string) error {
	const across, w, h, gap = 5, 480, 270, 8
	sheet := image.NewRGBA(image.Rect(0, 0, across*(w+gap), ((len(d.Cards)+across-1)/across)*(h+gap)))
	for i, c := range d.Cards {
		if err := ctx.Err(); err != nil {
			return err
		}
		img, err := d.Draw(c)
		if err != nil {
			return err
		}
		if err = save(filepath.Join(out, c.ID+".png"), img); err != nil {
			return err
		}
		x, y := i%across*(w+gap), i/across*(h+gap)
		xdraw.ApproxBiLinear.Scale(sheet, image.Rect(x, y, x+w, y+h), img, img.Bounds(), xdraw.Src, nil)
		if stages := look.Reveals[c.ID]; len(stages) > 0 {
			if err = reveal(ctx, d, c, stages, out); err != nil {
				return err
			}
		}
	}
	return save(filepath.Join(out, "all.png"), sheet)
}

// reveal advances through authored stages for equal parts of a card's duration.
func reveal(ctx context.Context, d *cards.Deck, c cards.Card, stages []string, out string) error {
	if c.Seconds <= 0 {
		return fmt.Errorf("missing reveal duration")
	}
	for i, text := range stages {
		c.Text = text
		img, err := d.Draw(c)
		if err != nil {
			return err
		}
		if err = save(filepath.Join(out, fmt.Sprintf("%s-%03d.png", c.ID, i)), img); err != nil {
			return err
		}
	}
	return command(ctx, "-framerate", fmt.Sprint(float64(len(stages))/c.Seconds), "-i", filepath.Join(out, c.ID+"-%03d.png"), "-r", "30", "-t", fmt.Sprint(c.Seconds), "-pix_fmt", "yuv420p", "-c:v", "libx264", "-threads", "2", filepath.Join(out, c.ID+".mp4"))
}

// writeFrames preserves the source filenames under plates.
func writeFrames(root *os.Root, d *cards.Deck, out string) error {
	entries, err := fs.ReadDir(root.FS(), "plates")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	dir := filepath.Join(out, "plates")
	if err = os.Mkdir(dir, 0700); err != nil {
		return err
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".png" {
			continue
		}
		img, err := d.Frame(entry.Name())
		if err != nil {
			return err
		}
		if err = save(filepath.Join(dir, entry.Name()), img); err != nil {
			return err
		}
	}
	return nil
}
