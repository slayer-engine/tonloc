package tonloc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// sourceSpan records one contiguous source interval for a caption that crosses a cut.
type sourceSpan struct {
	In  float64 `json:"in"`
	Out float64 `json:"out"`
}

// caption retains original seconds alongside edited playback times.
// Captions crossing noncontiguous source cuts carry source_spans instead of a single source_in..source_out.
type caption struct {
	Start       float64      `json:"start"`
	End         float64      `json:"end"`
	SourceIn    *float64     `json:"source_in,omitempty"`
	SourceOut   *float64     `json:"source_out,omitempty"`
	SourceSpans []sourceSpan `json:"source_spans,omitempty"`
	Text        string       `json:"text"`
	Edited      bool         `json:"edited,omitempty"`
}

// editSheet is a versioned, reproducible list of human caption corrections.
type editSheet struct {
	Version  int           `json:"version"`
	Timeline string        `json:"timeline,omitempty"`
	Baseline string        `json:"baseline,omitempty"`
	Edits    []captionEdit `json:"edits"`
}

// captionEdit records one deterministic correction against a baseline cue.
type captionEdit struct {
	Cue        int      `json:"cue"`
	Action     string   `json:"action"`
	ExpectText string   `json:"expect_text,omitempty"`
	Text       string   `json:"text,omitempty"`
	Start      *float64 `json:"start,omitempty"`
	End        *float64 `json:"end,omitempty"`
	At         *float64 `json:"at,omitempty"`
	RightText  string   `json:"right_text,omitempty"`
}

// stamp rounds before splitting to carry over at minute boundaries.
func stamp(seconds float64) string {
	n := int64(math.Round(seconds * 1000))
	return fmt.Sprintf("%02d:%02d:%02d,%03d", n/3600000, n/60000%60, n/1000%60, n%1000)
}

// word is one validated timed word from a source transcript.
type word struct {
	text       string
	start, end float64
}

// validateTranscript checks every word timestamp before any caption output is written.
// Overlap policy: consecutive words across all segments must satisfy start >= prevEnd
// with end >= start; missing, inverted, overlapping or unordered timestamps fail.
func validateTranscript(raw []byte) ([][]word, error) {
	var transcript struct {
		Segments []struct {
			Words []struct {
				Word  string   `json:"word"`
				Start *float64 `json:"start"`
				End   *float64 `json:"end"`
			} `json:"words"`
		} `json:"segments"`
	}
	if err := json.Unmarshal(raw, &transcript); err != nil {
		return nil, err
	}
	segments := make([][]word, 0, len(transcript.Segments))
	prevEnd := 0.0
	hasPrev := false
	for si, seg := range transcript.Segments {
		var words []word
		for wi, w := range seg.Words {
			if w.Start == nil || w.End == nil {
				return nil, fmt.Errorf("segment %d word %d: missing timestamp", si, wi)
			}
			s, e := *w.Start, *w.End
			if math.IsNaN(s) || math.IsInf(s, 0) || math.IsNaN(e) || math.IsInf(e, 0) || s < 0 || e < s {
				return nil, fmt.Errorf("segment %d word %d: invalid interval %g..%g", si, wi, s, e)
			}
			if hasPrev && s < prevEnd {
				return nil, fmt.Errorf("segment %d word %d: overlapping or unordered timestamp %g before %g", si, wi, s, prevEnd)
			}
			prevEnd, hasPrev = e, true
			if text := strings.TrimSpace(w.Word); text != "" {
				words = append(words, word{text: text, start: s, end: e})
			}
		}
		segments = append(segments, words)
	}
	return segments, nil
}

// sourceTime maps an edited boundary back to its span index and source seconds.
// Start boundaries at an interior cut map to the following span; end boundaries map to the preceding span.
func sourceTime(spans []cut, edited float64, end bool) (int, float64, error) {
	total := spans[len(spans)-1].out
	if math.IsNaN(edited) || math.IsInf(edited, 0) || edited < -1e-6 || edited > total+1e-6 {
		return 0, 0, fmt.Errorf("edited time %g outside cut map 0..%g", edited, total)
	}
	t := min(max(edited, 0), total)
	for i, s := range spans {
		if end {
			if t <= s.out+1e-9 || i == len(spans)-1 {
				return i, s.start + (t - s.in), nil
			}
		} else if t < s.out-1e-9 || i == len(spans)-1 {
			return i, s.start + (t - s.in), nil
		}
	}
	return 0, 0, fmt.Errorf("edited time %g outside cut map", edited)
}

// sourceRange maps an edited interval to either a single contiguous source interval
// or explicit per-span provenance when crossing noncontiguous or reordered cuts.
func sourceRange(spans []cut, start, end float64) (*float64, *float64, []sourceSpan, error) {
	if end <= start {
		return nil, nil, nil, fmt.Errorf("invalid edited interval %g..%g", start, end)
	}
	i0, srcIn, err := sourceTime(spans, start, false)
	if err != nil {
		return nil, nil, nil, err
	}
	i1, srcOut, err := sourceTime(spans, end, true)
	if err != nil {
		return nil, nil, nil, err
	}
	contiguous := true
	for k := i0; k < i1; k++ {
		if math.Abs(spans[k].end-spans[k+1].start) > 1e-5 {
			contiguous = false
			break
		}
	}
	if contiguous {
		return &srcIn, &srcOut, nil, nil
	}
	var parts []sourceSpan
	for k := i0; k <= i1; k++ {
		in, out := spans[k].start, spans[k].end
		if k == i0 {
			in = srcIn
		}
		if k == i1 {
			out = srcOut
		}
		if out > in+1e-9 {
			parts = append(parts, sourceSpan{In: in, Out: out})
		}
	}
	return nil, nil, parts, nil
}

// baselineDigest computes the sha256 fingerprint of canonical baseline captions.
func baselineDigest(lines []caption) (string, error) {
	raw, err := json.Marshal(lines)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// readEdits parses and validates a versioned caption correction sheet.
func readEdits(path string) (editSheet, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return editSheet{}, err
	}
	var sheet editSheet
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sheet); err != nil {
		return editSheet{}, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return editSheet{}, fmt.Errorf("trailing edit sheet data")
	}
	if sheet.Version != 1 {
		return editSheet{}, fmt.Errorf("unsupported edit sheet version %d", sheet.Version)
	}
	if sheet.Timeline != "" && sheet.Timeline != "source" && sheet.Timeline != "edited" {
		return editSheet{}, fmt.Errorf("unsupported edit timeline %q", sheet.Timeline)
	}
	return sheet, nil
}

// applyEdits applies deterministic human corrections while preserving source/edited clocks.
// Corrected output captions must be strictly non-overlapping (start >= prevEnd);
// corrections that cross noncontiguous source cuts are rejected unless explicitly split.
func applyEdits(base []caption, spans []cut, sheet editSheet) ([]caption, error) {
	hasBaseline := sheet.Baseline != ""
	if hasBaseline {
		got, err := baselineDigest(base)
		if err != nil {
			return nil, err
		}
		want := sheet.Baseline
		if !strings.HasPrefix(want, "sha256:") {
			want = "sha256:" + want
		}
		if got != want {
			return nil, fmt.Errorf("stale edit sheet: baseline %s does not match %s", want, got)
		}
	}
	byCue := map[int][]captionEdit{}
	seenMod := map[int]bool{}
	for i, e := range sheet.Edits {
		switch e.Action {
		case "replace", "split", "delete":
			if e.Cue < 1 || e.Cue > len(base) {
				return nil, fmt.Errorf("edit %d: cue %d out of range 1..%d", i, e.Cue, len(base))
			}
			if !hasBaseline && e.ExpectText == "" {
				return nil, fmt.Errorf("edit %d: require expect_text or baseline fingerprint", i)
			}
			if seenMod[e.Cue] {
				return nil, fmt.Errorf("edit %d: duplicate action on cue %d", i, e.Cue)
			}
			seenMod[e.Cue] = true
		case "insert":
			if e.Cue < 0 || e.Cue > len(base) {
				return nil, fmt.Errorf("edit %d: insert cue %d out of range 0..%d", i, e.Cue, len(base))
			}
			if !hasBaseline && (e.Cue == 0 || e.ExpectText == "") {
				return nil, fmt.Errorf("edit %d: insert requires expect_text or baseline fingerprint", i)
			}
		default:
			return nil, fmt.Errorf("edit %d: unknown action %q", i, e.Action)
		}
		byCue[e.Cue] = append(byCue[e.Cue], e)
	}
	var out []caption
	addInsert := func(e captionEdit) error {
		if e.Cue > 0 && e.ExpectText != "" && base[e.Cue-1].Text != e.ExpectText {
			return fmt.Errorf("insert after cue %d: text mismatch", e.Cue)
		}
		if e.Start == nil || e.End == nil || *e.End <= *e.Start || strings.TrimSpace(e.Text) == "" {
			return fmt.Errorf("insert after cue %d: require start < end and text", e.Cue)
		}
		srcIn, srcOut, parts, err := sourceRange(spans, *e.Start, *e.End)
		if err != nil {
			return err
		}
		if len(parts) > 0 {
			return fmt.Errorf("insert after cue %d: correction crosses cut boundary; split explicitly", e.Cue)
		}
		out = append(out, caption{Start: *e.Start, End: *e.End, SourceIn: srcIn, SourceOut: srcOut, Text: strings.TrimSpace(e.Text), Edited: true})
		return nil
	}
	for _, e := range byCue[0] {
		if err := addInsert(e); err != nil {
			return nil, err
		}
	}
	for idx, line := range base {
		cue := idx + 1
		var inserts []captionEdit
		deleted := false
		for _, e := range byCue[cue] {
			if e.Action == "insert" {
				inserts = append(inserts, e)
				continue
			}
			if e.ExpectText != "" && line.Text != e.ExpectText {
				return nil, fmt.Errorf("cue %d: text mismatch", cue)
			}
			switch e.Action {
			case "delete":
				deleted = true
			case "replace":
				if e.Text != "" {
					line.Text = strings.TrimSpace(e.Text)
				}
				if e.Start != nil || e.End != nil {
					if e.Start != nil {
						line.Start = *e.Start
					}
					if e.End != nil {
						line.End = *e.End
					}
					srcIn, srcOut, parts, err := sourceRange(spans, line.Start, line.End)
					if err != nil {
						return nil, fmt.Errorf("cue %d: %w", cue, err)
					}
					if len(parts) > 0 {
						return nil, fmt.Errorf("cue %d: correction crosses cut boundary; split explicitly", cue)
					}
					line.SourceIn, line.SourceOut, line.SourceSpans = srcIn, srcOut, nil
				}
				if line.End <= line.Start || line.Text == "" {
					return nil, fmt.Errorf("cue %d: invalid replaced caption", cue)
				}
				line.Edited = true
			case "split":
				if e.At == nil || *e.At <= line.Start || *e.At >= line.End || strings.TrimSpace(e.Text) == "" || strings.TrimSpace(e.RightText) == "" {
					return nil, fmt.Errorf("cue %d: invalid split", cue)
				}
				lIn, lOut, lParts, err := sourceRange(spans, line.Start, *e.At)
				if err != nil {
					return nil, fmt.Errorf("cue %d: %w", cue, err)
				}
				rIn, rOut, rParts, err := sourceRange(spans, *e.At, line.End)
				if err != nil {
					return nil, fmt.Errorf("cue %d: %w", cue, err)
				}
				left := caption{Start: line.Start, End: *e.At, SourceIn: lIn, SourceOut: lOut, SourceSpans: lParts, Text: strings.TrimSpace(e.Text), Edited: true}
				right := caption{Start: *e.At, End: line.End, SourceIn: rIn, SourceOut: rOut, SourceSpans: rParts, Text: strings.TrimSpace(e.RightText), Edited: true}
				out = append(out, left, right)
				deleted = true
			}
		}
		if !deleted {
			out = append(out, line)
		}
		for _, ins := range inserts {
			if err := addInsert(ins); err != nil {
				return nil, err
			}
		}
	}
	for i, c := range out {
		if c.End <= c.Start {
			return nil, fmt.Errorf("edited cue %d: invalid interval %g..%g", i+1, c.Start, c.End)
		}
		if i > 0 && c.Start < out[i-1].End {
			return nil, fmt.Errorf("edited cue %d: overlapping start %g before previous end %g", i+1, c.Start, out[i-1].End)
		}
	}
	return out, nil
}

// Index projects validated word timestamps into the edit. Partly cut words are excluded.
func Index(cuts, words, out string) error {
	return IndexEdits(cuts, words, "", out)
}

// IndexEdits projects or revises validated word timestamps with optional editorial corrections.
// Zero-length words use half-open [span.start, span.end) membership at cut boundaries.
// Corrected output captions are enforced to be non-overlapping (start >= prevEnd).
func IndexEdits(cuts, words, edits, out string) error {
	raw, err := os.ReadFile(cuts)
	if err != nil {
		return err
	}
	spans, err := readCuts(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	var sheet editSheet
	if edits != "" {
		sheet, err = readEdits(edits)
		if err != nil {
			return err
		}
	}
	raw, err = os.ReadFile(words)
	if err != nil {
		return err
	}
	segments, err := validateTranscript(raw)
	if err != nil {
		return err
	}
	var lines []caption
	if sheet.Timeline == "edited" {
		for _, seg := range segments {
			if len(seg) == 0 {
				continue
			}
			var text []string
			for _, w := range seg {
				text = append(text, w.text)
			}
			start, end := seg[0].start, seg[len(seg)-1].end
			srcIn, srcOut, parts, err := sourceRange(spans, start, end)
			if err != nil {
				return err
			}
			lines = append(lines, caption{Start: start, End: end, SourceIn: srcIn, SourceOut: srcOut, SourceSpans: parts, Text: strings.Join(text, " ")})
		}
	} else {
		for _, span := range spans {
			for _, seg := range segments {
				var text []string
				var srcIn, srcOut float64
				for _, w := range seg {
					if w.start < span.start || w.end > span.end || (w.start == w.end && w.end == span.end) {
						continue
					}
					if len(text) == 0 {
						srcIn = w.start
					}
					srcOut = w.end
					text = append(text, w.text)
				}
				if len(text) == 0 {
					continue
				}
				inCopy, outCopy := srcIn, srcOut
				line := caption{
					Text:      strings.Join(text, " "),
					SourceIn:  &inCopy,
					SourceOut: &outCopy,
					Start:     span.in + (srcIn - span.start),
					End:       span.in + (srcOut - span.start),
				}
				if line.End <= line.Start {
					return fmt.Errorf("zero-duration caption at %g", line.Start)
				}
				lines = append(lines, line)
			}
		}
	}
	if edits != "" {
		lines, err = applyEdits(lines, spans, sheet)
		if err != nil {
			return err
		}
	}
	if len(lines) == 0 {
		return fmt.Errorf("no complete words in cut")
	}
	var srt strings.Builder
	for i, line := range lines {
		fmt.Fprintf(&srt, "%d\n%s --> %s\n%s\n\n", i+1, stamp(line.Start), stamp(line.End), line.Text)
	}
	if err = os.Mkdir(out, 0700); err != nil {
		return err
	}
	raw, err = json.MarshalIndent(lines, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(out, "captions.json"), raw, 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "captions.srt"), []byte(srt.String()), 0600)
}
