package cards

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Least is the smallest letter on any card, in pixels. A frame is watched
// on a phone at a fifth of its size, and this is still read there.
const Least = 34

// Fonts are the three faces: words people said, words about them, and code.
type Fonts struct {
	Said, Label, Code *sfnt.Font
	faces             map[string]font.Face
}

// The faces the slayer site uses, where macos and the host's own folder have
// them.
const (
	saidFile  = "/System/Library/Fonts/Supplemental/Iowan Old Style.ttc"
	labelFile = "/System/Library/Fonts/Avenir Next.ttc"
)

// Open finds the faces.
func Open(codeFile string) (*Fonts, error) {
	f := &Fonts{faces: map[string]font.Face{}}
	for _, w := range []struct {
		to   **sfnt.Font
		file string
		name string
	}{
		{&f.Said, saidFile, "Iowan Old Style Roman"},
		{&f.Label, labelFile, "Avenir Next Demi Bold"},
		{&f.Code, codeFile, "Iosevka"},
	} {
		found, err := f.find(w.file, w.name)
		if err != nil {
			return nil, err
		}
		*w.to = found
	}
	return f, nil
}

// find is the font of a name inside a collection.
func (f *Fonts) find(file, name string) (*sfnt.Font, error) {
	src, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	count, err := members(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	var names []string
	for i := range count {
		raw, err := member(src, i)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		one, err := opentype.Parse(raw)
		if err != nil {
			continue // a face this package cannot read is not the one wanted
		}
		if fullName(one) == name {
			return one, nil
		}
		names = append(names, fullName(one))
	}
	return nil, fmt.Errorf("%s has no %q; it has %s", file, name,
		strings.Join(names[:min(len(names), 12)], ", "))
}

// face is a font at a size.
func (f *Fonts) face(from *sfnt.Font, size float64) font.Face {
	key := fmt.Sprintf("%p %.1f", from, size)
	if have, ok := f.faces[key]; ok {
		return have
	}
	made, err := opentype.NewFace(from, &opentype.FaceOptions{Size: size, DPI: 72})
	if err != nil {
		panic(err) // only a size below nothing does this
	}
	f.faces[key] = made
	return made
}

// wide is how far a run of letters goes.
func wide(face font.Face, s string) float64 {
	return float64(font.MeasureString(face, s)) / 64
}

// write puts letters down with their foot on y, and says where they end.
func write(img *image.RGBA, face font.Face, c color.RGBA, x, y float64, s string) float64 {
	d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face,
		Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(y * 64)}}
	d.DrawString(s)
	return float64(d.Dot.X) / 64
}

// wrap breaks text into lines no wider than room. It uses the fewest lines
// that fit, then draws the edge in until the lines are even, so a card
// never ends on one lonely word.
func wrap(face font.Face, text string, room float64) []string {
	lines := greedy(face, text, room)
	least := len(lines)
	for r := room * 0.98; r > room*0.5; r *= 0.98 {
		next := greedy(face, text, r)
		if len(next) != least {
			break
		}
		lines = next
	}
	return lines
}

// greedy fills each line before it starts another. A newline in the text
// is kept.
func greedy(face font.Face, text string, room float64) []string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		now := ""
		for _, w := range strings.Fields(para) {
			try := strings.TrimSpace(now + " " + w)
			if now != "" && wide(face, try) > room {
				out = append(out, now)
				try = w
			}
			now = try
		}
		out = append(out, now)
	}
	return out
}

// set is text laid out: its face, its lines and how far apart they are.
type set struct {
	face  font.Face
	lines []string
	step  float64
}

// tall is the height the lines take.
func (s set) tall() float64 { return float64(len(s.lines)) * s.step }

// fit lays text out as large as it can be, up to most, inside a space.
// It fails if the text still overflows at the minimum readable size.
func (f *Fonts) fit(from *sfnt.Font, text string, w, h, most float64) (set, error) {
	if w <= 0 || h <= 0 {
		return set{}, fmt.Errorf("text box has no room")
	}
	for size := most; size >= Least; size -= 2 {
		face := f.face(from, size)
		s := set{face, wrap(face, text, w), size * 1.28}
		if s.tall() <= h && widest(s) <= w {
			return s, nil
		}
	}
	return set{}, fmt.Errorf("text overflows box at minimum size %d", Least)
}

// widest is the longest line.
func widest(s set) float64 {
	most := 0.0
	for _, l := range s.lines {
		most = max(most, wide(s.face, l))
	}
	return most
}

// lay draws lines from the top left, with one phrase of them lit.
func lay(img *image.RGBA, s set, x, y float64, ink, lit color.RGBA, phrase string) {
	from, to := litRange(strings.Join(s.lines, " "), phrase)
	at := 0
	for i, l := range s.lines {
		foot := y + float64(i)*s.step + s.step*0.78
		a, b := min(max(from-at, 0), len(l)), min(max(to-at, 0), len(l))
		x2 := write(img, s.face, ink, x, foot, l[:a])
		x2 = write(img, s.face, lit, x2, foot, l[a:b])
		write(img, s.face, ink, x2, foot, l[b:])
		at += len(l) + 1
	}
}

// litRange is where the phrase is in the text; nowhere when there is none.
func litRange(text, phrase string) (int, int) {
	if phrase == "" {
		return 0, 0
	}
	i := strings.Index(text, phrase)
	if i < 0 {
		return 0, 0
	}
	return i, i + len(phrase)
}
