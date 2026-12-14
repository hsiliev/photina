# Gallery generation

Gallery generator architecture, fragments, previews, and performance
notes. Part of the project notes in [AGENTS.md](../AGENTS.md).

## Performance notes (fork avoidance)

- `thumbnail_filter_pending` drops media whose thumbnail, viewer images, and
  required web video already exist before `xargs` starts workers, so unchanged
  files cost no bash process. `thumbnail_process_item` still re-checks.
- `gallery_preload_metadata` reads every metadata JSON of an album with one
  `jq` run per 500 files (`gallery_metadata_values_batch`, NUL-delimited
  records) and fills the metadata cache. `gallery_read_metadata` falls back to
  one `jq` per file only for files that were not preloaded. The jq field
  definitions are shared in `gallery_metadata_jq_values`.
- `gallery_preload_file_versions` caches thumbnail mtimes for an album with a
  single `find -printf`; `gallery_file_version_to` falls back to `stat`.
- Hot-path string helpers have forkless `*_to VARNAME value` variants
  (`gallery_js_escape_to`, `gallery_url_escape_path_to`,
  `gallery_thumbnail_url_to`); the printing versions wrap them. Do not use
  `$(...)` around these inside per-image loops. Avoid names `result`, `value`,
  `escaped`, `version` for variables passed as the target name.
- Templates are read once and cached in `gallery_template_cache`.
- Global caches use `declare -gA` so they stay global when the libraries are
  sourced inside a function (as the BATS `setup` does).
- Measured on 300 small photos: gallery generation 15.7s -> 1.3s, output
  byte-identical (besides the output directory name). Verify performance
  changes by diffing generated output against the previous version.

## Gallery generation architecture

- `lib/gallery/generate.sh` validates configuration, invokes the gallery
  generator, updates Caddy configuration, and reloads Caddy.
- `lib/gallery/generator.sh` builds the index, fragments, album URLs, preview
  URLs, and fragment reuse checks.
- `lib/gallery/albums.sh` renders album summaries and the current album's own
  media gallery.
- `lib/gallery/media.sh` renders the NanoGallery item JSON and caches metadata
  values during generation.
- `lib/gallery/core.sh` provides media discovery, URL escaping, metadata date
  lookup, and common helpers.

Index generation inserts the accumulated album JSON by concatenating the
template prefix and suffix around `__ALBUM_LIST__`. Do not use Bash pattern
replacement for this insertion: `&` in an album name has special replacement
semantics and can reinsert the marker into the generated index.

All album, media, and thumbnail URL path components must pass through
`gallery_url_escape_path`; this includes encoding ampersands as `%26` so nested
album preview URLs remain valid in HTML attributes, JavaScript, and Caddy
requests.

Caddy template markers are inserted by literal prefix/suffix concatenation.
This is required for guest album paths and other configured values containing
`&`, which must not cause a neighboring marker to be reinserted.

Each gallery generation removes stale `.html` fragments whose corresponding
album directory no longer exists, then removes empty fragment directories.
The index and current fragments are generated afterward.

Generated fragments are intentionally shallow: a fragment contains the
current album's own image gallery and one hidden record per immediate child
album. A record is `templates/gallery/album-child.html`:

```html
<div class="album-child" hidden data-url="…" data-thumb="…" data-albums="N" data-photos="M" data-title="…"></div>
```

`data-albums` is the child's visible sub-album count and `data-photos` its
direct media count (0 when its content is hidden from guests); both come from
`gallery_count_child_albums_to` / `gallery_count_media_to` in `core.sh`. The
whole fragment is wrapped in `album-start.html` / `album-end.html`
(`<div class="album-fragment">`). Child records load their own fragment only
when that album is opened, so opening a parent such as `SAP` or `Държави` never
loads all descendant image galleries. The index album list items carry the
same counts: `{"title","thumbnail","albums","photos","url"}` for albums with
media, `{"title","thumbnail","albums","photos":0,"children":[…]}` for parents
(each child entry has `title`, `thumbnail`, `albums`, `photos`, `url`).

## Browser page (welcome page and album panels)

`templates/index.html.template` renders the album list as a grid of cover
tiles (cyanotype palette; Literata and Onest from Google Fonts with system
fallbacks, like the existing NanoGallery CDN assets).

- **Full width.** The page fills the screen (no max-width). Side margins are
  `--edge` (`clamp(1rem, 2.5vw, 3rem)`) and the minimum tile width is `--tile`
  (`clamp(11rem, 9vw, 15rem)`; tiles inside a panel use 0.86 of it), so
  tiles grow a little on very wide screens instead of making rows of many tiny
  ones. Below 900px the page padding drops to 1rem.
- **Order is never changed on the client.** Tiles keep generator order; the
  letter strip only labels runs of equal first letters.
- **Search covers every depth.** Each index item carries `"paths"`: every
  visible descendant album path relative to it (`gallery_descendant_paths_json`,
  one `find` per top-level album, filtered by `gallery_album_is_visible` so the
  guest index never contains names guests may not see). Typing replaces the grid
  with a list of albums whose *own* name contains the text (case-insensitive),
  each with its parent path above it and the total as "N резултата". Clicking a
  result clears the search and opens that album through the normal `#/A/B/C`
  routing, however deep it is.
- **Panel under the row.** Clicking a tile opens that album as a full-row panel
  inserted as the tile's *next sibling* (`.tile.is-open` + `.panel`). The panel
  cannot live inside a `<details>`: Firefox wraps `<details>` content in an
  internal box, so children are not grid items. Opening never moves tiles
  before the opened one. One panel is open per grid; nested albums repeat the
  pattern recursively.
- **Panel header** (`.p-head`, sticky under the pinned bar, stacked by `--lvl`
  up to 2): cover, name, date, counts, Previous/Next (Newer/Older for dated
  sub-albums) that switch albums without closing, and Close. Clicking the
  cover or title area of the header also closes the panel (the buttons keep
  their own actions). Phones use the trail and a plain heading instead
  (see below).
- **Phones drill down (up to 599px).** An open album replaces the list; it
  does not nest inside it. The DOM is unchanged (nested panels as next
  siblings of their tiles), and CSS (`:has()`) hides everything except the
  innermost open panel: the tiles of a grid that holds an open panel, the
  parent panel's header and its own photos, and year sections without the open
  panel. `body.deep` (set by `showTrail` from the address bar) drops the `h1`
  and the search/letter/language controls from the pinned bar and shows a
  trail there: `‹` goes up one level and each earlier crumb goes to that
  level (all via `writePath`, so the phone's Back button also goes up). Crumb
  names use the date-stripped name. Albums inside an album are rows (4.5rem
  cover, name across the width, date and counts below, a `›`), year headings
  are sticky strips under the bar, and the panel header is a plain heading
  with the count and Previous/Next (Newer/Older); there is no Close button
  and tapping the header does nothing. The panel has no amber edge or
  padding, so photos run edge to edge (NanoGallery sizes its own thumbnails,
  so a few pixels may stay free on the right). The newly opened panel slides
  in (`.enter`, skipped for `prefers-reduced-motion`). The scroll position of
  a list is saved when an album opens and restored when going back. Top-level
  tiles stay two columns. Widths from 600px up keep the nested panels.
- **Sub-album grouping.** Sub-album titles are parsed client-side with the same
  rules as `gallery_find_child_albums` (first complete date; bare year; month
  1-12, day 1-31; dots also work as separators) to show a year heading per
  run. The tile date additionally reads, after the start date: `-26` (20-26),
  `,23,24` / `, 16 & 17` / `&14` (day lists), `-06.06` or `-09.01` (end as
  day.month or month.day, whichever falls after the start), `-10_03` and
  `-0503` (end as month and day), and an end day before the start day
  (`30-07`) runs into the next month; `2010-09`, `2014_05 - X` and `2017.2` show
  the month. These only affect the label: the generator's order uses the start
  date alone. Sub-albums are shown as a year heading per run, an `Undated`
  block last, or a flat grid when every dated name is a plain year. A name that does not start
  with a date but contains one (`Wien & Budapest 20.05.2005 - 25.05.2005`,
  `Trip 2019-07-04`; day/month/year or year-month-day) shows that date on its
  tile and sits in year sections placed after the generator-dated ones, in
  generator order. It is not re-sorted, and Newer/Older stays off for it.
  When more sub-albums have no date than have one (for example `Държави`:
  countries plus two trips), the level is a flat grid with no year headings and
  each dated tile shows its full date including the year; years are still
  grouped one level down. Grouping follows the
  generator's order; it never re-sorts.
- **Routing.** The open path is in the address bar as `#/Album/Sub-album`
  (`encodeURIComponent` per segment), so Back, reloads, and links work.
  `applyPath` opens one level at a time, waiting for each panel's content; a
  token discards stale runs. Escape closes the innermost panel unless the photo
  viewer (`.nGY2Viewer`) is open. NanoGallery is created with
  `locationHash:false` because it otherwise rewrites the hash.
- **Loading.** Fragments are fetched on open and cached per URL for the
  session (so Previous/Next is instant after the first visit); they are parsed
  with `<template>` and the gallery script is run with `Function()` only after
  the panel body is attached. A failed fetch shows "Unable to load this album."
- Panels, tiles and the gallery are built from DOM calls (`textContent`), never
  by concatenating album names into HTML.

Responsive options are documented at
https://nanogallery2.nanostudio.org/documentation.html#ngy2_gallery_thumbnails_resp.

## Language

The page is Bulgarian by default and can be switched to English with the
`БГ | EN` control at the right end of the pinned bar (amber = active,
`aria-pressed`). The choice is stored in `localStorage` (`photina-language`,
only `en` is stored as non-default) and sets `<html lang>` and the page title;
there is no browser-language detection. All strings live in the `STRINGS`
dictionary in `templates/index.html.template`: page text, Bulgarian plural
forms (1 албум / 2 албума, 1 снимка / 5 снимки), short month names for tile
dates, and the photo viewer's info labels (Camera, Lens, Flash, Focal length,
Aperture, Exposure, ISO, Date, Location). Album names come from folder names
and are never translated. Switching rebuilds the page text and reopens the
open albums from the address bar (cached fragments, scroll position restored);
generated fragments do not change. The fragments' viewer script calls
`window.photinaViewerLabel(label)`, defined by the page, and falls back to the
English label if it is missing. NanoGallery's own button tooltips are not
translated. To add a language, add an entry to `STRINGS` and a button to the
switcher.

## Progressive publication

`generate_gallery()` writes a valid empty index skeleton before scanning all
albums. It atomically rewrites `index.html` after each top-level album is
prepared. Parent album entries are published before their descendant fragments
finish, so an already configured Caddy can serve the partial gallery during a
long run. Individual fragments are written to temporary files and moved into
place atomically.

Because parent entries can appear before child fragments finish, a newly
published child link may briefly return 404 until that fragment is generated.

## Fragment invalidation

Each fragment begins with internal comments like:

```html
<!-- photina-fragment-version: 16 -->
<!-- photina-media-manifest: CHECKSUM:SIZE -->
<!-- photina-children: CHECKSUM:SIZE -->
```

`gallery_fragment_version` in `lib/gallery/generator.sh` must be incremented
when fragment structure, lazy-loading markup, or viewer image URLs change. Never
lower it: fragments from an older version would look current (version 12
fragments referenced the removed `_medium.webp`, breaking the viewer; the
version is now 16). Fragments are reused
only when the version matches, the manifest checksum matches the current
`md5sums.txt`, and the `photina-children` checksum (of the visible immediate
child album names plus their album and photo counts,
`gallery_children_signature`) matches. The last check exists because a
fragment embeds its child records: a new sub-album, or a photo added to a
child, under an album whose own media did not change (e.g.
`Семейство/Мая/45. ...`) was otherwise missing or stale in the reused parent
fragment. It costs a small `find` per child on every run. Run `update-thumbnails.sh` first so the manifest and metadata
are current.

The manifest marker is an internal HTML comment; it does not change metadata,
thumbnail, or generated NanoGallery item formats.

## Album previews

An explicit `album.jpg` directly inside an album has priority when the album's
content is allowed. If it is absent or the album's content is not permitted (such
as in guest mode when only sub-albums are granted), preview resolution recurses
through visible child albums in sorted order to pick the first accessible child
preview. `cover.jpg` is not special. Preview URLs point to generated thumbnail
files and may initially have a zero timestamp if thumbnail generation has not
completed yet.

## Performance considerations

Gallery generation is mostly filesystem and shell/process overhead. Thumbnail
generation is separate and is CPU-intensive due to ImageMagick/FFmpeg.

Thumbnail updates collect one sorted NUL-delimited media list per album and
reuse it for thumbnail generation, metadata extraction, checksum handling, and
missing-thumbnail checks. Media whose thumbnail and viewer images all exist are skipped, and
metadata extraction is limited to files without an existing metadata record.

Current gallery-generation optimizations include:

- Shallow fragments and browser-side child loading.
- Metadata parsed once per image during a generation pass and reused for date
  sorting and EXIF rendering.
- Per-fragment `md5sums.txt` manifest checks instead of a per-image fingerprint
  scan.
- Atomic progressive index and fragment publication.
- Parallel nested fragment generation, capped at `min(5, available CPU cores)`.
- Deterministic path-derived gallery IDs so parallel workers cannot collide.
- Unchanged album fragments are reused when their version and media manifest
  markers still match.

Do not change metadata or thumbnail formats when optimizing gallery generation.
Sibling albums are ordered alphabetically by their complete names. Names that
begin with a year/date pattern such as `2007_03_17 - Album`,
`2007_06_22,23,24 - Team building`, `2026-08-01 - Trip`, or `2024` are
grouped as date-based albums and sorted newest first. The first complete date
is used for ranges and comma-separated day lists;
ordinary names are sorted ascending. Top-level album ordering remains
deterministic. Parent entries are published
before their descendant fragments; an album with both direct images and child
albums publishes after its own fragment is ready, then generates child
fragments.

Progress output uses one newline-terminated message per fragment. Do not add
per-image dots because parallel workers would garble the output. The separate
`check-missing-thumbnails.sh` command prints `Checking for missing thumbnails
...` before listing any missing outputs.
Reused gallery fragments do not print an additional `skipped` line.
