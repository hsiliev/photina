// Package images holds the commands that work on album files: finding and
// hard-linking duplicates, splitting a folder by year, and making names
// SMB-safe.
package images

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/hsiliev/photina/src/internal/ui"
)

func manifests(metadataDir string) []string {
	var out []string
	_ = filepath.WalkDir(metadataDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && d.Name() == "md5sums.txt" {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for s.Scan() {
		lines = append(lines, s.Text())
	}
	return lines, s.Err()
}

// CheckDuplicates lists files that share an MD5 across all manifests. It
// returns ui.Status(1) when duplicates exist and never modifies anything.
func CheckDuplicates(metadataDir string) error {
	files := manifests(metadataDir)
	if len(files) == 0 {
		ui.Printf("No md5sums.txt manifests found in %s\n", metadataDir)
		return nil
	}
	ui.Printf("Checking %d checksum manifest(s) in %s\n", len(files), metadataDir)
	locations := map[string][]string{}
	for _, m := range files {
		album := strings.TrimSuffix(strings.TrimPrefix(m, metadataDir+"/"), "/md5sums.txt")
		lines, err := readLines(m)
		if err != nil {
			return ui.Errorf("cannot read %s: %v", m, err)
		}
		for _, line := range lines {
			trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
			end := strings.IndexFunc(trimmed, unicode.IsSpace)
			if end != 32 {
				continue
			}
			hash := strings.ToLower(trimmed[:end])
			rest := strings.TrimLeftFunc(trimmed[end:], unicode.IsSpace)
			locations[hash] = append(locations[hash], album+"/"+rest)
		}
	}
	var hashes []string
	for h, l := range locations {
		if len(l) > 1 {
			hashes = append(hashes, h)
		}
	}
	if len(hashes) == 0 {
		ui.Printf("No duplicate files found.\n")
		return nil
	}
	sort.Strings(hashes)
	for _, h := range hashes {
		ui.Printf("\nDuplicate MD5: %s (%d files)", h, len(locations[h]))
		for _, l := range locations[h] {
			ui.Printf("\n  %s", l)
		}
		ui.Printf("\n")
	}
	return ui.Status(1)
}

var hex32 = regexp.MustCompile(`^[0-9A-Fa-f]{32}$`)

// replaceWithHardlink makes duplicate a hard link to original, atomically.
func replaceWithHardlink(original, duplicate string) error {
	if info, err := os.Stat(original); err != nil || !info.Mode().IsRegular() {
		ui.Warnf("original generated file is missing: %s", original)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(duplicate), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.link.%d", duplicate, os.Getpid())
	_ = os.Remove(tmp)
	if err := os.Link(original, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, duplicate); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

type firstCopy struct{ source, album, relative string }

// EliminateDuplicates replaces duplicate files, and their generated
// thumbnails, viewer images and metadata, with hard links to the first copy.
func EliminateDuplicates(albumsDir, thumbsDir, metadataDir string) error {
	files := manifests(metadataDir)
	if len(files) == 0 {
		ui.Printf("No md5sums.txt manifests found in %s\n", metadataDir)
		return nil
	}
	first := map[string]firstCopy{}
	count := 0
	for _, m := range files {
		album := strings.TrimSuffix(strings.TrimPrefix(m, metadataDir+"/"), "/md5sums.txt")
		lines, err := readLines(m)
		if err != nil {
			return ui.Errorf("cannot read %s: %v", m, err)
		}
		for _, line := range lines {
			hash, rest, _ := strings.Cut(line, " ")
			if !hex32.MatchString(hash) {
				continue
			}
			relative := strings.TrimPrefix(" "+rest, "  ")
			source := filepath.Join(albumsDir, album, relative)
			orig, seen := first[hash]
			if !seen {
				first[hash] = firstCopy{source, album, relative}
				continue
			}
			if info, err := os.Stat(source); err != nil || !info.Mode().IsRegular() {
				return ui.Errorf("duplicate source file does not exist: %s", source)
			}
			ui.Printf("Duplicate MD5 %s:\n  Keeping: %s\n  Linking: %s\n", hash, orig.source, source)
			if err := replaceWithHardlink(orig.source, source); err != nil {
				return ui.Errorf("cannot link %s: %v", source, err)
			}
			if err := linkArtifacts(thumbsDir, metadataDir, orig, album, relative); err != nil {
				return ui.Errorf("cannot link generated files of %s: %v", source, err)
			}
			count++
		}
	}
	if count == 0 {
		ui.Printf("No duplicate files found.\n")
	} else {
		ui.Printf("Eliminated %d duplicate file(s).\n", count)
	}
	return nil
}

// linkArtifacts links the duplicate's thumbnail, viewer images and metadata to
// the first copy's. _me always; the other sizes (_xl exists only for formats
// browsers cannot show) when the first copy has them.
func linkArtifacts(thumbsDir, metadataDir string, orig firstCopy, album, relative string) error {
	origThumb := filepath.Join(thumbsDir, orig.album, orig.relative+".webp")
	dupThumb := filepath.Join(thumbsDir, album, relative+".webp")
	pairs := [][2]string{
		{origThumb, dupThumb},
		{strings.TrimSuffix(origThumb, ".webp") + "_me.webp", strings.TrimSuffix(dupThumb, ".webp") + "_me.webp"},
	}
	for _, v := range []string{"xs", "sm", "la", "xl"} {
		o := strings.TrimSuffix(origThumb, ".webp") + "_" + v + ".webp"
		if info, err := os.Stat(o); err == nil && info.Mode().IsRegular() {
			pairs = append(pairs, [2]string{o, strings.TrimSuffix(dupThumb, ".webp") + "_" + v + ".webp"})
		}
	}
	pairs = append(pairs, [2]string{
		filepath.Join(metadataDir, orig.album, orig.relative+".json"),
		filepath.Join(metadataDir, album, relative+".json"),
	})
	for _, p := range pairs {
		if err := replaceWithHardlink(p[0], p[1]); err != nil {
			return err
		}
	}
	return nil
}
