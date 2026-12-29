package tonloc

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// cut keeps source and edited seconds together.
type cut struct{ start, end, in, out float64 }

// readCuts checks both clocks and rejects discontinuities.
func readCuts(r io.Reader) ([]cut, error) {
	reader := csv.NewReader(r)
	reader.Comma = '\t'
	rows, err := reader.ReadAll()
	if err != nil || len(rows) < 2 || strings.Join(rows[0], " ") != "source_in source_out edit_in edit_out" || len(rows[0]) != 4 {
		return nil, fmt.Errorf("expected four-column cut map with source and edit times")
	}
	var result []cut
	total := 0.0
	for i, row := range rows[1:] {
		var times [4]float64
		for j, s := range row {
			v, err := strconv.ParseFloat(s, 64)
			if err != nil || math.IsNaN(v) || v < 0 || v > 86400 {
				return nil, fmt.Errorf("cut %d: invalid time %q", i, s)
			}
			times[j] = v
		}
		start, end, in, out := times[0], times[1], times[2], times[3]
		if end-start < 0.016 || math.Abs(in-total) > 0.00001 || math.Abs((out-in)-(end-start)) > 0.00001 {
			return nil, fmt.Errorf("cut %d: inconsistent clocks", i)
		}
		result = append(result, cut{start, end, in, out})
		total = out
	}
	return result, nil
}

// parseCuts compiles validated intervals into a narration graph.
func parseCuts(r io.Reader) (string, float64, error) {
	rows, err := readCuts(r)
	if err != nil {
		return "", 0, err
	}
	var graph, inputs strings.Builder
	for i, c := range rows {
		start, end := c.start, c.end
		fmt.Fprintf(&graph, "[0:a]atrim=start=%f:end=%f,asetpts=PTS-STARTPTS,afade=t=in:st=0:d=0.008,afade=t=out:st=%f:d=0.008[a%d];", start, end, end-start-.008, i)
		fmt.Fprintf(&inputs, "[a%d]", i)
	}
	fmt.Fprintf(&graph, "%sconcat=n=%d:v=0:a=1,highpass=f=70,afftdn=nr=10:nf=-43:tn=1:gs=8,equalizer=f=2600:t=q:w=0.9:g=-2,loudnorm=I=-16:TP=-2:LRA=11,alimiter=limit=0.79:level=0[out]", inputs.String(), len(rows))
	return graph.String(), rows[len(rows)-1].out, nil
}

// mute builds a sample-clock envelope with half-gain edges of ten milliseconds.
func mute(path string, total float64) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var windows [][]float64
	if err = json.Unmarshal(data, &windows); err != nil {
		return "", err
	}
	gain := "1"
	cursor := 0.0
	for i, w := range windows {
		if len(w) != 2 || w[0] < cursor || w[1] > total || w[1]-w[0] < .02 {
			return "", fmt.Errorf("invalid mute %d", i)
		}
		first, last := math.Round(w[0]*48000), math.Round(w[1]*48000)
		gain += fmt.Sprintf("*if(between(n,%.0f,%.0f),if(between(n,%.0f,%.0f),0,0.5),1)", first, last-1, first+480, last-481)
		cursor = w[1]
	}
	return "aeval='floor(val(0)*8388608*" + gain + ")/8388608':c=mono", nil
}

// Narrate cuts a recorded performance, retaining the unmuted master and edit map.
func Narrate(ctx context.Context, source, cuts, mutes, out string) error {
	raw, err := os.ReadFile(cuts)
	if err != nil {
		return err
	}
	graph, total, err := parseCuts(strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	envelope, err := mute(mutes, total)
	if err != nil {
		return err
	}
	if err = os.Mkdir(out, 0700); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(out, "cut-map.tsv"), raw, 0600); err != nil {
		return err
	}
	draft := filepath.Join(out, "draft.wav")
	if err = command(ctx, "-i", source, "-filter_complex", graph, "-map", "[out]", "-ar", "48000", "-ac", "1", "-c:a", "pcm_s24le", draft); err != nil {
		return err
	}
	if err = command(ctx, "-i", draft, "-af", envelope, "-c:a", "pcm_s24le", filepath.Join(out, "narration.wav")); err != nil {
		return err
	}
	info, err := os.Stat(filepath.Join(out, "narration.wav"))
	if err != nil {
		return err
	}
	if math.Abs(float64(info.Size())/144000-total) > .01 {
		return fmt.Errorf("recording does not span the cut map")
	}
	return nil
}
