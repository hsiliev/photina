// Package scan walks every album that has media and runs a step on it,
// collecting the albums that failed so callers never clean up after an
// incomplete scan.
package scan

import (
	"fmt"
	"path/filepath"

	"github.com/hsiliev/photina/src/internal/media"
	"github.com/hsiliev/photina/src/internal/ui"
)

// Step processes one album: its name (relative path), its directory and its
// sorted media files. A returned error is the reason shown for the failure.
type Step func(name, dir string, files []string) error

// Albums runs step for each album with media and returns the failures as
// "name (reason)" strings. It prints "Scanning album: name" before each step.
func Albums(lib media.Library, albumsDir string, step Step) ([]string, error) {
	names, err := media.Albums(albumsDir)
	if err != nil {
		return nil, ui.Errorf("cannot list albums in %s: %v", albumsDir, err)
	}
	var failed []string
	for _, name := range names {
		dir := filepath.Join(albumsDir, name)
		files, err := lib.ListMedia(dir)
		if err != nil {
			failed = append(failed, name+" (could not list media)")
			continue
		}
		if len(files) == 0 {
			continue
		}
		ui.Printf("Scanning album: %s\n", name)
		if err := step(name, dir, files); err != nil {
			failed = append(failed, fmt.Sprintf("%s (%s)", name, err))
		}
	}
	return failed, nil
}

// ReportFailed prints the "skipping cleanup" notice naming the failed albums.
func ReportFailed(what string, failed []string) {
	ui.Printf("Skipping stale %s cleanup because some albums failed:\n", what)
	for _, f := range failed {
		ui.Printf("\t%s\n", f)
	}
}
