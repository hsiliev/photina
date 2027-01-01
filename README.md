# Photina

Photina creates a browsable photo and video gallery from folders of media.
Albums can contain nested albums.

Directory-first, [nanogallery](https://nanogallery2.nanostudio.org/) based, static-site generator. Supports images, videos, EXIF metadata, album sharing.

Photina can be co-hosted with other projects like [Hermes](https://github.com/hsiliev/hermes), or run independently.

## Install

Clone the repository and use it directly. The compiled Linux binaries
(`photina-linux-amd64` for x86_64, `photina-linux-arm64` for aarch64) are not
in git: `scripts/update.sh` downloads the one for the machine from the latest GitHub
release and verifies its SHA-256 checksum. If the checked-out sources are not
that release (a branch, or an older tag), it warns that the sources and the
binary do not match. The `photina` launcher in the repository root
runs it; no Go is needed. The binary reads its page templates from
`src/templates` and `src/assets` in the clone, so keep it in the repository
root.

```bash
git clone https://github.com/hsiliev/photina.git
cd photina
./scripts/install.sh     # Ubuntu: dependencies, Caddy, default configuration
./scripts/update.sh      # downloads the binary, links photina into /usr/local/bin, refreshes Caddy
```

Photina uses ImageMagick, `exiftool`, `ffmpeg` and `ffmpegthumbnailer`
(installed by `install.sh`), and Caddy for serving. Each `v*` tag release has
`photina-linux-amd64`, `photina-linux-arm64` and `SHA256SUMS`.

To build from source instead (Go 1.22+), run `./build.sh` (writes both
binaries to the repository root, git-ignored); `go test ./...` runs the tests.
See `docs/validation.md`.

## Configure

`install.sh` creates `/etc/photina/photina.conf` from
`src/templates/photina.conf.template` if that file does not already exist. Edit
`/etc/photina/photina.conf` and set the
folders, Caddy address, and passwords. The example configuration uses:

```bash
ALBUMS_DIR=/mnt/gallery/albums
OUTPUT_DIR=/mnt/gallery/dist
THUMBNAILS_DIR=/mnt/gallery/thumbnails
METADATA_DIR=/mnt/gallery/metadata
MEDIUM_SIZE=1600
```

Image and video extensions can also be adjusted in
`/etc/photina/photina.conf`. `HOST` and `PORT` default to `localhost` and `443`;
set them in the configuration to override those defaults.

Keep the passwords in `/etc/photina/photina.conf` private (mode 600; Photina
warns otherwise). The file uses Bash-style `KEY=value` lines and arrays but is
only parsed, never executed: `$(...)` and backticks are rejected.

To limit guest access, add album paths to `GUEST_ALBUMS`. Nested album paths
are supported, for example:

```bash
GUEST_ALBUMS=(
  "Greece/2026-08-01 - Σπήλαιο Πετραλώνων"
)
```

## Admin and guest galleries

Photina generates two independent gallery outputs:

- Admin: `OUTPUT_DIR/admin`, available at `/admin/`
- Guest: `OUTPUT_DIR/guest`, available at `/guest/`

Opening the site root redirects an authenticated admin to `/admin/` and an
authenticated guest to `/guest/`. Guests only see the albums listed in
`GUEST_ALBUMS` in `/etc/photina/photina.conf`; nested paths are supported:

```bash
GUEST_ALBUMS=(
  "Greece/Θεσσαλονίκη"
  "Sadovetz"
)
```

Regenerate one output independently when needed:

```bash
photina gallery update admin
photina gallery update guest
```

The gallery generators reuse existing gallery fragments when their generated
metadata is present, and recreate fragments whose metadata is missing.
They publish a valid index skeleton before scanning albums and update it after
each top-level album, so an already configured Caddy can serve the gallery
while generation continues.

Thumbnail updates can be interrupted and resumed. Existing thumbnails are
reused, obsolete thumbnails are removed, and new thumbnails are generated in
parallel.

Besides the gallery thumbnail (`<name>.webp`), each image gets one viewer
image per screen size, chosen by the browser from the viewport width when an
album opens: `<name>_xs.webp` (800px wide, viewports under 480px),
`_sm.webp` (1280px, under 992px), `_me.webp` (`MEDIUM_SIZE`, default 1600px,
under 1200px), and `_la.webp` (2400px, under 1800px). Wider screens use the
original file when it is a format every browser can show (JPEG, PNG, GIF,
WebP, AVIF, BMP); otherwise (TIFF, HEIC, ...) a full-size `_xl.webp` is
generated. Downloads always give the original. Videos only get a thumbnail
and a `_me.webp` frame. Existing photos get the new sizes on the next update.

To see how much disk space each kind of generated image uses, run:

```bash
photina thumbnails disk-usage
```

It prints the file count and disk usage for the grid thumbnails, each viewer
size (`xs`, `sm`, `me`, `la`, `xl`), and web videos, plus a total. Add
`--list` to list every file with its size first.

## Update the gallery

When media is added or removed, update the caches and both galleries with a
single command:

```bash
photina update
```

It runs these four steps in order and stops at the first failure:

```bash
photina thumbnails update
photina metadata update
photina gallery update admin
photina gallery update guest
```

To run one of those steps on its own, use it directly. To generate only one
gallery, use:

```bash
photina gallery update admin
photina gallery update guest
```

To pull the latest Photina changes and update only the managed Caddy
configuration, without regenerating gallery output:

```bash
./scripts/update.sh              # git pull, download the binary, link photina, refresh Caddy
./scripts/update.sh --no-pull    # skip the pull
photina caddy update             # only refresh and reload Caddy
```

## Recreate generated data

Check `/etc/photina/photina.conf` before deleting anything and make sure the configured
paths contain generated data only.

To recreate all thumbnails and metadata, delete both caches before updating:

```bash
photina thumbnails delete all
photina metadata delete all
photina thumbnails update
photina metadata update
```

To recreate one album, delete its generated data instead:

```bash
photina thumbnails delete ALBUM_NAME
photina metadata delete ALBUM_NAME
photina thumbnails update
photina metadata update
```

To recreate only one gallery:

```bash
photina gallery delete admin
photina gallery update admin

photina gallery delete guest
photina gallery update guest
```

## Duplicate management

`photina metadata update` creates an `md5sums.txt` manifest for each album under the
configured metadata directory. The manifests contain checksums for the
album's images and videos, using paths relative to that album.

To check all manifests for duplicate files, run:

```bash
photina images duplicates check
```

The command exits with status 1 when duplicates are found.

To replace duplicate media with hard links to the first file and link their
generated thumbnails, viewer images, and metadata, run:

```bash
photina images duplicates eliminate
```

The source and destination paths must be on the same filesystem.

## Organizing images

To organize images in an album into year directories using their EXIF dates,
run:

```bash
photina images split-by-year /mnt/gallery/album/Flowers
```

The command reads `DateTimeOriginal` first, then creation-date EXIF tags. It
processes images directly inside the supplied directory, leaves images without
a usable year in place, and overwrites same-named files already in a year
directory.

## Stale cache cleanup

`photina thumbnails update` and `photina metadata update` remove cache
files that no longer match an album. A cache file is removed only after
checking that its original file (for example `IMG_1.JPG` for
`IMG_1.JPG.webp`) is really missing, so an incomplete listing of a network
mount cannot delete the cache of existing photos. Cleanup is skipped when an
album failed to scan or the albums directory is empty.

## Fixing names for SMB shares

To strip trailing spaces and dots from file and directory names below a
directory and list names SMB cannot store, run:

```bash
photina images fix-names --dry-run /mnt/gallery/albums   # preview
photina images fix-names /mnt/gallery/albums
```

Nothing is overwritten: names that would collide with an existing entry, or
that consist only of spaces and dots, are reported and skipped. Names with
characters SMB cannot hold (`\ : * ? " < > |` and control characters) are
listed as `forbidden` but not renamed. The exit status is 1 if anything was
skipped, forbidden or mangled. A name the server cannot represent (for
example one ending in a space) appears on an SMB mount only as an unopenable
alias such as `2KT24Y~W`. The command lists these as `mangled`, but the real
name is invisible through that mount: run `photina images fix-names` against an FTP/SFTP
view of the same directory, or on the server's own filesystem, to rename
them. Run `photina thumbnails update` afterwards so renamed media get new
thumbnails.

## Gallery behaviour

The gallery is in Bulgarian by default; the `БГ | EN` switch in the top bar
changes the interface language and is remembered in the browser. It starts
with a grid of album covers. Select a cover to open that
album as a panel under its row; nested folders appear as covers inside the
panel (grouped by year when their names start with a date). Previous and Next
in the panel header move between neighbouring albums, the address bar follows
the open album so Back and shared links work, and the pinned search box and
letter strip make large libraries easy to scan.
Images within an album are sorted from oldest to newest using their
`DateTimeOriginal` EXIF value. Images without a usable date appear last.

Album fragments are fetched only when an album is opened. Gallery sections
also use browser content virtualization and lazy thumbnail loading so closed
or off-screen sections do not need to be rendered immediately.

Caddy compresses gallery responses with Zstandard or gzip. Gallery HTML is
always revalidated, while thumbnails and static assets use long-lived caching.
Thumbnail URLs include a file timestamp query parameter so regenerated
thumbnails receive a new cache key safely.

### Album thumbnails

To choose an album preview, place an image named `album.jpg` directly in that
album’s folder. It is converted to a thumbnail and used as the album preview.
When no `album.jpg` exists, the first available image is used as a fallback.
