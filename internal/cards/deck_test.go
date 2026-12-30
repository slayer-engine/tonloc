package cards

import (
	"bytes"
	"encoding/json"
	"github.com/slayer-engine/tonloc/pace"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"
	"testing/fstest"
)

// sample gives the portable rendering tests an in-memory face.
func sample(t *testing.T) *Deck {
	t.Helper()
	f, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	return &Deck{fonts: &Fonts{Said: f, Code: f, Label: f, faces: map[string]font.Face{}}, voices: map[string]color.RGBA{"a": Good}, style: Style{Host: "a", Accent: "a", Scale: 350}}
}

// TestRenderDeck
//
//	tests: Deck.Draw, Deck.head, Deck.note, Deck.said, Deck.code, Deck.list, Deck.tally, Deck.span, Deck.bars, Deck.field, Deck.stars, ruler, Deck.voice, line, box, ball, fill, Fonts.face, Fonts.fit, wrap, greedy, lay, litRange, wide, widest, write, set.tall
//	behaviour: the drawing vocabulary paints the authored marks inside the canvas
//	added: 2026-12-29
func TestRenderDeck(t *testing.T) {
	d := sample(t)
	if err := json.Unmarshal([]byte(`{"Thresholds":[{"Count":6,"Limit":0.1},{}],"Labels":["a","b"]}`), &d.style); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"said", "code", "list", "tally", "span", "bars", "field", "stars"} {
		c := Card{Kind: kind, Voice: "a", Who: "name, date", Note: "footer", Text: "one two", Lit: "two", Asked: "ask", Ruler: "bent", Rows: []Row{{Head: "one", Text: "1", Value: 2}, {Head: "two", Text: "2", Value: 4}}}
		img, err := d.Draw(c)
		if err != nil {
			t.Fatal(err)
		}
		marks := 0
		for y := 0; y < H; y += 4 {
			for x := 0; x < W; x += 4 {
				if img.RGBAAt(x, y) != Ground {
					marks++
				}
			}
		}
		if marks < 100 || img.Bounds() != image.Rect(0, 0, W, H) {
			t.Fatal(kind, marks)
		}
	}
	if a, b := litRange("one two", "two"); a != 4 || b != 7 {
		t.Fatal(a, b)
	}
	if Contrast(Ink, Ground) < 10 || Contrast(Ink, Ground) > 12.5 {
		t.Fatal("contrast")
	}
}

// TestPlate
//
//	tests: Deck.Frame, Deck.picture, Deck.smoke, Deck.title, Deck.times, Deck.plate, fullName, Contrast, luminance
//	behaviour: a tiny solid plate fills a frame and the title and timeline keep their picture
//	added: 2026-12-29
func TestPlate(t *testing.T) {
	d := sample(t)
	var buf bytes.Buffer
	p := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := range 2 {
		for j := range 2 {
			p.Set(i, j, Good)
		}
	}
	if err := png.Encode(&buf, p); err != nil {
		t.Fatal(err)
	}
	d.files = fstest.MapFS{"plates/01-term.png": {Data: buf.Bytes()}}
	full, err := d.Frame("01-term.png")
	if err != nil || full.RGBAAt(W-1, H-1) != Good {
		t.Fatal(err)
	}
	for _, kind := range []string{"title", "times"} {
		img, err := d.Draw(Card{Kind: kind, Text: "a", Plate: "01", Rows: []Row{{Head: "1", Text: "x"}}})
		if err != nil || img.RGBAAt(0, 0) != Good {
			t.Fatal(kind, err)
		}
	}
	if _, err = d.Frame("missing"); err == nil {
		t.Fatal("missing plate")
	}
	if fullName(d.fonts.Label) == "" || Contrast(Ink, Ink) != 1 {
		t.Fatal("face or contrast")
	}
}

// TestLoad
//
//	tests: Load, Deck.readCards, Deck.importCards, Deck.convert, Deck.check, Time, Timing.Sheet, Clock, Card.Reads
//	behaviour: both card formats feed one deck and cue sheet
//	added: 2026-12-29
func TestLoad(t *testing.T) {
	for _, raw := range []string{`[{"ID":"one","Kind":"said","Text":"hello"}]`, `{"version":1,"fps":30,"canvas":[1920,1080],"cards":[{"type":"quote","id":"one","text":"hello"}]}`} {
		d, err := Load(fstest.MapFS{"cards.json": {Data: []byte(raw)}}, nil, Style{})
		if err != nil || len(d.Cards) != 1 {
			t.Fatal(err)
		}
		tm, err := Time("## title\n\n[CARD one]\n\nHello.", pace.Pace{Letter: 1})
		if err != nil || !strings.Contains(tm.Sheet(d), "0:00  one, 5 s") {
			t.Fatal(tm, err)
		}
	}
}

// TestReject
//
//	tests: Load, Deck.readCards, Deck.check, Deck.Draw, member, members, Open, Fonts.find
//	behaviour: bad references and incomplete data fail before drawing
//	added: 2026-12-29
//	anti-test of: TestLoad
func TestReject(t *testing.T) {
	for _, raw := range []string{"[]", "{}", "[", `[{"ID":"../escape","Kind":"said"}]`, `[{"ID":"a","Kind":"span"}]`, `[{"ID":"a","Kind":"said","Lit":"missing"}]`, `[{"ID":"a","Kind":"said"},{"ID":"a","Kind":"said"}]`, `[{"ID":"a","Kind":"said"}]{}`} {
		if _, err := Load(fstest.MapFS{"cards.json": {Data: []byte(raw)}}, nil, Style{}); err == nil {
			t.Fatal(raw)
		}
	}
	if _, err := (&Deck{}).Draw(Card{Kind: "unknown"}); err == nil {
		t.Fatal("unknown kind")
	}
	if _, err := members(strings.NewReader("not a collection")); err == nil {
		t.Fatal("collection")
	}
	if _, err := member(strings.NewReader(""), 0); err == nil {
		t.Fatal("member")
	}
	if _, err := Open(""); err == nil {
		t.Fatal("missing code font")
	}
}

// TestTimeHoldsACardUntilTheNextPicture
//
//	tests: Time
//	behaviour: time holds acard until the next picture
//	added: 2026-12-29
func TestTimeHoldsACardUntilTheNextPicture(t *testing.T) {
	script := "not read\n\n## 1. One\n\n[CARD a]\n\nabcd.\n\n[SHOW: x]\n\nabcd.\n\n[CARD b]\n\nabcd."
	got, err := Time(script, pace.Pace{Letter: 1})
	if err != nil {
		t.Fatal(err)
	}
	const line = 4 + breath
	if len(got.Cues) != 2 || got.Cues[0].Holds != line || got.Cues[1].At != 2*line {
		t.Errorf("cues are %+v", got.Cues)
	}
	if math.Abs(got.Total-3*line) > 1e-9 {
		t.Errorf("the script takes %v, and should take %v", got.Total, 3*line)
	}
}

// TestTimeCountsAHeldSilence
//
//	tests: Time
//	behaviour: time counts aheld silence
//	added: 2026-12-29
func TestTimeCountsAHeldSilence(t *testing.T) {
	got, err := Time("## 1. One\n\n[CARD a]\n\n[HOLD 5: quiet.]\n\n[SHOW: x]", pace.Pace{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 5 || got.Cues[0].Holds != 5 || got.Cues[0].Quiet != 5 {
		t.Errorf("five seconds of quiet came to %+v", got)
	}
}

// TestTimeRefusesAHoldWithNoSeconds
//
//	tests: Time
//	behaviour: time refuses ahold with no seconds
//	added: 2026-12-29
func TestTimeRefusesAHoldWithNoSeconds(t *testing.T) {
	if _, err := Time("## 1. One\n\n[HOLD: quiet.]", pace.Pace{}); err == nil {
		t.Error("a hold that does not say how long was accepted")
	}
}

// TestTimeRefusesACueItCannotRead
//
//	tests: Time
//	behaviour: time refuses acue it cannot read
//	added: 2026-12-29
func TestTimeRefusesACueItCannotRead(t *testing.T) {
	if _, err := Time("## 1. One\n\n[CARD Two Words]", pace.Pace{}); err == nil {
		t.Error("a cue with no card's name in it was accepted")
	}
}

// TestSources
//
//	tests: Deck.Sources, plain, Deck.Gallery
//	behaviour: quoted wording can span a layout break but cannot be invented
//	added: 2026-12-29
func TestSources(t *testing.T) {
	d := &Deck{Cards: []Card{{ID: "a", Kind: "said", Text: "the [g]reat escape"}}, style: Style{Sources: "*.txt"}, files: fstest.MapFS{"note.txt": {Data: []byte("The reat\nescape")}}}
	if err := d.Sources(); err != nil {
		t.Fatal(err)
	}
	if err := d.Gallery(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	d.Cards[0].Text = "absent"
	if err := d.Sources(); err == nil {
		t.Fatal("invented quote")
	}
}

// TestTimeZeroDurationAndUnderscore
//
//	tests: Script
//	behaviour: a cue closed immediately by another picture stays at zero duration and accepts underscores
//	added: 2026-12-29
func TestTimeZeroDurationAndUnderscore(t *testing.T) {
	script := "## 1. One\n\n[CARD card_one]\n\n[SHOW: x]\n\nabcd.\n\n[HOLD 4: quiet.]\n\n[CARD card_two]\n\nabcd."
	blocks, got, err := Script(script, pace.Pace{Letter: 1})
	if err != nil {
		t.Fatal(err)
	}
	const line = 4 + breath
	if len(blocks) != 7 || blocks[0].Kind != "part" || blocks[1].Card != "card_one" || blocks[2].Kind != "show" || blocks[4].Kind != "hold" || blocks[4].Duration != 4 {
		t.Fatalf("unexpected blocks: %+v", blocks)
	}
	if len(got.Cues) != 2 {
		t.Fatalf("got %d cues, want 2: %+v", len(got.Cues), got.Cues)
	}
	if got.Cues[0].Card != "card_one" || got.Cues[0].Holds != 0 || got.Cues[0].Quiet != 0 {
		t.Fatalf("closed zero-duration cue was extended: %+v", got.Cues[0])
	}
	if got.Cues[1].Card != "card_two" || math.Abs(got.Cues[1].At-(line+4)) > 1e-9 || math.Abs(got.Cues[1].Holds-line) > 1e-9 {
		t.Fatalf("second cue wrong: %+v", got.Cues[1])
	}
}

// TestOverflowAndCollisions
//
//	tests: Fonts.fit, Deck.Draw, Deck.said, Deck.code, Deck.head, Deck.note, Deck.title, Deck.times, Deck.tally, Deck.field, Deck.stars, Deck.span, Deck.bars, Deck.list, Deck.check
//	behaviour: overflowing text, code, headings, notes, charts and collisions fail cleanly
//	anti-test of: TestRenderDeck
//	added: 2026-12-29
func TestOverflowAndCollisions(t *testing.T) {
	d := sample(t)
	var buf bytes.Buffer
	p := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if err := png.Encode(&buf, p); err != nil {
		t.Fatal(err)
	}
	d.files = fstest.MapFS{"plates/01-term.png": {Data: buf.Bytes()}}
	longWords := strings.Repeat("word ", 600)
	longLine := strings.Repeat("x", 200)
	manyLines := strings.Repeat("line\n", 40)
	cases := []Card{
		{ID: "over_said", Kind: "said", Text: longWords},
		{ID: "over_code_line", Kind: "code", Text: longLine},
		{ID: "over_code_tall", Kind: "code", Text: manyLines},
		{ID: "over_head", Kind: "said", Who: longLine, Text: "ok"},
		{ID: "over_note", Kind: "said", Text: "ok", Note: longWords},
		{ID: "over_title", Kind: "title", Plate: "01", Text: longLine},
		{ID: "over_title_collide", Kind: "title", Plate: "01", Text: "MMMMMM", Note: strings.Repeat("N", 35)},
		{ID: "over_times", Kind: "times", Plate: "01", Rows: []Row{{Head: "1", Text: longWords}}},
		{ID: "over_times_head", Kind: "times", Plate: "01", Rows: []Row{{Head: "12345678901234567", Text: "ok"}, {Head: "2", Text: "ok"}}},
		{ID: "over_tally_tall", Kind: "tally", Rows: []Row{{Head: "d1", Text: "1", Value: 1000}, {Head: "d2", Text: "1", Value: 1000}}},
		{ID: "over_tally_label", Kind: "tally", Rows: []Row{{Head: longLine, Text: "1", Value: 10}}},
		{ID: "over_field", Kind: "field", Rows: []Row{{Head: longLine, Text: "a"}, {Head: "b", Text: "c"}}},
		{ID: "over_span", Kind: "span", Rows: []Row{{Text: longLine, Value: 10}, {Value: 200}}},
		{ID: "over_bars", Kind: "bars", Rows: []Row{{Head: "1", Text: longLine, Value: 10}}},
		{ID: "over_list", Kind: "list", Rows: []Row{{Head: "1", Text: longWords}}},
	}
	for _, c := range cases {
		_, err := d.Draw(c)
		if err == nil {
			t.Fatalf("card %s overflowed without error", c.ID)
		}
		if !strings.Contains(err.Error(), c.ID) {
			t.Fatalf("error %q does not identify card %s", err, c.ID)
		}
	}
	d.style.Thresholds = []struct {
		Count int
		Limit float64
	}{{Count: 6, Limit: 0.1}, {}}
	d.style.Labels = []string{longLine, "ok"}
	if _, err := d.Draw(Card{ID: "over_stars", Kind: "stars"}); err == nil || !strings.Contains(err.Error(), "over_stars") {
		t.Fatalf("stars overflow error=%v", err)
	}
	if _, err := Load(fstest.MapFS{"cards.json": {Data: []byte(`[{"ID":"c1","Kind":"said","Text":"a"},{"ID":"c1-000","Kind":"said","Text":"b"}]`)}}, nil, Style{Reveals: map[string][]string{"c1": {"a", "b"}}}); err == nil {
		t.Fatal("accepted reveal stage artifact collision")
	}
	if _, err := Load(fstest.MapFS{"cards.json": {Data: []byte(`[{"ID":"c1","Kind":"said","Text":"a"}]`)}}, nil, Style{Reveals: map[string][]string{"missing": {"a"}}}); err == nil {
		t.Fatal("accepted orphan reveal id")
	}
	if _, err := Load(fstest.MapFS{"cards.json": {Data: []byte(`[{"ID":"c1","Kind":"said","Text":"a"}]`)}}, nil, Style{Scripts: []string{"a/script.md", "b/script.md"}}); err == nil {
		t.Fatal("accepted colliding script timing prefixes")
	}
}

// TestPalette
//
//	tests: Deck.palette, Deck.check
//	behaviour: ordered colours bind once per speaker and reject missing entries
//	added: 2026-12-29
func TestPalette(t *testing.T) {
	d := sample(t)
	d.Cards = []Card{{ID: "one", Kind: "said", Voice: "x"}, {ID: "two", Kind: "said", Voice: "x"}, {ID: "three", Kind: "said", Voice: "y"}}
	d.style = Style{Palette: []string{"010203", "040506"}, HostIndex: 2, AccentIndex: 1}
	if err := d.check(); err != nil || d.style.Host != "y" || d.voices["x"].B != 3 {
		t.Fatal(err)
	}
	d.style = Style{Palette: []string{"010203"}, HostIndex: 1, AccentIndex: 1}
	if d.check() == nil {
		t.Fatal("missing colour")
	}
}
