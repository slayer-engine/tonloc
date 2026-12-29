# Tonloc contracts

Import `github.com/slayer-engine/tonloc` for the production stages and
`github.com/slayer-engine/tonloc/pace` for speech timing. Callers own
the source files. Tonloc accepts paths at the boundary and keeps mutable
font caches, decoded cards, frame buffers and edit decisions private.
Give each run a fresh output directory. A failed run can leave evidence
there. Only treat an export as complete after the call succeeds.

## Who owns what

| Input or operation | Owner and boundary |
| --- | --- |
| Scene, models, lighting and development | Slayer jobs and their renderer produce the plates. |
| Layered scenes and objective image comparisons | Omnipositor renders sets and compares images. |
| Glyph geometry in a scene | Typography owns solid lettering. The cards use flat font faces. |
| Terminal sessions, screen capture and demos | The source application supplies movies or stills. |
| Transcription | A transcriber supplies word timestamps. A human approves edits. |
| Cues, cut maps, narration mix and proof pages | Tonloc owns editorial time and presentation. |
| Media decode, filters and encode | Local ffmpeg, invoked directly without a shell. |
| Repository graphics | Firehouse owns the banner, lettering and closing image. |

No sibling checkout is imported by path. A Slayer or Omnipositor image can
be used as a still overlay or placed in a deck. Direct renderer access,
a shared scene graph and a running editor are unnecessary. This keeps the
same film command usable with a terminal capture or a filmed interview.

## Cards

`Cards(ctx, folder, style, font, out)` reads `cards.json` below the folder.
A bare list uses `ID`, `Kind`, `Text`, `Voice`, `Who`, `Asked`, `Note`, `Lit`,
`Plate`, `At`, `Rows`, `Early` and `Ruler`. Kinds are said, code, title, times,
tally, field, stars, span, bars and list. Rows carry Head, Text, Value and Bad.
The field diagram contrasts radial strokes and loops.

A plate key selects `plates/KEY-term.png`. The crop fraction At runs from
zero on the left to one on the right. Cell gives the physical width and
height of a source pixel. Omit it for square pixels. All plate pngs also
get standalone frames. Use a new folder per proof.

    [{"ID":"start","Kind":"said","Text":"Listen.","Who":"Host","Voice":"host"}]

A version-one object instead holds `version`, `canvas`, `fps` and `cards`.
Types are quote, code, comparison, metric, metric_pair and equation. Preserve
the original source manifest for editorial metadata. Code takes the supplied
excerpt or its fallback. Equations take an ordered list of strings from
`Reveals` by card id. Each stage gets an equal share of `duration_seconds`.

The style can name speakers in `Voices` with six-digit hex values or assign
`Palette` colours in first-appearance order. With an ordered palette,
`HostIndex` and `AccentIndex` are one-based. Optional `Sources` is a glob
under the deck root. Each quotation and prompt must occur in a source
after layout normalization and removal of single bracketed insertions.

`Scripts` lists Markdown files. Separate blocks with blank lines. A
second-level heading starts a section. A card cue such as `[CARD start]`
opens a hold, `[HOLD 3]` adds three seconds and a show directive closes it.
Show directions are editorial instructions for selecting footage.
Timing sheets contain reading warnings, section word counts and open time.
The matching json retains unrounded cue and section times.

## Sound and words

`pace.Read` takes a transcript with `segments[].words[]` containing word and
start. `pace.Fit` measures seconds per letter, short pause and sentence.
Use its output as the style's Pace. A script estimate includes a separate
paragraph breath. A recording takes precedence once it exists.

`Narrate(ctx, source, cuts, mutes, out)` reads tab-separated seconds with
the header below. Edited time starts at zero and has no gaps. Source
intervals may be reordered. Both sides of each row must last equally long.

    source_in   source_out   edit_in   edit_out

The mono chain uses eight-millisecond fades, a 70 Hz high pass, noise
reduction, a cut at 2.6 kHz, a loudness target of minus 16 LUFS and a
limiter. Mutes are sorted pairs of edited seconds, for example
`[[2.1,2.4]]`, with half gain on the first and last ten milliseconds.
Use `[]` for none. The draft precedes suppression. The final wave is
48 kHz and 24 bit. A target is not a measured loudness guarantee.

`Index(cuts, words, out)` consumes the same map and requires word end
times as well. It excludes partially cut words, splits segments at splices
and writes SubRip plus caption json with both clocks. It cannot hear
clipped syllables or verify spellings. Preserve corrected captions separately.

## Picture and review

`Assemble(ctx, root, plan, out)` accepts an edit list like this one.
Media names resolve under root. All intervals are half open in seconds.
Use compatible video streams with matching dimensions, codec and time base,
each long enough for its slot. Background coverage must be continuous.
Overlays are nonoverlapping pngs and gaps reveal the background.

    {
      "version": 1, "canvas": [1920,1080], "fps": 30,
      "audio_duration_seconds": 10, "audio": "voice.wav",
      "background": [{"start":0,"end":10,"asset":"scene.mp4"}],
      "overlays": [{"start":1,"end":7,"asset":"start.png",
                    "type":"quote","asset_id":"start"}]
    }

`Conform(ctx, root, plan, deck, master, out)` can replace narration and
the six editorial types by id from the new deck. Empty paths preserve
the original references. Source stills and revision artwork stay in place.
Only narration enters the sound mix. The export checks stream count, codecs,
dimensions, frame count and audio duration.

`Review(media, captions, notes, out)` creates an offline page beside the
media. Captions have start, end and text. Notes have time, optional end
and text. Both arrays use edited seconds. Start with `[]` for no notes.
Browser storage varies for local files. Export a json copy explicitly.

## Feedback for local tools

Use `tonloc serve review.pzm` or import `github.com/slayer-engine/tonloc/feedback`.
Call `feedback.Open(path)`, defer `Close()`, then `Serve(ctx, output)`.
The server prints its loopback URL. Use one writer per private store.
Only run on a trusted machine. Other local processes can post feedback.

    listen 127.0.0.1:0
    store decisions
    item cover :: doc/assets/banner.png
    item take :: narration.wav
    item cut :: screen/review.mp4

Port zero selects a free port. Paths resolve beside the config. Only
list finished files. Restart after rendering. The board holds each file
open, so an atomic replacement leaves the old cut available until restart.
Size or modification time changes on an open file cause a conflict.
The board neither edits nor deletes the sources.

* GET /api/items returns ordered objects with id, revision (SHA-256 of
  content), and MIME type. GET /media/{id}/{revision} accepts byte ranges.
* POST /api/feedback/{id} accepts application/json. Supply revision and
  kind (note, keep, redo, clear). A note requires text. Optional time is
  a nonnegative offset in seconds for audio or video. Optional end must
  follow time. The caller checks duration. A stale revision returns 409.
* GET /api/feedback/{id} returns newline-delimited JSON for the current
  cut, oldest first. A successful POST returns 201 after adding a line
  with UTC created time to {id}-{revision}.jsonl. The latest decision
  wins. Clear withdraws a decision while preserving the history.

The offline caption player and its JSON export remain independent.
The server has no dependency on a renderer, episode format or queue.
