# Validation

How to check changes: syntax, lint, tests, and manual browser checks. Part of
the project notes in [AGENTS.md](../AGENTS.md).

## Validation

The project is Go (stdlib only, Go 1.22+; locally `export
PATH=$HOME/go/go1.27.5/bin:$PATH` if Go is not on the PATH). Keep the code
`gofmt`-clean and `go vet`-clean.

Useful checks:

```bash
test -z "$(gofmt -l .)" && go vet ./... && go test -race ./...
bash -n scripts/install.sh scripts/update.sh build.sh && shellcheck install.sh update.sh build.sh photina
git diff --check
./build.sh && ./photina gallery update other   # exits 2
```

Run Go commands from the repository root (the module root; `go.mod` is there). `./build.sh` rebuilds the
committed binaries `photina-linux-amd64` and `photina-linux-arm64`; commit
them together with the source change that needs them.

Tests skip themselves when an external tool is missing: `exiftool` for the
metadata and split-by-year tests, ImageMagick (`magick` or `convert`) for the
thumbnail generation test. `caddy`, `sudo` and `systemctl` are replaced by stub
scripts on `PATH` (`testutil.FakeTools`), so the Caddy tests need no real
Caddy; a real Caddy has not been exercised against the generated block by
these tests.

The index writer should be tested with an album title containing `&`; the
generated index must contain the literal ampersand and no `__ALBUM_LIST__`
marker. A parent whose preview comes from an `&` sub-album should produce a
thumbnail URL containing `%26`.

The Go tests are self-contained: each uses a temporary directory and never
touches configured data (`testutil.Capture` swaps stdout/stderr). They cover,
per package: `config` (parser, defaults, permission warning), `cksum`,
`media` (extensions, viewer variants, album and child ordering, visibility),
`cache` (stale cleanup rules, traversal-safe delete), `scan`, `lock` (held lock
message), `metadata` (parsing, md5sum-format manifests, change detection,
exiftool run), `thumbs` (ImageMagick arguments per display mode, real output
widths, check, disk-usage grouping with hard links, delete by size), `gallery`
(URL/index helpers, shallow fragments, manifest invalidation, guest visibility,
per-breakpoint sources, EXIF ordering, stale fragments, previews, `&` names),
`caddy` (rendering, merging, hashing and reload through stub tools), `images`
(duplicates check/eliminate, split-by-year, fix-names) and `cli` (exit codes,
deletes, completion script run in real bash).

The inline JavaScript can be extracted from `src/templates/index.html.template`
and checked with `node --check`. Focused tests should generate temporary
three-level album trees and verify that fragments contain only immediate child
records (with correct album/photo counts, no `<details>`), that the index list
carries counts, and that adding a media file, or a photo in a child album,
changes the manifest or children signature and regenerates the fragment. Album-order tests should include
ordinary names and `YYYY`, `YYYY-MM-DD`, and `YYYY_MM_DD` names, verifying that
date-based names are newest-first and ordinary names are ascending.

Browser check of the album panels (generate a test gallery, serve it, open
it in Firefox): tiles keep their position when an album opens; Previous/Next
and Newer/Older switch albums; Back/forward and a pasted `#/Album/Sub-album`
link restore the open path; Escape closes the innermost panel; the photo
gallery inside a panel loads and does not blank the hash; search and the
letter strip work; at 390px only the innermost open album is shown, the
pinned bar shows the trail (`‹ Album › Sub-album`), `‹`, a crumb and the
phone's Back button each go up one level, and the parent list keeps its scroll
position (an iframe 390px wide works for this check).

Language check: a first visit shows Bulgarian (`<html lang=bg>`); `EN` switches
all text (title, search, counts and plurals, month names, panel buttons, loading
and error messages) without closing the open album or losing the scroll
position, and the choice survives a reload.

Responsive layout validation should open a three-level album with portrait
and landscape photos at 320px, 390px, 768px, and 1280px viewport widths.
Check multiple thumbnail columns for cascading/grid layouts, all media being
reachable, no horizontal page overflow, resize/orientation relayout, and
closing/reopening albums. Check justified layout and smaller custom thumbnail
sizes as well. Run `go test ./...` and extract generated inline scripts for
`node --check` after changing gallery options.

The responsive change was checked in Chromium using a temporary generated
three-level album with 12 alternating landscape/portrait photos. Cascading
showed 2 columns at 320px, 3 at 390px, 4 at 768px, and 4 at 1280px, with no
horizontal overflow. Resizing back to 320px restored 2 columns. Reopening
and scrolling loaded all 12 photos, and a long unbroken title stayed within
the viewport. Grid and justified layouts also fit at 320px; a custom 90px
size remained 90px and produced 3 cascading columns. The BATS tests (since replaced by the Go tests), generated JavaScript
syntax checks, and `git diff --check` passed.

## CI

`.github/workflows/ci.yml`: `test` (shellcheck of the shell scripts,
`gofmt`, `go vet`, `go test -race` with exiftool, ImageMagick and ffmpeg
installed), `build` (runs `./build.sh`, warns when the committed binaries differ from a
fresh build, uploads both binaries) and `release` (one `photina-linux.tar.gz` with both architectures, the launcher, `src/templates` and `src/assets`, on `v*` tags).

## Quality tools

Run from the project root (they live in `~/workspace`): `crapper` (CRAP score
per function; keep functions under 10 by splitting or testing), `dryer`
(duplication; remove pairs ranking 0.8 or higher) and `mutator` (mutation
testing; cover the uncovered and kill the survivors). Their output goes to
`.metrics/` and `target/`, which are git-ignored.
