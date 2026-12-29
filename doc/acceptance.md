# Two production fixtures

Keep the source folders outside the repository. Set `L` to the folder
containing the Lamb script and `M` to the story folder containing the
Miami recording. Set `F` to the Iosevka collection. Work from the module
root and choose fresh output paths. Both productions use the same binary.

## Script and plates

    tonloc cards "$L" testdata/lamb.json "$F" lamb-proof

The adapter comes from the Story cards and pace packages at
`2346f8651ec3c48d76862f5013efb525bcee1f40`. All 56 stills, 72 plate
frames and the contact sheet matched the existing pngs byte for byte.
The full script contains 56 cues and takes 1641.6337 estimated seconds.
The supplementary page is timed separately.

The saved sheet belongs to `36ddf3018883852423b32daad71ea654d2ddf7bc`.
That manuscript reproduces its 26 minutes and 4 seconds. The later text
runs 27 minutes and 21 seconds. The folder contains no finished recorded
performance. The proof does not invent one.

## Recorded episode

    P="$M/miami-production"
    C="$P/composite"
    R="$P/revision"
    tonloc pace "$R/verification.json"
    tonloc cards "$P/card-generator" testdata/miami.json "$F" miami-proof
    tonloc voice "$M/section one, miami.m4a" "$R/cut-map.tsv" testdata/mutes.json sound
    tonloc index "$R/cut-map.tsv" "$P/miami-revised.json" text
    tonloc film "$M" "$C/edit-decision-list.json" reference
    tonloc film "$M" "$C/edit-decision-list.json" rebuilt --deck miami-proof --master sound/narration.wav
    tonloc review rebuilt/review.mp4 "$C/captions.json" "$C/video-review-notes.json" rebuilt/index.html

The 34 cuts reproduced the draft wave byte for byte. All 211,982,400
decoded sample bytes matched the supplied clap-suppressed narration after
four mute windows. The 36 regenerated cards use the shared studio design.
The reveal is six seconds and 180 frames. When `Conform` runs against a
card deck, it selects `<id>.mp4` for animated overlays unless the edit
list marks `"still": true`; invalid or inaccessible video paths fail.

Both exports have 74 background slots and 46 overlays. Each has 44,163
frames at 30 fps and lasts 1472.1 seconds. Midpoint comparisons against
the intended artwork at 320 by 180 gave a maximum root mean square error
below 3.14 on an eight-bit scale. Three-second mono samples at 10, 100,
400, 750, 1100 and 1450 seconds correlated above 0.99999 with the master.

## Caption projection and editorial corrections

`tonloc index` validates every word timestamp before writing output:
missing, inverted, overlapping or unordered words fail, while interior
zero-duration aligned words are retained and zero-length words at cut
boundaries use half-open `[source_in, source_out)` membership. The word
projection of `miami-revised.json` yields 306 draft captions.

To reproduce the 320 revised captions without opaque copying, pass a
version-1 correction sheet via `tonloc index MAP WORDS OUT --edits FILE`.
Each sheet requires a `baseline` sha256 fingerprint or per-edit
`expect_text` guards so stale edits fail, enforces non-overlapping cues
(`start >= prevEnd`), and maps endpoints boundary-aware to
`source_in`/`source_out` or explicit `source_spans` across cuts.

Verified against the external Miami fixture (`revision/verification.json`
with 320 segments and 4,374 words, plus 19 guarded `replace` edits):
320/320 captions matched `composite/captions.json` on `start`, `end` and
`text`, with full source-clock provenance preserved and zero overlaps.
Keep earlier audio notes with their original cut; an automatic match
cannot resolve open listening notes or background noise.

## Automated checks

Set `TONLOC_LAMB`, `TONLOC_MIAMI` and `TONLOC_FONT` to those same inputs.
For historical timing, set `TONLOC_OLD_SCRIPT` to the prior manuscript.
Run `game test -- -p 2 ./...`. Private tests skip without their inputs.
The portable film test makes a real edit and checks every frame across
an opaque inset and both transparent gaps. It needs ffmpeg and ffprobe.

[Takin pins](takin.txt) record the road build. Slayer read the first job
and Omnipositor compared the title frame with zero channel difference.
The road catalogue still rejects the missing architeuthis-bath entry.
The media interfaces do not need catalogue enumeration.
