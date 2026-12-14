package images

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/hsiliev/photina/src/internal/ui"
)

// splitExtensions are the image extensions split-by-year handles; like the
// original, only all-lower-case and all-upper-case spellings match.
var splitExtensions = strings.Fields("jpg jpeg png gif webp bmp tif tiff avif heic heif")

func isSplitImage(name string) bool {
	i := strings.LastIndex(name, ".")
	ext := name
	if i >= 0 {
		ext = name[i+1:]
	}
	for _, e := range splitExtensions {
		if ext == e || ext == strings.ToUpper(e) {
			return true
		}
	}
	return false
}

var year4 = regexp.MustCompile(`^[0-9]{4}$`)

// exifYear returns the first usable year among DateTimeOriginal (the date
// the picture was taken), CreateDate and CreationDate.
func exifYear(file string) (string, bool) {
	out, err := exec.Command("exiftool", "-q", "-q", "-s3", "-d", "%Y",
		"-DateTimeOriginal", "-CreateDate", "-CreationDate", "--", file).Output()
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if year4.MatchString(line) {
			return line, true
		}
	}
	return "", false
}

// SplitByYear moves the images directly inside dir into YYYY subdirectories
// by EXIF date. Years are looked up in parallel; files move in name order, and
// a same-named file already in a year directory is overwritten.
func SplitByYear(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ui.Errorf("directory does not exist: %s", dir)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return ui.Errorf("directory does not exist: %s", dir)
	}
	if !info.IsDir() {
		return ui.Errorf("not a directory: %s", dir)
	}
	if _, err := exec.LookPath("exiftool"); err != nil {
		return ui.Errorf("exiftool is required")
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return ui.Errorf("cannot read %s: %v", abs, err)
	}
	var files []string
	for _, e := range entries {
		if e.Type().IsRegular() && isSplitImage(e.Name()) {
			files = append(files, filepath.Join(abs, e.Name()))
		}
	}
	sort.Strings(files)

	years := make([]string, len(files))
	found := make([]bool, len(files))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				years[i], found[i] = exifYear(files[i])
			}
		}()
	}
	for i := range files {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	moved, skipped := 0, 0
	for i, file := range files {
		if !found[i] {
			ui.Warnf("no usable EXIF date; leaving in place: %s", file)
			skipped++
			continue
		}
		yearDir := filepath.Join(abs, years[i])
		if err := os.MkdirAll(yearDir, 0o755); err != nil {
			return ui.Errorf("cannot create %s: %v", yearDir, err)
		}
		dest := filepath.Join(yearDir, filepath.Base(file))
		if st, err := os.Stat(dest); err == nil && st.IsDir() {
			return ui.Errorf("destination is a directory: %s", dest)
		}
		if err := os.Rename(file, dest); err != nil {
			return ui.Errorf("cannot move %s: %v", file, err)
		}
		ui.Printf("Moved: %s -> %s\n", file, dest)
		moved++
	}
	ui.Printf("Moved %d image(s); skipped %d image(s) without a usable EXIF year.\n", moved, skipped)
	return nil
}
