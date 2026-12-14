package thumbs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/hsiliev/photina/src/internal/ui"
)

// Human formats a byte count du -h style (1024-based, one decimal).
func Human(bytes int64) string {
	whole, tenths, unit := bytes, int64(0), 0
	for whole >= 1024 && unit < 5 {
		tenths = (whole % 1024) * 10 / 1024
		whole /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%dB", bytes)
	}
	return fmt.Sprintf("%d.%d%c", whole, tenths, "BKMGTP"[unit])
}

// Group names a generated file by output kind. The suffix rules match
// cache.OriginalRelative: a thumbnail of an original named "a_xs.webp" is
// "a_xs.webp.webp", which ends in ".webp.webp", not "_xs.webp".
func Group(path string) string {
	name := filepath.Base(path)
	switch {
	case strings.Contains(name, ".generating.") || strings.HasSuffix(name, ".video.jpg"):
		return "other"
	case strings.HasSuffix(name, ".web.mp4"):
		return "video"
	case strings.HasSuffix(name, "_xs.webp"):
		return "xs"
	case strings.HasSuffix(name, "_sm.webp"):
		return "sm"
	case strings.HasSuffix(name, "_me.webp"):
		return "me"
	case strings.HasSuffix(name, "_la.webp"):
		return "la"
	case strings.HasSuffix(name, "_xl.webp"):
		return "xl"
	case strings.HasSuffix(name, ".webp"):
		return "thumbnail"
	}
	return "other"
}

type fileStat struct {
	links  uint64
	inode  string
	blocks int64
}

func statOf(info fs.FileInfo) (fileStat, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileStat{}, false
	}
	return fileStat{links: uint64(st.Nlink), inode: fmt.Sprintf("%d:%d", uint64(st.Dev), uint64(st.Ino)), blocks: st.Blocks}, true
}

// DiskUsage prints the disk usage of the thumbnail tree grouped by output
// kind. Usage is allocated blocks like du; a hard-linked file counts once in
// the usage but every path counts as a file. With list, every file is printed
// with its group and size first.
func DiskUsage(thumbsDir string, list bool) error {
	ui.Printf("Calculating disk usage of thumbnails in %s ...\n", thumbsDir)
	order := []string{"thumbnail", "xs", "sm", "me", "la", "xl", "video", "other"}
	files := map[string]int{}
	usage := map[string]int64{}
	var totalFiles int
	var totalBytes int64
	shared := 0
	seen := map[string]bool{}
	readErr := false
	if list {
		ui.Printf("\n%-10s %10s  %s\n", "GROUP", "SIZE", "FILE")
	}
	_ = filepath.WalkDir(thumbsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			readErr = true
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			readErr = true
			return nil
		}
		st, ok := statOf(info)
		if !ok {
			readErr = true
			return nil
		}
		group := Group(path)
		bytes := st.blocks * 512
		files[group]++
		totalFiles++
		counted := bytes
		if st.links > 1 {
			if seen[st.inode] {
				shared++
				counted = 0
			} else {
				seen[st.inode] = true
			}
		}
		usage[group] += counted
		totalBytes += counted
		if list {
			ui.Printf("%-10s %10s  %s\n", group, Human(bytes), strings.TrimPrefix(path, thumbsDir+"/"))
		}
		return nil
	})
	ui.Printf("\n%-10s %10s %12s\n", "GROUP", "FILES", "DISK USAGE")
	for _, g := range order {
		// "other" only appears when there are leftovers to report.
		if g == "other" && files[g] == 0 {
			continue
		}
		ui.Printf("%-10s %10d %12s\n", g, files[g], Human(usage[g]))
	}
	ui.Printf("%-10s %10d %12s\n", "total", totalFiles, Human(totalBytes))
	if shared > 0 {
		ui.Printf("(%d hard-linked file(s) counted once in the disk usage)\n", shared)
	}
	if readErr {
		ui.Warnf("some files could not be read; the totals may be incomplete")
		return ui.Status(1)
	}
	return nil
}

var sizeNames = regexp.MustCompile(`^(xs|sm|me|la|xl)$`)

// ValidSize reports whether name is a viewer image size.
func ValidSize(name string) bool { return sizeNames.MatchString(name) }

// DeleteSizes deletes the viewer images of the given sizes (the
// <name>_<size>.webp files) in every album and reports the count and disk
// usage. Grid thumbnails, web videos and metadata are never touched. A grid
// thumbnail of an original named "a_la.webp" is "a_la.webp.webp", so it never
// ends in "_la.webp".
func DeleteSizes(thumbsDir string, sizes []string, dryRun bool) error {
	verb := "Deleted"
	if dryRun {
		verb = "Would delete"
	}
	failed := false
	for _, size := range sizes {
		ui.Printf("Looking for %s thumbnails in %s ...\n", size, thumbsDir)
		suffix := "_" + size + ".webp"
		count := 0
		var total int64
		seen := map[string]bool{}
		_ = filepath.WalkDir(thumbsDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				failed = true
				return nil
			}
			if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), suffix) {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				failed = true
				return nil
			}
			st, ok := statOf(info)
			if !ok {
				failed = true
				return nil
			}
			count++
			// Deleting one link lowers the others' link counts, so a later link
			// of a remembered inode is skipped whatever its count reads now.
			if !seen[st.inode] {
				if st.links > 1 {
					seen[st.inode] = true
				}
				total += st.blocks * 512
			}
			if !dryRun {
				if err := os.Remove(path); err != nil {
					failed = true
				}
			}
			return nil
		})
		ui.Printf("%s %d %s file(s) (%s)\n", verb, count, size, Human(total))
	}
	if failed {
		ui.Warnf("some thumbnails could not be read or deleted")
		return ui.Status(1)
	}
	return nil
}
