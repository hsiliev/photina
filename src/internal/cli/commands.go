package cli

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hsiliev/photina/src/internal/cache"
	"github.com/hsiliev/photina/src/internal/caddy"
	"github.com/hsiliev/photina/src/internal/config"
	"github.com/hsiliev/photina/src/internal/directory"
	"github.com/hsiliev/photina/src/internal/gallery"
	"github.com/hsiliev/photina/src/internal/images"
	"github.com/hsiliev/photina/src/internal/lock"
	"github.com/hsiliev/photina/src/internal/media"
	"github.com/hsiliev/photina/src/internal/metadata"
	"github.com/hsiliev/photina/src/internal/thumbs"
	"github.com/hsiliev/photina/src/internal/ui"
)

// realpathM resolves symbolic links in the existing part of the path and
// cleans the rest, like realpath -m.
func realpathM(p string) string {
	p = abs(p)
	rest := ""
	for cur := p; ; cur = filepath.Dir(cur) {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(resolved, rest)
		}
		if cur == "/" || cur == "." {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}

func requireTool(name, why string) error {
	if _, err := exec.LookPath(name); err != nil {
		return ui.Errorf("%s", why)
	}
	return nil
}

func noArgs(rest []string, usage string) error {
	if len(rest) != 0 {
		return usageError("usage: " + usage + "\n")
	}
	return nil
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func library(c *config.Config) media.Library {
	return media.NewLibrary(c.ImageExtensions(), c.VideoExtensions())
}

// ---- thumbnails ----

func thumbnailsUpdate(rest []string) error {
	if err := noArgs(rest, "photina thumbnails update"); err != nil {
		return err
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	if err := c.Require("ALBUMS_DIR", "THUMBNAILS_DIR"); err != nil {
		return err
	}
	thumbSize, err := c.PositiveInt("THUMBNAIL_SIZE", 250)
	if err != nil {
		return err
	}
	meSize, err := c.PositiveInt("MEDIUM_SIZE", 1600)
	if err != nil {
		return err
	}
	mode, err := c.DisplayMode()
	if err != nil {
		return err
	}
	albums := realpathM(c.Get("ALBUMS_DIR", ""))
	thumbsDir := realpathM(c.Get("THUMBNAILS_DIR", ""))
	output := realpathM(c.Get("OUTPUT_DIR", config.DefaultOutput))
	if !isDir(albums) {
		return ui.Errorf("albums directory does not exist: %s", albums)
	}
	for _, t := range [][2]string{
		{"ffmpegthumbnailer", "ffmpegthumbnailer is required"},
		{"ffmpeg", "ffmpeg is required to create browser-compatible videos"},
		{"sudo", "sudo is required to check Caddy access"},
	} {
		if err := requireTool(t[0], t[1]); err != nil {
			return err
		}
	}
	if err := lock.Acquire(lock.Cache, thumbsDir); err != nil {
		return err
	}
	thumbs.CheckUTF8Support()
	thumbs.CheckCaddyAccess(albums, thumbsDir, output)
	return thumbs.Update(thumbs.Options{
		Lib: library(c), AlbumsDir: albums, ThumbsDir: thumbsDir,
		ThumbSize: thumbSize, MeSize: meSize, DisplayMode: mode,
	})
}

func thumbnailsCheck(rest []string) error {
	if err := noArgs(rest, "photina thumbnails check"); err != nil {
		return err
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	if err := c.Require("ALBUMS_DIR", "THUMBNAILS_DIR"); err != nil {
		return err
	}
	albums, thumbsDir := realpathM(c.Get("ALBUMS_DIR", "")), realpathM(c.Get("THUMBNAILS_DIR", ""))
	if !isDir(albums) {
		return ui.Errorf("albums directory does not exist: %s", albums)
	}
	return thumbs.Check(library(c), albums, thumbsDir)
}

func thumbnailsDiskUsage(rest []string) error {
	list := false
	switch {
	case len(rest) == 0:
	case len(rest) == 1 && (rest[0] == "-l" || rest[0] == "--list"):
		list = true
	case len(rest) == 1 && (rest[0] == "-h" || rest[0] == "--help"):
		ui.Printf("usage: photina thumbnails disk-usage [-l|--list]\n")
		return nil
	default:
		return usageError("usage: photina thumbnails disk-usage [-l|--list]\n")
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	if err := c.Require("THUMBNAILS_DIR"); err != nil {
		return err
	}
	dir := realpathM(c.Get("THUMBNAILS_DIR", ""))
	if !isDir(dir) {
		return ui.Errorf("thumbnails directory does not exist: %s", dir)
	}
	return thumbs.DiskUsage(dir, list)
}

const thumbnailsDeleteUsage = `Usage: photina thumbnails delete ALBUM
       photina thumbnails delete all
       photina thumbnails delete [-n|--dry-run] --size SIZE[,SIZE...]

ALBUM   delete one album's thumbnails (a path below the albums directory, for
        example "2020/Trip").
all     delete the whole thumbnail cache. Metadata is separate:
        see "photina metadata delete".
--size  delete only the viewer images of the given sizes (xs sm me la xl;
        repeat the option or separate sizes with commas) in every album. Grid
        thumbnails, web videos, and metadata are kept. -n/--dry-run only
        reports what would be deleted.

Run "photina thumbnails update" afterwards to regenerate what was deleted.
`

func thumbnailsDelete(rest []string) error {
	dryRun := false
	var sizes []string
	target := ""
	for i := 0; i < len(rest); i++ {
		switch a := rest[i]; {
		case a == "-h" || a == "--help":
			ui.Printf("%s", thumbnailsDeleteUsage)
			return nil
		case a == "-n" || a == "--dry-run":
			dryRun = true
		case a == "--size":
			if i+1 >= len(rest) {
				return usageError(thumbnailsDeleteUsage)
			}
			i++
			for _, s := range strings.Split(rest[i], ",") {
				if !thumbs.ValidSize(s) {
					return usageError(thumbnailsDeleteUsage)
				}
				if !contains(sizes, s) {
					sizes = append(sizes, s)
				}
			}
		case strings.HasPrefix(a, "-"):
			return usageError(thumbnailsDeleteUsage)
		default:
			if target != "" {
				return usageError(thumbnailsDeleteUsage)
			}
			target = a
		}
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	if len(sizes) > 0 {
		if target != "" {
			return usageError(thumbnailsDeleteUsage)
		}
		if err := c.Require("THUMBNAILS_DIR"); err != nil {
			return err
		}
		dir := realpathM(c.Get("THUMBNAILS_DIR", ""))
		if !isDir(dir) {
			return ui.Errorf("thumbnails directory does not exist: %s", dir)
		}
		if dir == "/" {
			return ui.Errorf("refusing to delete in the filesystem root")
		}
		if err := lock.Acquire(lock.Cache, dir); err != nil {
			return err
		}
		return thumbs.DeleteSizes(dir, sizes, dryRun)
	}
	if target == "" || dryRun {
		return usageError(thumbnailsDeleteUsage)
	}
	dir := realpathM(c.Get("THUMBNAILS_DIR", config.DefaultThumbnails))
	if err := lock.Acquire(lock.Cache, dir); err != nil {
		return err
	}
	return cache.DeleteTree("thumbnails", dir, target)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ---- metadata ----

func metadataUpdate(rest []string) error {
	if err := noArgs(rest, "photina metadata update"); err != nil {
		return err
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	if err := c.Require("ALBUMS_DIR"); err != nil {
		return err
	}
	if err := requireTool("exiftool", "exiftool is required to write metadata"); err != nil {
		return err
	}
	albums := realpathM(c.Get("ALBUMS_DIR", ""))
	thumbsDir := realpathM(c.Get("THUMBNAILS_DIR", config.DefaultThumbnails))
	metadataDir := realpathM(c.Get("METADATA_DIR", config.DefaultMetadata))
	if !isDir(albums) {
		return ui.Errorf("albums directory does not exist: %s", albums)
	}
	// Metadata shares the thumbnail cache lock so the two never run together.
	if err := lock.Acquire(lock.Cache, thumbsDir); err != nil {
		return err
	}
	return metadata.Update(library(c), albums, metadataDir)
}

func metadataDelete(rest []string) error {
	const usage = `Usage: photina metadata delete ALBUM
       photina metadata delete all

ALBUM   delete one album's EXIF metadata and md5 manifests (a path below the
        albums directory, for example "2020/Trip").
all     delete the whole metadata cache.

Thumbnails are kept. Run "photina metadata update" afterwards.
`
	if len(rest) == 1 && (rest[0] == "-h" || rest[0] == "--help") {
		ui.Printf("%s", usage)
		return nil
	}
	if len(rest) != 1 || strings.HasPrefix(rest[0], "-") {
		return usageError(usage)
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	thumbsDir := realpathM(c.Get("THUMBNAILS_DIR", config.DefaultThumbnails))
	metadataDir := realpathM(c.Get("METADATA_DIR", config.DefaultMetadata))
	if err := lock.Acquire(lock.Cache, thumbsDir); err != nil {
		return err
	}
	return cache.DeleteTree("metadata", metadataDir, rest[0])
}

// ---- gallery and caddy ----

func caddySettings(c *config.Config) (caddy.Settings, string, error) {
	host, port, err := c.HostPort()
	if err != nil {
		return caddy.Settings{}, "", err
	}
	output := realpathM(c.Get("OUTPUT_DIR", ""))
	return caddy.Settings{
		Caddyfile:      c.Get("CADDYFILE", config.DefaultCaddyfile),
		AlbumsDir:      realpathM(c.Get("ALBUMS_DIR", "")),
		AdminOutputDir: filepath.Join(output, "admin"),
		GuestOutputDir: filepath.Join(output, "guest"),
		ThumbsDir:      realpathM(c.Get("THUMBNAILS_DIR", "")),
		Host:           host, Port: port,
		AdminPassword: c.Get("ADMIN_PASSWORD", ""),
		GuestPassword: c.Get("GUEST_PASSWORD", ""),
		GuestAlbums:   c.Array("GUEST_ALBUMS", nil),
	}, output, nil
}

func galleryUpdate(rest []string, assets fs.FS) error {
	if len(rest) != 1 || (rest[0] != "admin" && rest[0] != "guest") {
		return usageError("usage: photina gallery update admin|guest\n")
	}
	target := rest[0]
	c, err := config.Load()
	if err != nil {
		return err
	}
	thumbSize, err := c.PositiveInt("THUMBNAIL_SIZE", 250)
	if err != nil {
		return err
	}
	mode, err := c.DisplayMode()
	if err != nil {
		return err
	}
	if err := c.Require("ADMIN_PASSWORD", "GUEST_PASSWORD", "ALBUMS_DIR", "OUTPUT_DIR", "THUMBNAILS_DIR"); err != nil {
		return err
	}
	settings, output, err := caddySettings(c)
	if err != nil {
		return err
	}
	metadataDir := realpathM(c.Get("METADATA_DIR", config.DefaultMetadata))
	if err := lock.Acquire(lock.Gallery, output); err != nil {
		return err
	}
	ui.Printf("Configured directories:\n")
	ui.Printf("  ALBUMS_DIR: %s\n  OUTPUT_DIR: %s\n", settings.AlbumsDir, output)
	ui.Printf("  ADMIN_OUTPUT_DIR: %s\n  GUEST_OUTPUT_DIR: %s\n", settings.AdminOutputDir, settings.GuestOutputDir)
	ui.Printf("  THUMBNAILS_DIR: %s\n  METADATA_DIR: %s\n  CADDYFILE: %s\n", settings.ThumbsDir, metadataDir, settings.Caddyfile)

	if !isDir(settings.AlbumsDir) {
		return ui.Errorf("albums directory does not exist: %s", settings.AlbumsDir)
	}
	if strings.HasPrefix(output+"/", settings.AlbumsDir+"/") {
		return ui.Errorf("output directory must be outside albums directory")
	}
	if strings.HasPrefix(settings.ThumbsDir+"/", settings.AlbumsDir+"/") {
		return ui.Errorf("thumbnail directory must be outside albums directory")
	}
	if err := caddy.RequireTools(settings.Caddyfile); err != nil {
		return err
	}

	g := &gallery.Generator{
		Lib: library(c), AlbumsDir: settings.AlbumsDir, ThumbsDir: settings.ThumbsDir,
		MetadataDir: metadataDir, ThumbSize: thumbSize, DisplayMode: mode, Assets: assets,
	}
	if target == "admin" {
		g.OutputDir = settings.AdminOutputDir
	} else {
		g.OutputDir = settings.GuestOutputDir
		g.Vis = media.Visibility{Allowed: settings.GuestAlbums}
	}
	if err := g.Generate(); err != nil {
		return err
	}
	if err := caddy.Write(assets, settings); err != nil {
		return err
	}
	return caddy.Reload(settings.Caddyfile)
}

func galleryDelete(rest []string) error {
	if len(rest) != 1 || (rest[0] != "admin" && rest[0] != "guest") {
		return usageError("usage: photina gallery delete admin|guest\n")
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	output := realpathM(c.Get("OUTPUT_DIR", config.DefaultOutput))
	if output == "/" {
		return ui.Errorf("refusing to delete the filesystem root")
	}
	dir := filepath.Join(output, rest[0])
	if err := lock.Acquire(lock.Gallery, output); err != nil {
		return err
	}
	if _, err := os.Lstat(dir); err != nil {
		ui.Printf("%s gallery does not exist: %s\n", rest[0], dir)
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return ui.Errorf("cannot delete %s: %v", dir, err)
	}
	ui.Printf("Deleted %s gallery: %s\n", rest[0], dir)
	return nil
}

func caddyUpdate(rest []string, assets fs.FS) error {
	if err := noArgs(rest, "photina caddy update"); err != nil {
		return err
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	if err := c.Require("ALBUMS_DIR", "OUTPUT_DIR", "THUMBNAILS_DIR", "ADMIN_PASSWORD", "GUEST_PASSWORD"); err != nil {
		return err
	}
	settings, output, err := caddySettings(c)
	if err != nil {
		return err
	}
	if err := lock.Acquire(lock.Gallery, output); err != nil {
		return err
	}
	if err := caddy.RequireTools(settings.Caddyfile); err != nil {
		return err
	}
	if err := caddy.Write(assets, settings); err != nil {
		return err
	}
	return caddy.Reload(settings.Caddyfile)
}

// ---- update ----

// update runs the full refresh: thumbnails, metadata, then the admin and guest
// galleries (which also rewrite the Caddy block and reload). It is the four
// steps one after another, stopping at the first failure. The cache lock
// (thumbnails, metadata) and the gallery lock (both galleries) are each taken
// once and held for the whole run, because lock.Acquire is a no-op for a lock
// this process already holds.
func update(rest []string, assets fs.FS) error {
	if err := noArgs(rest, "photina update"); err != nil {
		return err
	}
	steps := []struct {
		name string
		run  func() error
	}{
		{"thumbnails update", func() error { return thumbnailsUpdate(nil) }},
		{"metadata update", func() error { return metadataUpdate(nil) }},
		{"gallery update admin", func() error { return galleryUpdate([]string{"admin"}, assets) }},
		{"gallery update guest", func() error { return galleryUpdate([]string{"guest"}, assets) }},
	}
	for _, s := range steps {
		ui.Printf("==> photina %s\n", s.name)
		if err := s.run(); err != nil {
			return err
		}
	}
	return nil
}

// ---- images ----

func duplicatesCheck(rest []string) error {
	if err := noArgs(rest, "photina images duplicates check"); err != nil {
		return err
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	return images.CheckDuplicates(realpathM(c.Get("METADATA_DIR", config.DefaultMetadata)))
}

func duplicatesEliminate(rest []string) error {
	if err := noArgs(rest, "photina images duplicates eliminate"); err != nil {
		return err
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	return images.EliminateDuplicates(
		realpathM(c.Get("ALBUMS_DIR", config.DefaultAlbums)),
		realpathM(c.Get("THUMBNAILS_DIR", config.DefaultThumbnails)),
		realpathM(c.Get("METADATA_DIR", config.DefaultMetadata)))
}

const fixNamesUsage = `Usage: photina images fix-names [-n|--dry-run] [-l|--max-length N] [DIRECTORY]

Make names below DIRECTORY (default: ALBUMS_DIR from the configuration) safe
for SMB/CIFS shares:

  * rename files and directories whose names end with spaces or dots,
    removing the trailing spaces and dots (DIRECTORY itself is never renamed);
  * report entries that an SMB/CIFS server exposed under a mangled 8.3 alias
    such as 2KT24Y~W and that cannot be opened. The real name (usually a
    trailing space or dot) is never delivered to the client, so it cannot
    be shown or fixed through that mount; run this command against an FTP or
    SFTP view of the same directory, or on the server's own filesystem;
  * report (without renaming) names containing characters SMB cannot store:
    \ : * ? " < > |, control characters, and the private-use characters
    U+F020-U+F029 that a mapposix CIFS mount shows in place of those.

  * shorten names longer than N characters (default 100) by replacing the
    middle with the ellipsis character "…"; a file extension is kept, and the
    result never exceeds 255 bytes. Names are never overwritten: a shortened
    name that already exists is skipped with a warning.

  * delete empty (0 byte) regular files before renaming, since they are
    never real media (symlinks are left alone).

With -n/--dry-run, only report what would be renamed or deleted.
Exit status: 0 when everything was fixed, 1 when entries were skipped,
mangled aliases were found, or names with forbidden characters were found.
`

func fixNames(rest []string) error {
	o, dirs, err := parseFixNamesArgs(rest)
	if err != nil {
		return err
	}
	if o.Dir, err = fixNamesTarget(dirs); err != nil {
		return err
	}
	return images.FixNames(o)
}

// parseFixNamesArgs reads the fix-names flags and the positional directories.
// -h/--help prints usage and returns a zero-status error so the caller stops.
func parseFixNamesArgs(rest []string) (images.FixNamesOptions, []string, error) {
	o := images.FixNamesOptions{MaxLength: 100}
	var dirs []string
	for i := 0; i < len(rest); i++ {
		switch a := rest[i]; a {
		case "-n", "--dry-run":
			o.DryRun = true
		case "-l", "--max-length":
			n := 0
			if i+1 < len(rest) {
				n, _ = strconv.Atoi(rest[i+1])
			}
			if n < 8 {
				return o, nil, ui.Errorf("--max-length needs a number >= 8")
			}
			o.MaxLength = n
			i++
		case "-h", "--help":
			ui.Printf("%s", fixNamesUsage)
			return o, nil, ui.Status(0)
		default:
			if hasPrefixAny(a, "-") {
				return o, nil, usageError(fixNamesUsage)
			}
			dirs = append(dirs, a)
		}
	}
	return o, dirs, nil
}

// fixNamesTarget resolves the directory fix-names works on: the one given, or
// ALBUMS_DIR from the configuration when none was given.
func fixNamesTarget(dirs []string) (string, error) {
	switch len(dirs) {
	case 0:
		c, err := config.Load()
		if err != nil {
			return "", err
		}
		return realpathM(c.Get("ALBUMS_DIR", config.DefaultAlbums)), nil
	case 1:
		return dirs[0], nil
	default:
		return "", usageError(fixNamesUsage)
	}
}

func splitByYear(rest []string) error {
	if len(rest) != 1 {
		return usageError("usage: photina images split-by-year DIRECTORY\n")
	}
	return images.SplitByYear(rest[0])
}

// ---- directory ----

const directoryLayoutCreateUsage = `Usage: photina directory layout create HOST [DESTINATION]

Mirror the album directory structure of a remote Photina server as empty
directories, so a local tree matches the server's albums.

HOST          an ssh destination in user@host form, carrying both the user
              and the address (for example root@198.51.100.10), or just a name
              your ssh config resolves. ssh is run interactively and prompts
              for the user and password when needed.
DESTINATION   where the directories are created (default: the current
              directory).

photina reads HOST's configuration (` + config.DefaultPath + `) over ssh to learn
ALBUMS_DIR, lists every directory under it, and recreates that tree. Existing
directories are left untouched; no files are copied.

A directory whose name is or begins with a four-digit year (for example 2018
or "2018_08_14-25 - Елена") is recreated only when that year is at most one
year back (this year or last year; future years are kept too); older year
directories, and everything under them, are skipped. Directories that do not
start with a year are always recreated.
`

func directoryLayoutCreate(rest []string) error {
	pos, err := positionalArgs(rest, directoryLayoutCreateUsage, 1, 2)
	if err != nil {
		return err
	}
	o := directory.CreateOptions{Host: pos[0]}
	if len(pos) == 2 {
		o.Dest = pos[1]
	}
	return directory.Create(o)
}

const directoryLayoutCleanupUsage = `Usage: photina directory layout cleanup [DIRECTORY]

Remove empty directories under DIRECTORY (default: the current directory),
deepest first. Files and symbolic links are never touched and DIRECTORY itself
is kept even when it ends up empty.
`

func directoryLayoutCleanup(rest []string) error {
	pos, err := positionalArgs(rest, directoryLayoutCleanupUsage, 0, 1)
	if err != nil {
		return err
	}
	dir := "."
	if len(pos) == 1 {
		dir = pos[0]
	}
	return directory.Cleanup(dir)
}

// positionalArgs collects the non-option arguments, handling -h/--help and
// rejecting unknown options or the wrong count (min..max inclusive).
func positionalArgs(rest []string, usage string, min, max int) ([]string, error) {
	var pos []string
	for _, a := range rest {
		switch {
		case a == "-h" || a == "--help":
			ui.Printf("%s", usage)
			return nil, ui.Status(0)
		case strings.HasPrefix(a, "-"):
			return nil, usageError(usage)
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) < min || len(pos) > max {
		return nil, usageError(usage)
	}
	return pos, nil
}
