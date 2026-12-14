// Package cache maintains the generated thumbnail and metadata trees: which
// files are expected, removal of stale ones, and deletion of whole trees.
//
// Stale cleanup must never trust the album scan alone: a flaky network mount
// can return a short or empty listing, which would make every cached file
// look stale. A file is therefore removed only when the original it belongs
// to is verified missing on disk, and nothing is removed when the albums
// directory looks empty (for example an unmounted share).
package cache

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hsiliev/photina/src/internal/ui"
)

// Set is a set of expected file paths.
type Set map[string]struct{}

// AlbumsPopulated is false (with an error message) when the albums directory
// is empty or unreadable.
func AlbumsPopulated(albumsDir string) bool {
	entries, err := os.ReadDir(albumsDir)
	if err == nil && len(entries) > 0 {
		return true
	}
	ui.Errf("error: albums directory %s is empty or unreadable (unmounted?); skipping cleanup.\n", albumsDir)
	return false
}

// OriginalRelative maps a generated file (relative to the thumbnail tree) back
// to its original media path: x.jpg.webp, x.jpg_me.webp (also _xs/_sm/_la/_xl)
// and x.avi.web.mp4 belong to x.jpg, x.jpg and x.avi.
func OriginalRelative(rel string) string {
	if o := strings.TrimSuffix(rel, ".web.mp4"); o != rel {
		return o
	}
	for _, s := range []string{"_me", "_xs", "_sm", "_la", "_xl"} {
		if o := strings.TrimSuffix(rel, s+".webp"); o != rel {
			return o
		}
	}
	return strings.TrimSuffix(rel, ".webp")
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func listFiles(root string) []string {
	var files []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			files = append(files, path)
		}
		return nil
	})
	return files
}

// RemoveEmptyDirs deletes empty directories below root (children before
// parents), printing each, like find -mindepth 1 -depth -type d -empty -delete.
func RemoveEmptyDirs(root string) {
	var walk func(dir string)
	walk = func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() {
				child := filepath.Join(dir, e.Name())
				walk(child)
				if rest, err := os.ReadDir(child); err == nil && len(rest) == 0 {
					if os.Remove(child) == nil {
						ui.Printf("%s\n", child)
					}
				}
			}
		}
	}
	walk(root)
}

// CleanupThumbnails removes thumbnail files that are not expected and whose
// original is verified missing. It returns false when the albums directory
// looks empty, in which case nothing was removed.
func CleanupThumbnails(albumsDir, thumbsDir string, expected Set) bool {
	if !isDir(thumbsDir) {
		return true
	}
	if !AlbumsPopulated(albumsDir) {
		return false
	}
	ui.Printf("Checking for stale thumbnail files in %s ...\n", thumbsDir)
	kept := 0
	for _, file := range listFiles(thumbsDir) {
		if _, ok := expected[file]; ok {
			continue
		}
		rel := strings.TrimPrefix(file, thumbsDir+"/")
		source := OriginalRelative(rel)
		if exists(filepath.Join(albumsDir, source)) {
			// The original exists, so the scan missed it: keep the thumbnail.
			kept++
			continue
		}
		reason := "no such original album"
		if isDir(filepath.Join(albumsDir, filepath.Dir(source))) {
			reason = "no such original image"
		}
		ui.Printf("Removing stale thumbnail: %s (%s)\n", rel, reason)
		_ = os.Remove(file)
	}
	if kept > 0 {
		ui.Printf("Kept %d thumbnail(s) the album scan did not list because their originals exist\n", kept)
	}
	ui.Printf("Removing empty thumbnail directories in %s ...\n", thumbsDir)
	RemoveEmptyDirs(thumbsDir)
	return true
}

// CleanupMetadata removes metadata files (.json records and md5sums.txt
// manifests) that are not expected and whose original is verified missing.
func CleanupMetadata(albumsDir, metadataDir string, expected Set) bool {
	if !isDir(metadataDir) {
		return true
	}
	if !AlbumsPopulated(albumsDir) {
		return false
	}
	ui.Printf("Checking for stale metadata files in %s ...\n", metadataDir)
	kept := 0
	for _, file := range listFiles(metadataDir) {
		if _, ok := expected[file]; ok {
			continue
		}
		rel := strings.TrimPrefix(file, metadataDir+"/")
		if strings.HasSuffix(rel, ".json") && !strings.HasSuffix(rel, ".generating.json") {
			if exists(filepath.Join(albumsDir, strings.TrimSuffix(rel, ".json"))) {
				kept++
				continue
			}
		}
		ui.Printf("Removing stale metadata: %s\n", rel)
		_ = os.Remove(file)
	}
	if kept > 0 {
		ui.Printf("Kept %d metadata file(s) the album scan did not list because their originals exist\n", kept)
	}
	ui.Printf("Removing empty metadata directories in %s ...\n", metadataDir)
	RemoveEmptyDirs(metadataDir)
	return true
}

// DeleteTree deletes everything below root when target is "all", otherwise
// the album directory target (a path relative to root). The caller holds the
// cache lock.
func DeleteTree(label, root, target string) error {
	root = filepath.Clean(root)
	if target == "all" {
		if root == "/" {
			return ui.Errorf("refusing to delete the filesystem root")
		}
		if err := os.RemoveAll(root); err != nil {
			return ui.Errorf("cannot delete %s: %v", root, err)
		}
		ui.Printf("Deleted %s: %s\n", label, root)
		return nil
	}
	if filepath.IsAbs(target) || target == "." || target == ".." || strings.HasPrefix(target, "../") ||
		strings.Contains(target, "/../") || strings.HasSuffix(target, "/..") {
		return ui.Errorf("album name must stay inside the configured directories")
	}
	resolved := filepath.Clean(filepath.Join(root, target))
	if !strings.HasPrefix(resolved, root+"/") {
		return ui.Errorf("album target must stay inside the configured directories")
	}
	if err := os.RemoveAll(resolved); err != nil {
		return ui.Errorf("cannot delete %s: %v", resolved, err)
	}
	ui.Printf("Deleted album %s: %s\n", label, resolved)
	return nil
}

// Sorted returns the set's members in byte order.
func (s Set) Sorted() []string {
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
