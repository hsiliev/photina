// Package metadata extracts EXIF metadata (through exiftool) and md5
// manifests for the media of each album and keeps them under METADATA_DIR:
// <album>/<file>.json and <album>/md5sums.txt.
package metadata

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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

// exiftoolChunk bounds the files handed to one exiftool run, well below the
// argument-length limit.
const exiftoolChunk = 500

// Update refreshes the metadata of every album and removes stale files.
func Update(lib media.Library, albumsDir, metadataDir string) error {
	ui.Printf("Updating metadata in %s\n", metadataDir)
	if err := os.MkdirAll(metadataDir, 0o755); err != nil {
		return ui.Errorf("cannot create %s: %v", metadataDir, err)
	}
	ui.Printf("Listing albums in %s ...\n", albumsDir)

	expected := cache.Set{}
	failed, err := scan.Albums(lib, albumsDir, func(name, dir string, files []string) error {
		for _, f := range files {
			expected[metadataPath(metadataDir, name, dir, f)] = struct{}{}
		}
		expected[filepath.Join(metadataDir, name, "md5sums.txt")] = struct{}{}
		return updateAlbum(name, dir, metadataDir, files)
	})
	if err != nil {
		return err
	}
	if len(failed) > 0 {
		scan.ReportFailed("metadata", failed)
		return ui.Errorf("metadata could not be updated for one or more albums")
	}
	if !cache.CleanupMetadata(albumsDir, metadataDir, expected) {
		return ui.Errorf("stale file cleanup was skipped because the albums directory looks empty")
	}
	ui.Printf("Metadata update complete\n")
	return nil
}

func metadataPath(metadataDir, album, albumDir, source string) string {
	rel := strings.TrimPrefix(strings.TrimPrefix(source, albumDir), "/")
	return filepath.Join(metadataDir, album, rel+".json")
}

type failure string

func (f failure) Error() string { return string(f) }

func updateAlbum(name, dir, metadataDir string, files []string) error {
	if err := extractEXIF(name, dir, metadataDir, files); err != nil {
		ui.Errf("\tMetadata: %v\n", err)
		return failure("EXIF metadata extraction failed (exiftool error above)")
	}
	if checksumsNeedUpdate(name, dir, metadataDir, files) {
		if err := writeChecksums(name, dir, metadataDir, files); err != nil {
			ui.Errf("\tChecksums: %v\n", err)
			return failure("md5 checksum generation failed (unreadable file?)")
		}
	} else {
		ui.Printf("\tChecksums: unchanged for %s (skipped)\n", name)
	}
	return nil
}

// extractEXIF runs exiftool once per chunk of files that have no .json record
// yet and writes one "[record]" file per media file.
func extractEXIF(name, dir, metadataDir string, files []string) error {
	var pending []string
	for _, f := range files {
		if _, err := os.Stat(metadataPath(metadataDir, name, dir, f)); err != nil {
			pending = append(pending, f)
		}
	}
	if len(pending) == 0 {
		ui.Printf("\tMetadata: no new files for %s\n", name)
		return nil
	}
	ui.Printf("\tMetadata: extracting EXIF from %d files in %s\n", len(pending), name)
	if err := os.MkdirAll(filepath.Join(metadataDir, name), 0o755); err != nil {
		return err
	}
	for start := 0; start < len(pending); start += exiftoolChunk {
		chunk := pending[start:min(start+exiftoolChunk, len(pending))]
		args := append([]string{"-j", "-G1", "-n", "-charset", "filename=utf8", "--"}, chunk...)
		var out bytes.Buffer
		cmd := exec.Command("exiftool", args...)
		cmd.Stdout = &out
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("EXIF extraction failed for %s: %w", name, err)
		}
		var records []json.RawMessage
		if err := json.Unmarshal(out.Bytes(), &records); err != nil {
			return fmt.Errorf("JSON conversion failed for %s: %w", name, err)
		}
		// exiftool answers in argument order, one record per file.
		if len(records) != len(chunk) {
			return fmt.Errorf("exiftool returned %d records for %d files in %s", len(records), len(chunk), name)
		}
		for i, rec := range records {
			var compact bytes.Buffer
			if err := json.Compact(&compact, rec); err != nil {
				return fmt.Errorf("JSON conversion failed for %s: %w", name, err)
			}
			path := metadataPath(metadataDir, name, dir, chunk[i])
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := writeAtomic(path, []byte("["+compact.String()+"]\n")); err != nil {
				return err
			}
		}
	}
	ui.Printf("\tMetadata: EXIF extraction complete for %s\n", name)
	return nil
}

func writeAtomic(path string, data []byte) error {
	tmp := strings.TrimSuffix(path, ".json") + ".generating.json"
	if !strings.HasSuffix(path, ".json") {
		tmp = path + ".generating"
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// MD5Line formats one manifest line exactly like md5sum: "hash  name", with
// a leading backslash and escaped backslashes and newlines in odd names.
func MD5Line(sum, name string) string {
	if strings.ContainsAny(name, "\\\n") {
		name = strings.ReplaceAll(strings.ReplaceAll(name, "\\", "\\\\"), "\n", "\\n")
		return "\\" + sum + "  " + name + "\n"
	}
	return sum + "  " + name + "\n"
}

func md5File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// writeChecksums hashes the album's media in parallel and writes md5sums.txt.
func writeChecksums(name, dir, metadataDir string, files []string) error {
	ui.Printf("\tChecksums: starting for %s\n", name)
	file := filepath.Join(metadataDir, name, "md5sums.txt")
	tmp := file + ".generating"
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	sums := make([]string, len(files))
	errs := make([]error, len(files))
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				sums[i], errs[i] = md5File(files[i])
			}
		}()
	}
	for i := range files {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	var buf bytes.Buffer
	for i, f := range files {
		if errs[i] != nil {
			return errs[i]
		}
		buf.WriteString(MD5Line(sums[i], strings.TrimPrefix(strings.TrimPrefix(f, dir), "/")))
	}
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		return err
	}
	ui.Printf("\tChecksums: completed for %s (%d records)\n", name, len(files))
	return nil
}

// checksumsNeedUpdate is true when the manifest is missing or malformed,
// lists different files than the album holds, or is older than a media file.
func checksumsNeedUpdate(name, dir, metadataDir string, files []string) bool {
	file := filepath.Join(metadataDir, name, "md5sums.txt")
	info, err := os.Stat(file)
	if err != nil {
		return true
	}
	f, err := os.Open(file)
	if err != nil {
		return true
	}
	defer f.Close()
	listed := map[string]struct{}{}
	lines := 0
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 34 || line[34:] == "" {
			return true
		}
		listed[line[34:]] = struct{}{}
		lines++
	}
	if scanner.Err() != nil {
		return true
	}
	// Every media file must be listed, and nothing else (equal counts).
	for _, f := range files {
		rel := strings.TrimPrefix(strings.TrimPrefix(f, dir), "/")
		if _, ok := listed[rel]; !ok {
			return true
		}
	}
	if lines != len(files) {
		return true
	}
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && st.ModTime().After(info.ModTime()) {
			return true
		}
	}
	return false
}

// Values are the EXIF fields the gallery shows for one media file.
type Values struct {
	Description, DateTime, Make, Model, Lens, Exposure, FNumber string
	ISO, FocalLength, Flash, Latitude, Longitude                string
}

// Empty is true when no metadata record was read.
func (v Values) Empty() bool { return v == Values{} }

// Read loads the fields from a metadata file. A missing or invalid file
// gives empty Values. Each field is the first entry of the record whose key is
// the tag or ends with ":"+tag (exiftool -G1 prefixes tags with their group),
// as text; null and false count as empty.
func Read(path string) (Values, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Values{}, false
	}
	return Parse(data), true
}

// Parse extracts Values from the JSON text of a metadata file.
func Parse(data []byte) Values {
	var records []json.RawMessage
	if json.Unmarshal(data, &records) != nil || len(records) == 0 {
		return Values{}
	}
	dec := json.NewDecoder(bytes.NewReader(records[0]))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return Values{}
	}
	type entry struct{ key, value string }
	var entries []entry
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			break
		}
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			break
		}
		entries = append(entries, entry{keyTok.(string), text(raw)})
	}
	find := func(tag string) string {
		for _, e := range entries {
			if e.key == tag || strings.HasSuffix(e.key, ":"+tag) {
				return e.value
			}
		}
		return ""
	}
	return Values{
		Description: find("Description"), DateTime: find("DateTimeOriginal"),
		Make: find("Make"), Model: find("Model"), Lens: find("LensModel"),
		Exposure: find("ExposureTime"), FNumber: find("FNumber"), ISO: find("ISO"),
		FocalLength: find("FocalLength"), Flash: find("Flash"),
		Latitude: find("GPSLatitude"), Longitude: find("GPSLongitude"),
	}
}

// text renders a JSON value like jq's tostring, with null and false empty.
func text(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	switch {
	case s == "null" || s == "false":
		return ""
	case strings.HasPrefix(s, `"`):
		var v string
		if json.Unmarshal(raw, &v) == nil {
			return v
		}
	case strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{"):
		var b bytes.Buffer
		if json.Compact(&b, raw) == nil {
			return b.String()
		}
	}
	return s
}
