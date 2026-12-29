// Package cards draws the cards an episode cuts to: what was said, who said
// it, and what a number did, at the size of a film frame.
package cards

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/vector"
)

// W and H are a frame, and Margin is what stays clear at its edges, where
// a player draws its own controls.
const (
	W, H   = 1920, 1080
	Margin = 120
)

// Ground is what the cards stand on: the black of the artist's own space, a
// little warm. Panel is one step up from it, for code and gauges.
var (
	Ground = color.RGBA{0x12, 0x11, 0x10, 0xff}
	Panel  = color.RGBA{0x24, 0x22, 0x20, 0xff}
	Rule   = color.RGBA{0x5a, 0x55, 0x4e, 0xff}
)

// Ink is what is read, and Voices are the people, a colour each. They all
// sit between 10 and 12.5 to 1 against Ground, so none of them glares and
// none is dim: who is talking is said by hue, and what matters by size.
var (
	Ink = color.RGBA{0xcb, 0xc6, 0xba, 0xff}

	Good = color.RGBA{0x9c, 0xd2, 0x8a, 0xff}
	Bad  = color.RGBA{0xff, 0xb0, 0xa4, 0xff}
)

// luminance is how bright a colour is, as wcag counts it.
func luminance(c color.RGBA) float64 {
	part := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*part(c.R) + 0.7152*part(c.G) + 0.0722*part(c.B)
}

// Contrast is the ratio between two colours, from 1 to 21.
func Contrast(a, b color.RGBA) float64 {
	x, y := luminance(a), luminance(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

// point is a place on the frame.
type point struct{ x, y float64 }

// fill paints the shape inside a closed run of points.
func fill(img *image.RGBA, c color.RGBA, pts ...point) {
	lo, hi := pts[0], pts[0]
	for _, p := range pts {
		lo = point{math.Min(lo.x, p.x), math.Min(lo.y, p.y)}
		hi = point{math.Max(hi.x, p.x), math.Max(hi.y, p.y)}
	}
	x, y := math.Floor(max(lo.x, 0)), math.Floor(max(lo.y, 0))
	wide := int(math.Ceil(min(hi.x, W) - x))
	tall := int(math.Ceil(min(hi.y, H) - y))
	if wide <= 0 || tall <= 0 {
		return // all of it is off the frame
	}
	z := vector.NewRasterizer(wide, tall)
	for i, p := range pts {
		if i == 0 {
			z.MoveTo(float32(p.x-x), float32(p.y-y))
			continue
		}
		z.LineTo(float32(p.x-x), float32(p.y-y))
	}
	z.ClosePath()
	z.Draw(img, image.Rect(int(x), int(y), int(x)+wide, int(y)+tall),
		image.NewUniform(c), image.Point{})
}

// box paints a rectangle.
func box(img *image.RGBA, c color.RGBA, x, y, w, h float64) {
	fill(img, c, point{x, y}, point{x + w, y}, point{x + w, y + h}, point{x, y + h})
}

// ball paints a disc.
func ball(img *image.RGBA, c color.RGBA, x, y, r float64) {
	const n = 96
	pts := make([]point, n)
	for i := range pts {
		s, k := math.Sincos(2 * math.Pi * float64(i) / n)
		pts[i] = point{x + r*k, y + r*s}
	}
	fill(img, c, pts...)
}

// line strokes a run of points, thick wide. Every joint is a disc, so a
// curve made of short lines has no notches in it.
func line(img *image.RGBA, c color.RGBA, thick float64, pts ...point) {
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		dx, dy := b.x-a.x, b.y-a.y
		l := math.Hypot(dx, dy)
		if l == 0 {
			continue
		}
		nx, ny := -dy/l*thick/2, dx/l*thick/2
		fill(img, c, point{a.x + nx, a.y + ny}, point{b.x + nx, b.y + ny},
			point{b.x - nx, b.y - ny}, point{a.x - nx, a.y - ny})
		if i > 1 {
			ball(img, c, a.x, a.y, thick/2)
		}
	}
}

// plate paints a picture into a rectangle, filling it and keeping the
// picture's shape. at and down say which part is kept, from 0 at the left
// or the top to 1 at the right or the foot.
//
// Terminal cells can be rectangular. The default is a square pixel.
func (d *Deck) plate(img *image.RGBA, pic image.Image, r image.Rectangle, at, down float64) {
	px, py := 1.0, 1.0
	if len(d.style.Cell) == 2 {
		px, py = d.style.Cell[0], d.style.Cell[1]
	}
	b := pic.Bounds()
	pw, ph := float64(b.Dx())*px, float64(b.Dy())*py
	scale := math.Max(float64(r.Dx())/pw, float64(r.Dy())/ph)
	left := (pw*scale - float64(r.Dx())) * at
	top := (ph*scale - float64(r.Dy())) * down
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			sx := b.Min.X + int((float64(x-r.Min.X)+left)/(px*scale))
			sy := b.Min.Y + int((float64(y-r.Min.Y)+top)/(py*scale))
			cr, cg, cb, _ := pic.At(min(sx, b.Max.X-1), min(sy, b.Max.Y-1)).RGBA()
			img.SetRGBA(x, y, color.RGBA{uint8(cr >> 8), uint8(cg >> 8),
				uint8(cb >> 8), 0xff})
		}
	}
}
