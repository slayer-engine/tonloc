package cards

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
)

// Where things stand on a card. Everything lines up on the left margin,
// and a picture beside words always takes the same share of the frame.
const (
	headY    = 176.0 // the foot of the line that says who
	bodyTop  = 250.0
	bodyFoot = 930.0
	beside   = 1190 // where a picture beside words begins
	label    = 44.0 // the size of a label
)

// head says who is talking, and when: the name in the voice's colour.
func (d *Deck) head(img *image.RGBA, c Card, room float64) error {
	face := d.fonts.face(d.fonts.Label, label)
	name, rest, _ := strings.Cut(c.Who, ",")
	w := wide(face, name)
	if rest != "" {
		w += wide(face, ","+rest)
	}
	if w > room {
		return fmt.Errorf("heading overflows card")
	}
	x := write(img, face, d.voice(c), Margin, headY, name)
	if rest != "" {
		write(img, face, Ink, x, headY, ","+rest)
	}
	return nil
}

// note is the line under the words.
func (d *Deck) note(img *image.RGBA, c Card, room float64) error {
	if c.Note == "" {
		return nil
	}
	s, err := d.fonts.fit(d.fonts.Label, c.Note, room, 120, 42)
	if err != nil {
		return fmt.Errorf("note: %w", err)
	}
	lay(img, s, Margin, H-84-s.tall(), Ink, Ink, "")
	return nil
}

// said is somebody's words, as large as they will go, with one of the artist's
// pictures beside them when the card has one.
func (d *Deck) said(img *image.RGBA, c Card) error {
	room := float64(W - 2*Margin)
	if c.Plate != "" {
		pic, err := d.smoke(c.Plate)
		if err != nil {
			return err
		}
		d.plate(img, pic, image.Rect(beside, 0, W, H), c.At, 0.5)
		room = beside - Margin - 80
	}
	if c.Asked == "" {
		if err := d.head(img, c, room); err != nil {
			return err
		}
	}
	foot := bodyFoot
	if c.Note != "" {
		foot -= 70
	}
	if c.Ruler != "" {
		foot -= 130
		ruler(img, d.voice(c), c.Ruler == "bent")
	}
	top := bodyTop
	if c.Asked != "" {
		face := d.fonts.face(d.fonts.Label, label)
		if c.Speaker == "" {
			c.Speaker = d.style.Host
		}
		if wide(face, c.Speaker) > room {
			return fmt.Errorf("speaker heading overflows card")
		}
		write(img, face, d.voices[d.style.Host], Margin, 130, c.Speaker)
		q, err := d.fonts.fit(d.fonts.Said, c.Asked, room, 210, 64)
		if err != nil {
			return fmt.Errorf("prompt: %w", err)
		}
		lay(img, q, Margin, 150, d.voices[d.style.Host], Ink, "")
		top = 150 + q.tall() + 90
		name, rest, _ := strings.Cut(c.Who, ",")
		w := wide(face, name)
		if rest != "" {
			w += wide(face, ","+rest)
		}
		if w > room {
			return fmt.Errorf("heading overflows card")
		}
		x := write(img, face, d.voice(c), Margin, top, name)
		if rest != "" {
			write(img, face, Ink, x, top, ","+rest)
		}
		top += 30
	}
	s, err := d.fonts.fit(d.fonts.Said, c.Text, room, foot-top, 150)
	if err != nil {
		return err
	}
	lay(img, s, Margin, top+(foot-top-s.tall())*0.4, Ink, d.voice(c), c.Lit)
	return d.note(img, c, room)
}

// ruler is a ruler along the foot of a card. A bent one sags in the middle,
// and its marks still look right wherever you stand on it.
func ruler(img *image.RGBA, c color.RGBA, bent bool) {
	const top, deep, n = 900.0, 400.0, 96
	at := func(i float64) (point, point) {
		x := W * i / n
		if !bent {
			return point{x, top}, point{0, 1}
		}
		u := 2*i/n - 1
		slope := -2 * u * 200 / (W / 2)
		l := math.Hypot(1, slope)
		return point{x, top - 60 + 200*(1-u*u)*0.85}, point{-slope / l, 1 / l}
	}
	var edge []point
	for i := range n + 1 {
		p, _ := at(float64(i))
		edge = append(edge, p)
	}
	body := append(append([]point{}, edge...), point{W, top + deep}, point{0, top + deep})
	fill(img, Panel, body...)
	line(img, c, 6, edge...)
	for i := range n + 1 {
		p, down := at(float64(i))
		long := 30.0
		if i%8 == 0 {
			long = 74
		} else if i%4 == 0 {
			long = 50
		}
		line(img, c, 4, p, point{p.x + down.x*long, p.y + down.y*long})
	}
}

// code is source, in its own face, with the lines that matter lit. Lit
// lines are the ones that begin with ">" in the text.
func (d *Deck) code(img *image.RGBA, c Card) error {
	if err := d.head(img, c, W-2*Margin); err != nil {
		return err
	}
	lines := strings.Split(c.Text, "\n")
	size := 76.0
	fit := false
	for ; size >= 24; size-- {
		most := 0.0
		for _, l := range lines {
			text := strings.ReplaceAll(strings.TrimPrefix(l, ">"), "\t", "    ")
			most = max(most, wide(d.fonts.face(d.fonts.Code, size), text))
		}
		if most <= W-2*Margin-100 && float64(len(lines))*size*1.45 <= 500 {
			fit = true
			break
		}
	}
	if !fit {
		return fmt.Errorf("code overflows card at minimum size 24")
	}
	face, step := d.fonts.face(d.fonts.Code, size), size*1.45
	tall := float64(len(lines))*step + 90
	top := bodyTop + max(0, (bodyFoot-70-bodyTop-tall)*0.35)
	box(img, Panel, Margin, top, W-2*Margin, tall)
	for i, l := range lines {
		foot := top + 45 + float64(i)*step + step*0.72
		text, lit := strings.CutPrefix(l, ">")
		ink := Ink
		if lit {
			box(img, d.voice(c), Margin, top+45+float64(i)*step+step*0.08, 10, step*0.84)
			ink = d.voice(c)
		}
		write(img, face, ink, Margin+50, foot, strings.ReplaceAll(text, "\t", "    "))
	}
	return d.note(img, c, W-2*Margin)
}

// title is the episode's name over one of its pictures.
func (d *Deck) title(img *image.RGBA, c Card) error {
	pic, err := d.smoke(c.Plate)
	if err != nil {
		return err
	}
	d.plate(img, pic, image.Rect(0, 0, W, 760), c.At, 0.5)
	titleFace := d.fonts.face(d.fonts.Said, 250)
	face := d.fonts.face(d.fonts.Label, label)
	metaW := max(wide(face, c.Note), wide(face, c.Who))
	x := W - Margin - metaW
	titleEnd := Margin - 14 + wide(titleFace, c.Text)
	if x < Margin || titleEnd > W-Margin || (metaW > 0 && titleEnd > x-24) {
		return fmt.Errorf("title overflows card")
	}
	write(img, titleFace, Ink, Margin-14, 985, c.Text)
	write(img, face, d.voices[d.style.Host], x, 925, c.Who)
	write(img, face, Ink, x, 985, c.Note)
	return nil
}

// times is a few moments, minutes apart, under the picture they are about.
func (d *Deck) times(img *image.RGBA, c Card) error {
	pic, err := d.smoke(c.Plate)
	if err != nil {
		return err
	}
	const under = 610
	d.plate(img, pic, image.Rect(0, 0, W, under), c.At, 0)
	line(img, Rule, 6, point{Margin, under + 90}, point{W - Margin, under + 90})
	col := float64(W-2*Margin) / float64(len(c.Rows))
	headFace := d.fonts.face(d.fonts.Label, 96)
	for i, r := range c.Rows {
		x := Margin + col*float64(i)
		ink := d.voice(c)
		if r.Bad {
			ink = Bad
		}
		if wide(headFace, r.Head) > col-20 {
			return fmt.Errorf("row %d: heading overflows column", i)
		}
		ball(img, ink, x+14, under+90, 18)
		write(img, headFace, ink, x, under+230, r.Head)
		s, err := d.fonts.fit(d.fonts.Said, r.Text, col-60, 200, 56)
		if err != nil {
			return fmt.Errorf("row %d: %w", i, err)
		}
		lay(img, s, x, under+265, Ink, Ink, "")
	}
	return nil
}

// tally is one mark for every commit, a row of blocks for each day, with
// one agent's marks lit.
func (d *Deck) tally(img *image.RGBA, c Card) error {
	if err := d.head(img, c, W-2*Margin); err != nil {
		return err
	}
	const cell, gap, wrapAt = 22.0, 9.0, 45
	small := d.fonts.face(d.fonts.Label, 40)
	foot := float64(H - 84)
	if c.Note != "" {
		foot = float64(H - 180)
	}
	lits := make([]int, len(c.Rows))
	y := bodyTop + 10
	for i, r := range c.Rows {
		lit, err := strconv.Atoi(r.Text)
		if err != nil {
			return err
		}
		lits[i] = lit
		if wide(small, r.Head) > 250 {
			return fmt.Errorf("row %d: label overflows column", i)
		}
		n := int(r.Value)
		rows := float64((n + wrapAt - 1) / wrapAt)
		if y+rows*(cell+gap)-gap > foot {
			return fmt.Errorf("row %d: tally overflows card", i)
		}
		y += rows*(cell+gap) + 48
	}
	y = bodyTop + 10
	for idx, r := range c.Rows {
		lit := lits[idx]
		n := int(r.Value)
		write(img, small, Ink, Margin, y+cell+6, r.Head)
		for i := range n {
			ink := Rule
			if i < lit {
				ink = d.voice(c)
			}
			box(img, ink, Margin+260+float64(i%wrapAt)*(cell+gap),
				y+float64(i/wrapAt)*(cell+gap), cell, cell)
		}
		rows := float64((n + wrapAt - 1) / wrapAt)
		y += rows*(cell+gap) + 48
	}
	return d.note(img, c, W-2*Margin)
}

// field is the streaks an artist painted, beside the loops a real magnet makes:
// r is L times the square of the cosine of the latitude.
func (d *Deck) field(img *image.RGBA, c Card) error {
	const y, r = 470.0, 92.0
	left, right := float64(W)*0.27, float64(W)*0.73
	for i := range 64 {
		s, k := math.Sincos(2 * math.Pi * float64(i) / 64)
		out := r + 90 + 150*math.Abs(math.Sin(float64(i)*2.4))
		line(img, Bad, 5, point{left + k*(r+18), y + s*(r+18)},
			point{left + k*out, y + s*out})
	}
	for _, reach := range []float64{1.7, 2.3, 3.1, 4.2} {
		edge := math.Acos(math.Sqrt(1.08 / reach))
		for _, side := range []float64{-1, 1} {
			var arc []point
			for i := range 81 {
				lat := edge * (float64(i)/40 - 1)
				far := r * reach * math.Cos(lat) * math.Cos(lat)
				arc = append(arc, point{right + side*far*math.Cos(lat), y - far*math.Sin(lat)})
			}
			line(img, Good, 5, arc...)
		}
	}
	for _, x := range []float64{left, right} {
		ball(img, Rule, x, y, r)
	}
	for i, x := range []float64{left, right} {
		ink := []color.RGBA{Bad, Good}[i]
		face := d.fonts.face(d.fonts.Label, 56)
		said := d.fonts.face(d.fonts.Said, 48)
		if wide(face, c.Rows[i].Head) > float64(W)*0.44 || wide(said, c.Rows[i].Text) > float64(W)*0.44 {
			return fmt.Errorf("row %d: label overflows column", i)
		}
		write(img, face, ink, x-wide(face, c.Rows[i].Head)/2, 890, c.Rows[i].Head)
		write(img, said, Ink, x-wide(said, c.Rows[i].Text)/2, 960, c.Rows[i].Text)
	}
	return nil
}

// stars is a threshold comparison: how many rows of sky it reads, and how
// bright a pixel has to be to count, before and after the test changed.
func (d *Deck) stars(img *image.RGBA, c Card) error {
	if err := d.head(img, c, W-2*Margin); err != nil {
		return err
	}
	face, big := d.fonts.face(d.fonts.Label, label), d.fonts.face(d.fonts.Label, 84)
	if wide(face, d.style.Labels[0]) > 720 || wide(face, d.style.Labels[1]) > 920 {
		return fmt.Errorf("label overflows column")
	}
	measure := d.style.Thresholds[0]
	if c.Early {
		measure = d.style.Thresholds[1]
	}
	rows, bound := measure.Count, measure.Limit
	write(img, face, Ink, Margin, 300, d.style.Labels[0])
	for i := range 12 {
		ink := Panel
		if i < rows {
			ink = d.voice(c)
		}
		box(img, ink, Margin, 330+float64(i)*33, 620, 26)
	}
	write(img, big, d.voice(c), Margin, 820, strconv.Itoa(rows)+" rows")
	const x, w = 880.0, 920.0
	at := func(v float64) float64 { return x + w*v/0.3 }
	write(img, face, Ink, x, 300, d.style.Labels[1])
	box(img, Panel, x, 420, w, 150)
	box(img, d.voice(c), at(bound), 420, x+w-at(bound), 150)
	for i := range 7 {
		v := float64(i) * 0.05
		line(img, Rule, 4, point{at(v), 590}, point{at(v), 620})
		if i%2 == 0 {
			t := strconv.FormatFloat(v, 'f', 1, 64)
			small := d.fonts.face(d.fonts.Label, 38)
			write(img, small, Ink, at(v)-wide(small, t)/2, 670, t)
		}
	}
	write(img, big, d.voice(c), x, 820, "over "+strconv.FormatFloat(bound, 'f', -1, 64))
	return d.note(img, c, W-2*Margin)
}

// span is a ruler with the part of it a test allows, and where the right
// answer falls. The first row is where the allowed part starts, the second
// where it ends, and the rest are marks on the ruler.
func (d *Deck) span(img *image.RGBA, c Card) error {
	if err := d.head(img, c, W-2*Margin); err != nil {
		return err
	}
	end := d.style.Scale
	x := func(v float64) float64 { return Margin + (W-2*Margin)*v/end }
	const top, tall = 480.0, 190.0
	box(img, Panel, Margin, top, W-2*Margin, tall)
	box(img, d.voices[d.style.Accent], x(c.Rows[0].Value), top, x(c.Rows[1].Value)-x(c.Rows[0].Value), tall)
	face := d.fonts.face(d.fonts.Label, label)
	if x(c.Rows[0].Value)+30+wide(face, c.Rows[0].Text) > W-Margin {
		return fmt.Errorf("range label overflows card")
	}
	write(img, face, Ground, x(c.Rows[0].Value)+30, top+tall/2+16, c.Rows[0].Text)
	for tick := 0; tick <= 35; tick++ {
		v := float64(tick) * end / 35
		long := 22.0
		if math.Mod(v, 50) == 0 {
			long = 44
			t := strconv.Itoa(int(v))
			write(img, face, Ink, min(x(v)-wide(face, t)/2, W-Margin-wide(face, t)), top+tall+100, t)
		}
		line(img, Rule, 4, point{x(v), top + tall}, point{x(v), top + tall + long})
	}
	big := d.fonts.face(d.fonts.Label, 84)
	for _, m := range c.Rows[2:] {
		if x(m.Value)+wide(big, m.Head)+10+wide(face, m.Text) > W-Margin {
			return fmt.Errorf("mark label overflows card")
		}
		line(img, Bad, 10, point{x(m.Value), top - 70}, point{x(m.Value), top + tall})
		write(img, big, Bad, x(m.Value)-20, top-100, m.Head)
		write(img, face, Ink, x(m.Value)+wide(big, m.Head)+10, top-100, m.Text)
	}
	return d.note(img, c, W-2*Margin)
}

// bars is two or three numbers against each other, each bar as long as its
// number.
func (d *Deck) bars(img *image.RGBA, c Card) error {
	if err := d.head(img, c, W-2*Margin); err != nil {
		return err
	}
	most := 0.0
	for _, r := range c.Rows {
		most = max(most, r.Value)
	}
	face, big := d.fonts.face(d.fonts.Label, label), d.fonts.face(d.fonts.Label, 92)
	step := (bodyFoot - 60 - bodyTop) / float64(len(c.Rows))
	if step < 172 {
		return fmt.Errorf("bars overflow card vertically")
	}
	for i, r := range c.Rows {
		if wide(face, r.Text) > W-2*Margin {
			return fmt.Errorf("row %d: label overflows card", i)
		}
		long := max(6, (W-2*Margin-330)*r.Value/most)
		if Margin+long+32+wide(big, r.Head) > W-Margin {
			return fmt.Errorf("row %d: value label overflows card", i)
		}
		y := bodyTop + step*float64(i) + 40
		ink := d.voice(c)
		if r.Bad {
			ink = Bad
		}
		write(img, face, Ink, Margin, y+20, r.Text)
		box(img, ink, Margin, y+52, long, 120)
		write(img, big, ink, Margin+long+32, y+144, r.Head)
	}
	return d.note(img, c, W-2*Margin)
}

// list is a few lines, each with something large in front of it.
func (d *Deck) list(img *image.RGBA, c Card) error {
	if err := d.head(img, c, W-2*Margin); err != nil {
		return err
	}
	big := d.fonts.face(d.fonts.Label, 120)
	in := 0.0
	for _, r := range c.Rows {
		in = max(in, wide(big, r.Head))
	}
	if in > 0 {
		in += 50
	}
	step := (bodyFoot - bodyTop) / float64(len(c.Rows))
	for i, r := range c.Rows {
		y := bodyTop + step*float64(i)
		write(img, big, d.voice(c), Margin, y+step/2+42, r.Head)
		s, err := d.fonts.fit(d.fonts.Said, r.Text, W-2*Margin-in, step-20, 78)
		if err != nil {
			return fmt.Errorf("row %d: %w", i, err)
		}
		lay(img, s, Margin+in, y+(step-s.tall())/2, Ink, d.voice(c), c.Lit)
	}
	return d.note(img, c, W-2*Margin)
}
