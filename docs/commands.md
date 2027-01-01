# Commands and locking

Reference for every user-facing command and the lock protocol. Part of
the project notes in [AGENTS.md](../AGENTS.md); keep both in sync.

## The `photina` command

`photina` is one static Go binary per architecture (`src/main.go`, stdlib
only). The repository root holds the compiled `photina-linux-amd64` and
`photina-linux-arm64` (git-ignored; downloaded by `scripts/update.sh` or built
by `./build.sh`) and the `./photina` launcher script, which runs the one matching
`uname -m` (x86_64 or aarch64). The launcher is deliberately thin: it
only picks the binary and, when none exists, tells you to run
`scripts/update.sh`. The checksum is verified once, when `update.sh` downloads
the binary. CI builds both and attaches them with `SHA256SUMS` to a GitHub release on
`v*` tags. `scripts/update.sh` links `./photina` into
`/usr/local/bin`. `src/main.go` reads `src/templates/` and `src/assets/` from disk (next to the binary after resolving symlinks, or `PHOTINA_SRC`) and hands them to
`src/internal/cli`, which dispatches the commands. Path traversal, parallel
workers, MD5/cksum, JSON and locking are Go; only ImageMagick (`magick` or
`convert`), `ffmpeg`, `ffmpegthumbnailer`, `exiftool`, `caddy` (password
hashing) and `sudo`/`systemctl` (Caddy reload) run as external programs.
`scripts/install.sh`, `scripts/update.sh`, `build.sh` and the `photina` launcher are the only shell scripts.

```text
photina update
photina thumbnails update
photina thumbnails delete ALBUM | all
photina thumbnails delete [-n|--dry-run] --size SIZE[,SIZE...]   (xs sm me la xl)
photina metadata update
photina metadata delete ALBUM | all
photina thumbnails check
photina thumbnails disk-usage [-l|--list]
photina gallery update admin|guest
photina gallery delete admin|guest
photina caddy update
photina images duplicates check | eliminate
photina images fix-names [-n|--dry-run] [-l|--max-length N] [DIRECTORY]
photina images split-by-year DIRECTORY
photina directory layout create HOST [DESTINATION]
photina directory layout cleanup [DIRECTORY]
photina completion [bash|zsh]
```

- Bad usage exits 2 with a usage message; other failures exit 1.
- `thumbnails delete` removes one album's thumbnails, or all of them (`all` is
  reserved, so an album literally named `all` cannot be deleted this way), or
  with `--size` only the chosen variants (`--size` cannot be combined with an
  album; `--dry-run` lists without deleting). `metadata delete` does the same
  for metadata. Both use `cache.DeleteTree`, which rejects `..` traversal and
  never touches the other cache.
- `photina completion` prints how to enable tab completion; with `bash` or
  `zsh` it prints the script, which starts with comments saying how to enable it
  (`src/internal/cli/completion.go`; keep its word
  lists in sync with the commands above, `cli_test.go` drives it).
- `photina caddy update` renders the managed Caddy block (`src/internal/caddy`)
  and reloads Caddy.
- Configuration is parsed, never executed (`src/internal/config`): Bash-style
  `KEY=value`, quotes, arrays `(a "b c")`, comments, `$VAR` and
  `${VAR:-default}`. Command substitution (`$(...)`, backticks) is rejected
  with the line number.

## Main commands

- `photina update` runs the full refresh in one process: `thumbnails update`,
  `metadata update`, `gallery update admin`, then `gallery update guest`, in
  that order, announcing each step with a `==> photina <step>` line and
  stopping at the first failure (its exit status). It takes no arguments (extra
  arguments exit 2). Each step takes its own locks, but the cache lock
  (thumbnails, metadata) and the gallery lock (both galleries) are each acquired
  once and held for the whole run: `lock.Acquire` is a no-op for a lock the
  process already holds (see "Locking"), so the steps do not block each other.
- `photina thumbnails update` generates/reuses thumbnails, viewer images (see
  "Viewer image variants") and web video previews, and removes stale
  thumbnail files and empty thumbnail directories for deleted albums.
  `photina metadata update` does the same for the EXIF metadata (`.json`)
  and `md5sums.txt` manifests under `METADATA_DIR`
  (`src/internal/metadata`); it needs only `exiftool` and shares the cache
  lock. JSON records are parsed in Go and MD5s are computed in parallel
  goroutines (the manifest format is unchanged, `md5sum`-compatible). The two commands are
  independent but gallery generation needs both: run `thumbnails update`,
  `metadata update`, then `gallery update`. Both walk albums with `src/internal/scan` and skip their cleanup when any album failed.
  Before processing it warns (does not fail) when the `nls_utf8` kernel module
  is neither loaded, built in, nor loadable via `modprobe -n`. CIFS mounts
  with `iocharset=utf8` (as on the production Storage Box mount) fail to
  mount without it, and vfat/exfat/ntfs need it for non-ASCII names.
  `thumbs.Maker.Make` never feeds unreadable media to ImageMagick or `mv`: a
  video frame comes from `ffmpegthumbnailer`, falling back to `ffmpeg`; if
  no non-empty frame or any missing/empty thumbnail or viewer image, it prints a
  `skipping unreadable ...` warning, removes temp files and returns 0 so the
  batch continues (the file stays pending and is retried next run). A failed
  web-video conversion only warns; thumbnails are still published. Albums are processed by a pool of workers (one per core).
  Stale cleanup is automatic but never trusts the album scan alone, because
  a flaky CIFS mount once returned incomplete listings and a run deleted a
  large part of the cache. A thumbnail not in the scanned set is removed only
  when its original is verified missing on disk: `cache.OriginalRelative`
  strips `.web.mp4`, `_me|_xs|_sm|_la|_xl.webp`, or `.webp`
  (thumbnails are named
  `<original name>.webp`, e.g. `IMG_1.JPG.webp`; originals are rarely `.webp`
  themselves, though `pic.webp` -> `pic.webp.webp` also works). If the
  original exists, the file is kept and counted in a "Kept N ..." line.
  The stale-cleanup phase messages ("Checking for stale ...", "Removing ...",
  "Kept ...") are printed at the first level (no tab indent), unlike the
  per-album lines, which are indented under "Scanning album:".
  Metadata `.json` files get the same check. Cleanup is skipped entirely when
  any album failed to scan or update (the skip message lists each failed
  album with the failed stage as the reason: thumbnail generation, EXIF
  metadata extraction, or md5 checksums, collected by `src/internal/scan`; details are in the warnings above it), and refused when the albums directory is empty
  (`cache.AlbumsPopulated`, e.g. an unmounted share). There is no
  override flag and no percentage limit. Do not remove these checks.
- `photina thumbnails check` independently checks and lists missing
  thumbnail, viewer-image, and web-video outputs. It exits with status 1 if any are
  missing; it does not modify the thumbnail tree. It prints "Scanning album:
  NAME" for each album as it goes (missing files are listed indented under
  their album) and ends with "Checked N expected file(s) in M album(s)" and the
  number of missing files.
- `photina thumbnails disk-usage [-l|--list]` is read-only and reports the disk usage of
  `THUMBNAILS_DIR` grouped by output kind: `thumbnail` (plain `<name>.webp`),
  `xs`, `sm`, `me`, `la`, `xl`, `video` (`.web.mp4`), and `other` (shown only
  when present, e.g. temporary files from an interrupted update), plus a
  total. Grouping is by file name (`thumbs.Group`, same suffix rules as
  `cache.OriginalRelative`). One walk; only inodes with more than one link are
  remembered, so memory stays small. Usage is allocated blocks like `du`,
  formatted `du -h` style by `thumbs.Human`; hard-linked files (`photina images duplicates eliminate`) are counted once in
  the usage but each path in the file count, with a note.
  It prints "Calculating disk usage of thumbnails in ..." first and nothing more
  until the scan ends, then the table. `--list` also prints every file with its group and
  size while scanning; it does not modify anything and takes no lock.
- Stale-file cleanup has no command of its own: `thumbnails update` and
  `metadata update` run it for their tree. Cleanup output says
  whether a stale file belongs to a missing album or a missing original; it
  compares every file under the cache, regardless of extension. Expected
  paths come from `media.ExpectedFiles` and `thumbs.ExpectedFor`.
- `photina gallery update admin` generates the admin gallery.
- `photina gallery update guest` generates the guest gallery using `GUEST_ALBUMS`.
- `photina gallery delete admin` and `photina gallery delete guest` delete only the
  corresponding generated output directory.
- `photina thumbnails delete all|ALBUM` deletes the thumbnail cache (or one
  album's thumbnails); `photina metadata delete all|ALBUM` does the same for
  metadata. Both use `cache.DeleteTree` and never touch the other cache.
- `./scripts/install.sh` installs the dependencies and the Caddy
  package repository on Ubuntu only, and installs the default
  `/etc/photina/photina.conf` (mode 600) if none exists.
  On `-generic` kernels it also installs `linux-image-generic`, which depends
  on `linux-modules-extra-<version>`, so every kernel upgrade keeps the
  `nls_utf8` module (the minimal `linux-image-virtual` does not). It then
  tries `modprobe nls_utf8`; if that fails (typically because a newer kernel
  was just installed) it stops with an error asking for a reboot and a rerun,
  before Caddy and the config are installed.
  It finally appends `set -g mouse on` to `~/.tmux.conf` (created if missing)
  unless a `set -g mouse on` line already exists, so reruns stay idempotent.
- `./scripts/update.sh [--no-pull]` first updates the repository like the sibling
  Hermes and Ilios updaters (`git fetch --all --prune --tags --force`,
  `git pull --ff-only`,
  else `git pull --rebase`; then it re-runs itself with `--no-pull` because
  the pull may have replaced the script), then downloads the binary for this machine from the **latest** GitHub
  release (the tag comes from the `/releases/latest` redirect), verifies its
  SHA-256 against `SHA256SUMS`, and warns "the sources and the binary do not
  match" when the checkout is not exactly that tag. `--tags --force` on the
  fetch is deliberate: a release tag may be moved to a newer commit, and git
  never updates an existing local tag without `--force`, which would otherwise
  leave the exact-match check reporting a stale tag and warning spuriously. Warnings go to stderr
  through a `warn` helper that colors them red on a terminal and stays plain
  when stderr is redirected or piped. `PHOTINA_REPO` and
  `PHOTINA_RELEASE_URL` override the source; an existing binary is kept if the
  download fails. It links `./photina` into `${PHOTINA_BIN_DIR:-/usr/local/bin}` and runs `photina caddy update`, which regenerates Photina's managed Caddy block (from
  `src/templates/Caddyfile.template`, `src/internal/caddy`) and reloads Caddy
  without regenerating galleries. Gallery generation also does this.
- `photina images duplicates check` reads all `METADATA_DIR/**/md5sums.txt` manifests
  and lists files sharing an MD5; exits 1 if duplicates exist. It never
  modifies files.
- `photina images duplicates eliminate` finds the same duplicates and replaces the
  duplicate files' generated thumbnails, viewer images (`_me` always; `_xs`,
  `_sm`, `_la`, `_xl` when the first copy has them), and metadata with
  hard links to the first copy's; the album sources are not changed.
- `photina images split-by-year DIRECTORY` moves images directly inside DIRECTORY into
  `YYYY` subdirectories using EXIF `DateTimeOriginal`, `CreateDate`, or
  `CreationDate`; images without a usable date stay in place with a warning.
  It requires only `exiftool`, not the Photina config; EXIF lookups run in
  parallel. Only all-lowercase or all-uppercase extensions match. It uses
  `os.Rename`, so an existing file of the same name in the year directory is
  overwritten.
- `photina images fix-names [-n|--dry-run] [DIRECTORY]` makes names SMB-safe. It renames
  files and directories below DIRECTORY whose names end with spaces or dots,
  deepest entries first (post-order walk) so parent renames never invalidate
  pending paths. DIRECTORY itself is not renamed. When DIRECTORY is omitted it
  defaults to `ALBUMS_DIR` from the configuration (the only case in which this
  command reads the config); an explicit DIRECTORY needs no config. Names that would become
  empty or collide with an existing entry are skipped with a warning. It also
  reports (never renames) names containing characters SMB cannot store:
  `\ : * ? " < > |`, control characters, and the private-use characters
  U+F020-U+F029 (UTF-8 `EF 80 A0-A9`) that Linux CIFS with `mapposix` shows in
  their place. One traversal classifies every name (`src/internal/images/fixnames.go`). Names are checked after trimming. It first deletes empty (0 byte) regular files
  (symlinks are never touched; `--dry-run` only reports them; a separate
  pass runs before the rename scan and does not affect
  the exit status). Test fixtures must therefore have content. It also
  shortens names longer than
  `--max-length N` characters (default 100, minimum 8) by replacing the middle
  of the stem with `…` (U+2026); a short file extension is kept (not for
  directories) and the result stays within 255 bytes (`shortenName`); lengths
  count characters (runes). Shortened-name
  collisions are skipped like other collisions. Exit status is 1 when
  anything was skipped or forbidden. It never overwrites, and reads the
  configuration only to resolve the default DIRECTORY. Names the SMB server cannot represent (trailing space or
  dot, illegal characters) are exposed by a CIFS mount only as Samba-mangled
  aliases such as `2KT24Y~W`, which cannot be opened; the real name never
  reaches the client, so it cannot be shown or renamed through that mount.
  The script reports such entries as `mangled:` (pattern
  `XXXXXX~Y[.ext]` with `[A-Z0-9]`, and only if the path is not accessible, so
  a legitimate lookalike is not flagged) and exits 1. To actually rename
  them, run the script against an FTP/SFTP view (for example the gvfs mount
  of the Storage Box) or the server's own filesystem, where the real names
  are visible. Rerun `photina thumbnails update` afterwards, since renamed media
  get new thumbnails and the old ones become stale.

- `photina directory layout create HOST [DESTINATION]` mirrors a remote
  Photina server's album directory structure as empty directories, so a local
  tree matches the server's albums. HOST is an ssh destination in `user@host`
  form, carrying both the user and the address (for example
  `root@198.51.100.10`), or just a name the user's ssh config resolves; it is
  passed to `ssh` unchanged, so the server address stays out of this repository.
  `ssh` is run interactively with the user's
  terminal attached, so it can prompt for the user and password (or a host key)
  when needed, and only its standard output is captured. The two remote
  commands (`cat`, then `find`) share **one** ssh connection through
  connection multiplexing (`ControlMaster=auto`, `ControlPath` under
  `$TMPDIR`, `ControlPersist=30`), so the user authenticates at most once; the
  connection is torn down with `ssh -O exit` when the command ends
  (`src/internal/directory`, `sshSession`). photina reads HOST's configuration
  (`/etc/photina/photina.conf`) with `cat` and parses it with
  `src/internal/config` (the one config parser, never executing it or
  re-parsing it in a shell) to learn `ALBUMS_DIR` (falling back to the template
  default), then runs `find . -type d` under that directory and recreates every
  directory below DESTINATION (default: the current directory). Existing
  directories are left untouched and no files are copied. It needs the `ssh`
  client locally. A directory whose name **is or begins with** a four-digit
  year (for example `2018` or `2018_08_14-25 - Елена, Соколски манастир, Шипка`)
  is recreated only when that year is at most one year back (the current year
  or the previous one; future years are kept as well); older year directories,
  and their whole subtree, are skipped. Directories that do not start with a
  year are always recreated. The leading year must be the whole name or be
  followed by a non-digit, so `12345` is not treated as a year. The check looks
  at every path component (`recentYears`/`hasOldYear`/`dirYear` in
  `src/internal/directory`, against the local clock's year), so a year folder
  nested anywhere is filtered the same way.
- `photina directory layout cleanup [DIRECTORY]` removes empty directories
  under DIRECTORY (default: the current directory), deepest first. It only
  removes real directories once they are empty (`os.Remove` fails on a
  non-empty directory, which is the safety guard); files and symbolic links are
  never touched, and DIRECTORY itself is kept even when it ends up empty. It
  pairs with `create`: mirror the layout, drop media into the folders you need,
  then clean up the folders you never filled.

The normal update sequence is:

```bash
photina thumbnails update
photina metadata update
photina gallery update admin
photina gallery update guest
```

Run `photina thumbnails update` before gallery generation. Gallery regeneration uses
the per-album `METADATA_DIR/<album>/md5sums.txt` manifest to detect added,
removed, or changed media.

## Locking

`lock.Acquire(kind, target)` (`src/internal/lock`) takes a non-blocking
`flock` held until the command ends (`lock.ReleaseAll`) and writes the holder's PID and
script name into the lock file. Re-acquiring a lock the same process already
holds is a no-op (it returns without opening a second descriptor), so a single
command may run several steps that share a lock — `photina update` holds the
`cache` lock across its thumbnails and metadata steps and the `gallery` lock
across both gallery steps. Two kinds exist:

- `cache` (keyed by `THUMBNAILS_DIR`): `photina thumbnails update`,
  `photina metadata update`, `photina thumbnails delete`, `photina metadata delete`
  so they never run concurrently on the same cache (two `photina thumbnails update`
  runs were once seen at the same time on the server).
- `gallery` (keyed by `OUTPUT_DIR`): `gallery update`, `gallery delete` and
  `caddy update`, so admin, guest and the shared Caddyfile are serialized.

`photina update` takes both (the `cache` lock for its thumbnails and metadata
steps, the `gallery` lock for its gallery steps) and holds each for the whole
run.

Lock files are `${TMPDIR:-/tmp}/photina-<kind>-<cksum of the directory>.lock` (POSIX `cksum` in `src/internal/cksum`),
outside the protected directories so cleanup and deletion never see them.
Uses `syscall.Flock`. A second job prints a warning with the lock
file path and holder, and the command `rm -- '<lock file>'` to override it
manually when no job is really running, then exits with `another Photina job
is already using the <kind> ...`. flock locks vanish when the holder exits, so
a leftover file never blocks by itself; deleting the file while a job runs
lets a second job start. Tests set `TMPDIR` to keep locks isolated.
