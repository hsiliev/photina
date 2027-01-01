# Photina project notes

## Maintenance requirement

After every code or behavior change, update this `AGENTS.md` and the matching
page under `docs/` (see the index below) in the same change. Record any new
commands, architectural behavior, invariants, performance decisions,
compatibility requirements, and validation steps. Keep the documents
consistent with the actual implementation before completing the task.

## Production server

The albums (`/mnt/gallery/albums`), generated data and the live galleries are
on the **production server**, reached with `ssh root@<server>`; the address is
not stored in this repository (ask the user). Treat it as production: only run
read-only commands there (for example listing folder names) unless the user
explicitly asks for a change, never write to or delete anything under
`/mnt/gallery`, and do not copy album contents off the machine.

## Documentation index

- [docs/commands.md](docs/commands.md): every command's behavior, and the
  locking protocol.
- [docs/thumbnails.md](docs/thumbnails.md): thumbnail and viewer-image
  variants (`_xs/_sm/_me/_la/_xl`), and sizing.
- [docs/gallery.md](docs/gallery.md): gallery generator architecture,
  fragments and invalidation, the browser page (tiles, panels, routing),
  album previews, performance notes.
- [docs/validation.md](docs/validation.md): syntax/lint/test commands and
  manual browser checks.

## Purpose

Photina is a Go (stdlib only) static photo/video gallery generator. Source
media is stored under `ALBUMS_DIR`; generated thumbnails and metadata are
stored in `THUMBNAILS_DIR` and `METADATA_DIR`; gallery HTML is written under
`OUTPUT_DIR/admin` and `OUTPUT_DIR/guest`. It was ported from Bash (the `lib/`
tree and the BATS tests are gone; do not recreate them). Only ImageMagick and
ffmpeg do image/video work, as external programs.

## Project layout

```text
photina                   launcher script: runs photina-linux-<arch> for this machine
photina-linux-amd64,      compiled binaries, NOT in git (git-ignored). scripts/update.sh
photina-linux-arm64       downloads the LATEST release (checksum verified) and warns when
                          the checkout is not that tag; machines are x86_64 and aarch64.
build.sh                  builds both binaries from src/ for local use
scripts/install.sh,        setup; scripts/update.sh pulls the repo (like ../hermes and ../ilios),
                          downloads the binary, links ./photina into /usr/local/bin,
                          runs `photina caddy update`
.github/workflows/ci.yml  test (gofmt, vet, -race tests, shellcheck), build both
                          architectures, release with both binaries + SHA256SUMS on v* tags
go.mod                    the Go module (root; run go commands here)
src/                      Go sources and the files read at run time
  main.go                 finds src/ next to the binary (or PHOTINA_SRC), calls cli.Main
  templates/ assets/      index.html.template, Caddyfile.template, photina.conf.template,
                          gallery/*.html printf fragments, favicon.png and fonts.
                          Read from disk, NOT embedded: the repo is used as cloned, so
                          editing a template needs no rebuild. A release download needs
                          src/templates and src/assets beside the binaries.
  internal/cli            usage, dispatch, every command handler, completion
  internal/config         parser of the Bash-syntax config file (never executes it)
  internal/media          extensions, viewer variants, albums, child ordering, guest visibility
  internal/scan           per-album walk collecting failures
  internal/cache          expected/stale files, safe cleanup, traversal-safe delete
  internal/thumbs         thumbnail/viewer-image generation (ImageMagick), check, disk-usage
  internal/metadata       EXIF (exiftool) records and md5 manifests, parallel
  internal/gallery        gallery generator (index, fragments, escapes)
  internal/caddy          managed Caddy block, hashing, reload
  internal/images         duplicates, split-by-year, fix-names
  internal/directory      mirror a remote server's album layout, clean empties
  internal/lock, cksum, ui, testutil
docs/                     detailed project notes (see Documentation index)
README.md                 end-user installation and usage
```

## CLI

Use `photina thumbnails update|check|disk-usage|delete`,
`photina metadata update|delete` (thumbnails and metadata are separate caches),
`photina gallery update|delete admin|guest`, `photina caddy update`,
`photina images duplicates check|eliminate`, `photina images fix-names DIR`,
`photina images split-by-year DIR`,
`photina directory layout create HOST [DEST]`,
`photina directory layout cleanup [DIR]` and `photina completion [bash|zsh]`
(docs/commands.md). `directory layout create` reads `ALBUMS_DIR` from the
configuration on a remote server over a single multiplexed `ssh` connection
(ControlMaster, so it authenticates at most once even though it runs `cat` then
`find`; interactive, so it can prompt for the user and password) and recreates
that album directory tree as empty directories locally, skipping year
directories (names that are or begin with a four-digit year, e.g. `2018` or
`2018_08_14-25 - ...`) older than one year back (keeping this year, last year
and any future year); `directory layout cleanup` removes empty directories. The old top-level scripts (`update-thumbnails.sh`,
`generate-*-gallery.sh`, `delete-*.sh`, `check-missing-thumbnails.sh`,
`du-thumbnails.sh`, `cleanup-thumbnails-and-metadata.sh`, `compare-dirs.sh`,
`check-duplicates.sh`, `eliminate-duplicates.sh`, `split-by-year.sh`,
`fix-names.sh`) were removed; do not recreate them. When adding a subcommand,
update `usage`, the dispatch and the completion word lists in `src/internal/cli`,
plus docs/commands.md and tests. Bad usage exits 2, other failures 1.

## Configuration

Commands read `PHOTINA_CONFIG` (default `/etc/photina/photina.conf`). It keeps
the Bash syntax but is parsed, not executed (`src/internal/config`): `KEY=value`,
quotes, arrays, comments, `$VAR`, `${VAR:-default}`; `$(...)` and backticks are
rejected with the line number. A warning is printed unless the mode is 600.
Keys (template in `src/templates/photina.conf.template`): `ALBUMS_DIR`,
`OUTPUT_DIR`, `THUMBNAILS_DIR`, `METADATA_DIR`, `CADDYFILE`, `HOST`, `PORT`,
`ADMIN_PASSWORD`, `GUEST_PASSWORD` (hashed with `caddy hash-password`, never
written in plaintext), `GUEST_ALBUMS` (album paths guests may open),
`THUMBNAIL_SIZE`, `MEDIUM_SIZE`, `IMAGE_EXTENSIONS`, `VIDEO_EXTENSIONS`, and
`THUMBNAIL_DISPLAY_MODE` (`cascading`, `justified`, or a grid mode). Output
directories must lie outside `ALBUMS_DIR`.

Runtime dependencies: ImageMagick (`magick` or `convert`), `exiftool`,
`ffmpeg`, `ffmpegthumbnailer`, and `caddy`/`sudo`/`systemctl` for serving, plus
`ssh` for `directory layout create`. No
Go is needed to run (binaries come from releases). Building and testing need Go 1.22+
(IntelliJ's copy: `~/go/go1.27.5/bin`); tests also use `shellcheck` in CI only.

## Invariants of the port

- Stale cleanup safety must not be weakened: a cached file is removed only when
  its original is verified missing; cleanup is skipped if any album failed and
  refused if the albums dir is empty/unreadable.
- Locks (`syscall.Flock` on `${TMPDIR:-/tmp}/photina-<kind>-<cksum>.lock`,
  `cache` keyed by THUMBNAILS_DIR, `gallery` by OUTPUT_DIR) are held until the
  command ends. `cksum` is POSIX cksum, reimplemented to keep lock and fragment
  marker names compatible.
- Sorting is byte-wise (C locale); output files are 0644.
- Gallery output was verified byte-identical to the Bash generator; keep the
  `FragmentVersion` rule below. The template map is read-only while goroutines
  render (guarded by `go test -race`).
- Never use shared mutable state between workers; each owns its album.

## Code conventions

- Stdlib only; no new modules without a strong reason.
- Behavior-focused tests next to the code, using `testutil.Capture` and
  `testutil.FakeTools` (stub `caddy`/`sudo` on PATH). Quality tools from
  `~/workspace` (`crapper`, `dryer`, `mutator`): keep CRAP under 10 per function
  where practical.
- After adding, removing or porting a feature, update this file and the matching
  docs page in the same change.

## Gallery page invariants

- The browser never re-sorts albums: generator order (`media.ChildAlbums`)
  is final; client code only groups and labels it.
- An opened album's panel is the *next sibling* of its tile, never a child of a
  `<details>` (Firefox grid quirk). Details in docs/gallery.md.
- Fragments hold hidden `.album-child` records with counts, not markup to
  display; bump `FragmentVersion` when that markup or the NanoGallery
  options change. `FragmentVersion` (src/internal/gallery) is 16 now; never lower it.
- On phones (up to 599px) an open album replaces the list (drill-down): CSS
  hides all but the innermost open panel, and a trail in the pinned bar
  (`body.deep`) goes up levels. The nested-panel DOM and hash routing are
  unchanged; do not add phone-only markup to fragments. Details in
  docs/gallery.md.
- Run NanoGallery with `locationHash:false`; the page owns the URL hash.
- UI text is localized (Bulgarian default, English) through the `STRINGS`
  dictionary in `src/templates/index.html.template`; add new user-visible text to
  both languages. Album names are never translated.
