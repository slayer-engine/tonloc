package cards

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"path"
	"strings"
)

// Card is one card: what kind it is, and what is on it.
type Card struct {
	Speaker string
	Seconds float64
	ID      string
	Kind    string  // said, code, title, times, tally, field, stars, span, bars, list
	Voice   string  // who is talking
	Who     string  // the line above it: who, to whom, when
	Asked   string  // what the host had just said, above the answer to it
	Text    string  // the words, exactly as they were typed
	Lit     string  // the part of them in the voice's colour
	Note    string  // a line under it
	Plate   string  // the smoke behind or beside it, by number
	At      float64 // which part of the picture is kept, 0 left to 1 right
	Rows    []Row   // the parts of a times, bars or list card
	Early   bool    // stars: before the test changed, and not after
	Ruler   string  // a ruler along the foot: straight, or bent
}

// Row is one line of a card that has several.
type Row struct {
	Head, Text string
	Value      float64
	Bad        bool
}

// Deck is every card of an episode, and the fonts and pictures to draw it.
type Deck struct {
	Cards  []Card
	style  Style
	voices map[string]color.RGBA
	fonts  *Fonts
	files  fs.FS
}

// Load reads an episode's cards.json from its folder.
func Load(files fs.FS, fonts *Fonts, style Style) (*Deck, error) {
	raw, err := fs.ReadFile(files, "cards.json")
	if err != nil {
		return nil, err
	}
	d := &Deck{fonts: fonts, files: files, style: style, voices: map[string]color.RGBA{}}
	if err := d.readCards(raw); err != nil {
		return nil, err
	}
	return d, d.check()
}

// readCards accepts either a bare deck or an editorial manifest.
func (d *Deck) readCards(raw []byte) error {
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		return d.importCards(raw)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d.Cards); err != nil {
		return fmt.Errorf("cards.json: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("trailing deck data")
	}
	return nil
}

// kinds is how each kind of card is drawn.
var kinds = map[string]func(*Deck, *image.RGBA, Card) error{
	"said": (*Deck).said, "code": (*Deck).code, "title": (*Deck).title,
	"times": (*Deck).times, "tally": (*Deck).tally, "field": (*Deck).field,
	"stars": (*Deck).stars, "span": (*Deck).span, "bars": (*Deck).bars,
	"list": (*Deck).list,
}

// Draw makes one card.
func (d *Deck) Draw(c Card) (*image.RGBA, error) {
	how, ok := kinds[c.Kind]
	if !ok {
		return nil, fmt.Errorf("card %s: no kind of card called %q", c.ID, c.Kind)
	}
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	draw.Draw(img, img.Bounds(), image.NewUniform(Ground), image.Point{}, draw.Src)
	if err := how(d, img, c); err != nil {
		return nil, fmt.Errorf("card %s: %w", c.ID, err)
	}
	return img, nil
}

// Frame is one of the artist's pictures by its file's name, filling a frame of its
// own with nothing written on it.
func (d *Deck) Frame(name string) (*image.RGBA, error) {
	pic, err := d.picture(name)
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	d.plate(img, pic, img.Bounds(), 0.5, 0.5)
	return img, nil
}

// smoke is one of the artist's pictures as its terminal shows it, by its number.
func (d *Deck) smoke(n string) (image.Image, error) {
	return d.picture(n + "-term.png")
}

// picture opens a file in plates.
func (d *Deck) picture(name string) (image.Image, error) {
	f, err := d.files.Open(path.Join("plates", name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// voice is the colour of whoever is talking.
func (d *Deck) voice(c Card) color.RGBA {
	if v, ok := d.voices[c.Voice]; ok {
		return v
	}
	return Ink
}
