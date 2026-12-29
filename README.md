# ton-loc

<!-- firehouse: top -->
![ton lōc: the podcast engine for slayer i got it goin' on babygirl](doc/assets/banner.png)
<!-- /firehouse: top -->

The podcast engine for Slayer.

A marked script and a recording have different clocks. Plan pictures on the
first, cut the second, and keep the source time of every retained interval.

## Make a review copy

Tonloc takes a performance, a cut map and pictures. It makes a mono master,
caption files, a film and a local page for marking corrections. Start with
just a script to find out how long a section runs or where a card needs
more time.

Build the command with Go. Media work uses ffmpeg and ffprobe on the path.
The card studio uses Iowan Old Style and Avenir Next on macOS and a supplied
Iosevka font collection. The other commands do not open fonts.



    go install ./cmd/tonloc

Run each stage independently. Output directories and review pages must be
new. The paths below stand for your production files.

    tonloc pace words.json
    tonloc cards manuscript style.json Iosevka.ttc proofs
    tonloc voice recording.m4a cuts.tsv mutes.json sound
    tonloc index cuts.tsv words.json text
    tonloc film project edit.json screen --deck proofs --master sound/narration.wav
    tonloc review screen/review.mp4 text/captions.json notes.json screen/index.html

Open the page beside the film. Click a caption to pause there. Save a point
at the playhead or mark the start of an interval and save at the end.
Export notes before revising the edit. Keep a separate page per cut.

For a shared review log on this machine, run `tonloc serve review.pzm`.
The [feedback contract](PACKAGE.md#feedback-for-local-tools) includes a
sample config, supported requests and revision rules.

Use [the contracts](PACKAGE.md) to connect a renderer, editor or transcriber.
The [two fixture runs](doc/acceptance.md) show how to reproduce both
productions without putting recordings or private scripts in the module.

<!-- firehouse: bottom -->
![a renderer for your universe.](doc/assets/closing.png)
<!-- /firehouse: bottom -->
