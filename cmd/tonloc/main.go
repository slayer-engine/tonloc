// Command tonloc produces narrated films.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"

	"github.com/janearc/puzzlemouth/pzm"
	"github.com/janearc/puzzlemouth/verb"
	"github.com/slayer-engine/tonloc"
	"github.com/slayer-engine/tonloc/feedback"
	"github.com/slayer-engine/tonloc/pace"
)

var build, built, who, sessions string

// main leaves dispatch and diagnostics to puzzlemouth.
func main() { os.Exit(tool().Run(os.Args[1:], os.Stdout, os.Stderr)) }

// tool describes each file contract before the first write.
func tool() *pzm.Tool {
	t := pzm.New("tonloc", "the podcast engine for slayer", pzm.Build(build), pzm.Built(built), pzm.Who(who), pzm.Sessions(sessions))
	facts := verb.NewFacts(verb.WritesTo("new production files"), verb.LeavesAlone, verb.ThisMachine, verb.NoOne, verb.FullCPU)
	t.Verb("film", 'f', "render ROOT EDL OUT", "# film\n\ntonloc film ROOT EDL OUT [--deck DIR] [--master WAV]\n", "Example_film", facts, dispatch(3, func(c pzm.Call, a []string) error {
		return tonloc.Conform(context.Background(), a[0], a[1], c.Value("deck"), c.Value("master"), a[2])
	}), pzm.Value("deck", verb.NoShort, "use regenerated editorial cards by id"), pzm.Value("master", verb.NoShort, "use a new narration track"))
	t.Verb("cards", 'c', "draw DECK STYLE FONT OUT", "# cards\n\ntonloc cards DECK STYLE FONT OUT\n", "Example_cards", facts, dispatch(4, func(_ pzm.Call, a []string) error { return tonloc.Cards(context.Background(), a[0], a[1], a[2], a[3]) }))
	t.Verb("voice", 'v', "cut SOURCE MAP MUTES OUT", "# voice\n\ntonloc voice SOURCE MAP MUTES OUT\n", "Example_voice", facts, dispatch(4, func(_ pzm.Call, a []string) error {
		return tonloc.Narrate(context.Background(), a[0], a[1], a[2], a[3])
	}))
	t.Verb("review", 'r', "index MEDIA CAPTIONS NOTES OUT", "# review\n\ntonloc review MEDIA CAPTIONS NOTES OUT\n", "Example_review", facts, dispatch(4, func(_ pzm.Call, a []string) error { return tonloc.Review(a[0], a[1], a[2], a[3]) }))
	t.Verb("prompt", 't', "teleprompter SCRIPT STYLE OUT", "# prompt\n\ntonloc prompt SCRIPT STYLE OUT [--deck DIR]\n", "Example_prompt", facts, dispatch(3, func(c pzm.Call, a []string) error { return tonloc.Prompt(a[0], a[1], c.Value("deck"), a[2]) }), pzm.Value("deck", verb.NoShort, "show card previews from a proof deck"))
	t.Verb("index", 'i', "retime MAP WORDS OUT", "# index\n\ntonloc index MAP WORDS OUT [--edits FILE]\n", "Example_index", facts, dispatch(3, func(c pzm.Call, a []string) error { return tonloc.IndexEdits(a[0], a[1], c.Value("edits"), a[2]) }), pzm.Value("edits", verb.NoShort, "apply reproducible editorial caption corrections"))
	t.Verb("pace", 'p', "measure WORDS", "# pace\n\ntonloc pace WORDS\n", "Example_pace", verb.NewFacts(verb.WritesTo("standard output"), verb.LeavesAlone, verb.ThisMachine, verb.NoOne, verb.FullCPU), dispatch(1, measure))
	t.Verb("serve", 's', "review local media from CONFIG", "# serve\n\ntonloc serve CONFIG\n", "Example_serve", verb.NewFacts(verb.WritesTo("local feedback logs"), verb.Changes, verb.ThisMachine, verb.NoOne, verb.FullCPU), dispatch(1, serve))
	return t
}

// dispatch validates positional arguments before opening any file.
func dispatch(n int, run func(pzm.Call, []string) error) func(pzm.Call) error {
	return func(c pzm.Call) error {
		a := c.Args()
		if len(a) != n {
			return fmt.Errorf("expected %d paths, received %d", n, len(a))
		}
		if c.DryRun() {
			_, err := fmt.Fprintln(c.Out(), "would process", a)
			return err
		}
		return run(c, a)
	}
}

// measure estimates the speaker profile from timed words.
func measure(c pzm.Call, a []string) error {
	f, err := os.Open(a[0])
	if err != nil {
		return err
	}
	defer f.Close()
	lines, err := pace.Read(f)
	if err != nil {
		return err
	}
	profile, err := pace.Fit(lines)
	if err != nil {
		return err
	}
	return json.NewEncoder(c.Out()).Encode(profile)
}

// serve runs one configured local board until interrupted.
func serve(c pzm.Call, a []string) error {
	b, err := feedback.Open(a[0])
	if err != nil {
		return err
	}
	defer b.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	return b.Serve(ctx, c.Out())
}
