package thumbs

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/hsiliev/photina/src/internal/cache"
	"github.com/hsiliev/photina/src/internal/media"
	"github.com/hsiliev/photina/src/internal/scan"
	"github.com/hsiliev/photina/src/internal/ui"
)

// Options configure Update.
type Options struct {
	Lib         media.Library
	AlbumsDir   string
	ThumbsDir   string
	ThumbSize   int
	MeSize      int
	DisplayMode string
}

// ImageTool finds ImageMagick: "magick", else the legacy "convert".
func ImageTool() (string, error) {
	for _, t := range []string{"magick", "convert"} {
		if _, err := exec.LookPath(t); err == nil {
			return t, nil
		}
	}
	return "", ui.Errorf("ImageMagick (magick or convert) is required")
}

// Update generates the missing thumbnails, viewer images and web videos of
// every album, in parallel, then removes stale files. Cleanup is skipped when
// any album failed, and refused when the albums directory looks empty.
func Update(o Options) error {
	tool, err := ImageTool()
	if err != nil {
		return err
	}
	workers := runtime.NumCPU()
	ui.Printf("Updating thumbnails in %s\n", o.ThumbsDir)
	ui.Printf("Image tool: %s\n", tool)
	ui.Printf("Thumbnail workers: %d\n", workers)
	if err := os.MkdirAll(o.ThumbsDir, 0o755); err != nil {
		return ui.Errorf("cannot create %s: %v", o.ThumbsDir, err)
	}
	ui.Printf("Listing albums in %s ...\n", o.AlbumsDir)

	maker := &Maker{Tool: tool, ThumbSize: o.ThumbSize, MeSize: o.MeSize, DisplayMode: o.DisplayMode}
	expected := cache.Set{}
	failed, err := scan.Albums(o.Lib, o.AlbumsDir, func(name, dir string, files []string) error {
		var pending []string
		for _, f := range files {
			for _, e := range ExpectedFor(o.ThumbsDir, name, dir, f) {
				expected[e] = struct{}{}
			}
			if Pending(o.ThumbsDir, name, dir, f) {
				pending = append(pending, f)
			}
		}
		runParallel(workers, pending, func(source string) {
			rel := strings.TrimPrefix(strings.TrimPrefix(source, dir), "/")
			thumbnail := filepath.Join(o.ThumbsDir, name, rel+".webp")
			maker.Make(source, thumbnail, rel)
		})
		return nil
	})
	if err != nil {
		return err
	}
	// Never delete based on an incomplete scan: expected only lists albums
	// whose media list was read successfully.
	if len(failed) > 0 {
		scan.ReportFailed("thumbnail", failed)
		return ui.Errorf("one or more thumbnails could not be generated")
	}
	if !cache.CleanupThumbnails(o.AlbumsDir, o.ThumbsDir, expected) {
		return ui.Errorf("stale file cleanup was skipped because the albums directory looks empty")
	}
	ui.Printf("Thumbnail update complete\n")
	return nil
}

func runParallel(workers int, items []string, fn func(string)) {
	jobs := make(chan string)
	var wg sync.WaitGroup
	for range min(workers, max(len(items), 1)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range jobs {
				fn(item)
			}
		}()
	}
	for _, item := range items {
		jobs <- item
	}
	close(jobs)
	wg.Wait()
}

// Check lists the missing thumbnail, viewer-image and web-video outputs and
// returns ui.Status(1) when any is missing. It never modifies anything.
func Check(lib media.Library, albumsDir, thumbsDir string) error {
	ui.Printf("Checking for missing thumbnails ...\n")
	albums, checked, missing := 0, 0, 0
	failed, err := scan.Albums(lib, albumsDir, func(name, dir string, files []string) error {
		albums++
		for _, f := range files {
			for _, out := range ExpectedFor(thumbsDir, name, dir, f) {
				checked++
				if isFile(out) {
					continue
				}
				missing++
				ui.Printf("\tMissing thumbnail: %s\n", strings.TrimPrefix(out, thumbsDir+"/"))
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(failed) > 0 {
		return ui.Errorf("could not scan album(s): %s", strings.Join(failed, ", "))
	}
	ui.Printf("Checked %d expected file(s) in %d album(s)\n", checked, albums)
	if missing > 0 {
		ui.Printf("%d missing thumbnail file(s)\n", missing)
		return ui.Status(1)
	}
	ui.Printf("No missing thumbnails found\n")
	return nil
}

// CheckUTF8Support warns when the nls_utf8 kernel module is unavailable:
// UTF-8 names on vfat/exfat/ntfs/CIFS mounts need it.
func CheckUTF8Support() {
	ui.Printf("Checking UTF-8 filename support (nls_utf8)\n")
	release, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	kernel := strings.TrimSpace(string(release))
	if _, err := os.Stat("/sys/module/nls_utf8"); err == nil {
		ui.Printf("  available: nls_utf8\n")
		return
	}
	if b, err := os.ReadFile("/lib/modules/" + kernel + "/modules.builtin"); err == nil && bytes.Contains(b, []byte("/nls_utf8.ko")) {
		ui.Printf("  available: nls_utf8\n")
		return
	}
	if exec.Command("modprobe", "-n", "nls_utf8").Run() == nil {
		ui.Printf("  available: nls_utf8\n")
		return
	}
	ui.Warnf("kernel module nls_utf8 is not available for %s; UTF-8 album and file names may fail on non-ext4 volumes (install the kernel's extra modules package, then run: modprobe nls_utf8)", kernel)
}

// CheckCaddyAccess warns when the caddy user cannot read the gallery
// directories (and traverse their parents).
func CheckCaddyAccess(paths ...string) {
	ui.Printf("Checking Caddy access to gallery directories\n")
	for _, path := range paths {
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			continue
		}
		if exec.Command("sudo", "-u", "caddy", "test", "-r", path, "-a", "-x", path).Run() == nil {
			ui.Printf("  accessible: %s\n", path)
		} else {
			ui.Warnf("Caddy cannot read/traverse %s", path)
		}
		for current := filepath.Dir(path); current != "/"; current = filepath.Dir(current) {
			if exec.Command("sudo", "-u", "caddy", "test", "-x", current).Run() != nil {
				ui.Warnf("Caddy cannot traverse %s", current)
			}
		}
	}
}
