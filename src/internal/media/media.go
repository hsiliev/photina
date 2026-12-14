// Package media knows which files are photos or videos, which generated
// files each one gets, and how albums and their media are discovered.
package media

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Ext returns the lower-case extension without the dot, or the whole base
// name when it has no dot (like the Bash ${name##*.}).
func Ext(path string) string {
	base := filepath.Base(path)
	if i := strings.LastIndex(base, "."); i >= 0 {
		base = base[i+1:]
	}
	return strings.ToLower(base)
}

// IsVideo reports whether browsers get a video player for the file. The list
// is fixed and does not follow VIDEO_EXTENSIONS.
func IsVideo(path string) bool {
	switch Ext(path) {
	case "mp4", "m4v", "mov", "mkv", "webm", "avi", "mpeg", "mpg", "ts", "mts":
		return true
	}
	return false
}

// NeedsWebVideo is true for videos other than MP4, which get a .web.mp4.
func NeedsWebVideo(path string) bool { return IsVideo(path) && Ext(path) != "mp4" }

// BrowserImage is true for image formats every current browser displays.
func BrowserImage(path string) bool {
	switch Ext(path) {
	case "jpg", "jpeg", "png", "gif", "webp", "avif", "bmp":
		return true
	}
	return false
}

// ViewerVariants lists the viewer images generated for a media file: videos
// only get "me", browser images xs/sm/me/la, other images also xl.
func ViewerVariants(path string) []string {
	switch {
	case IsVideo(path):
		return []string{"me"}
	case BrowserImage(path):
		return []string{"xs", "sm", "me", "la"}
	default:
		return []string{"xs", "sm", "me", "la", "xl"}
	}
}

// ExpectedFiles lists every generated file expected for source whose
// thumbnail is thumbnail (<name>.webp): the thumbnail, its viewer variants and
// the web video when one is needed.
func ExpectedFiles(source, thumbnail string) []string {
	base := strings.TrimSuffix(thumbnail, ".webp")
	files := []string{thumbnail}
	for _, v := range ViewerVariants(source) {
		files = append(files, base+"_"+v+".webp")
	}
	if NeedsWebVideo(source) {
		files = append(files, base+".web.mp4")
	}
	return files
}

// Library knows the configured media extensions.
type Library struct {
	Extensions []string // lower-case, without dots, images and videos
}

// NewLibrary builds a Library from the configured extension lists.
func NewLibrary(images, videos []string) Library {
	var exts []string
	for _, e := range append(append([]string{}, images...), videos...) {
		exts = append(exts, strings.ToLower(e))
	}
	return Library{Extensions: exts}
}

// IsMedia matches a file name against the extensions, case-insensitively
// (find -iname "*.ext").
func (l Library) IsMedia(name string) bool {
	lower := strings.ToLower(name)
	for _, e := range l.Extensions {
		if strings.HasSuffix(lower, "."+e) {
			return true
		}
	}
	return false
}

// ListMedia returns the full paths of the regular media files directly inside
// dir (symbolic links are not followed), sorted byte-wise.
func (l Library) ListMedia(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if e.Type().IsRegular() && l.IsMedia(e.Name()) {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}

// Albums returns every album directory below albumsDir as a path relative to
// it ("Top", "Top/Child"): each top-level directory (hidden ones excluded, as
// the shell glob did) followed by all its subdirectories, ordered by their
// byte-wise full path, where a top-level album sorts as "<path>/".
func Albums(albumsDir string) ([]string, error) {
	roots, err := os.ReadDir(albumsDir)
	if err != nil {
		return nil, err
	}
	var rootNames []string
	for _, r := range roots {
		if strings.HasPrefix(r.Name(), ".") {
			continue
		}
		if info, err := os.Stat(filepath.Join(albumsDir, r.Name())); err == nil && info.IsDir() {
			rootNames = append(rootNames, r.Name())
		}
	}
	sort.Strings(rootNames)
	var names []string
	for _, root := range rootNames {
		paths := []string{filepath.Join(albumsDir, root) + "/"}
		var walk func(dir string) error
		walk = func(dir string) error {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			for _, e := range entries {
				if e.IsDir() {
					child := filepath.Join(dir, e.Name())
					paths = append(paths, child)
					if err := walk(child); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if err := walk(filepath.Join(albumsDir, root)); err != nil {
			return nil, err
		}
		sort.Strings(paths)
		for _, p := range paths {
			names = append(names, strings.TrimSuffix(strings.TrimPrefix(p, albumsDir+"/"), "/"))
		}
	}
	return names, nil
}

var (
	dateName = regexp.MustCompile(`^([0-9]{4})[-_]([0-9]{1,2})[-_]([0-9]{1,2})([^0-9]|$)`)
	yearName = regexp.MustCompile(`^([0-9]{4})([^0-9]|$)`)
)

// Child is an immediate sub-album.
type Child struct {
	Name string
	Path string
}

// ChildAlbums lists the immediate sub-albums of dir in gallery order: albums
// named with a date (YYYY-MM-DD, YYYY_MM_DD or just YYYY) first, newest
// first, then every other album in ascending byte order. This order is final;
// nothing downstream re-sorts albums.
func ChildAlbums(dir string) ([]Child, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var dated, ordinary []string
	byRecord := map[string]Child{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		c := Child{Name: e.Name(), Path: filepath.Join(dir, e.Name())}
		if m := dateName.FindStringSubmatch(c.Name); m != nil {
			year, _ := strconv.Atoi(m[1])
			month, _ := strconv.Atoi(m[2])
			day, _ := strconv.Atoi(m[3])
			if month >= 1 && month <= 12 && day >= 1 && day <= 31 {
				rec := strconv.FormatInt(int64(year)*10000+int64(month)*100+int64(day), 10)
				rec = strings.Repeat("0", 8-len(rec)) + rec + "\t" + c.Name + "\t" + c.Path
				dated = append(dated, rec)
				byRecord[rec] = c
			} else {
				rec := c.Name + "\t" + c.Path
				ordinary = append(ordinary, rec)
				byRecord[rec] = c
			}
		} else if m := yearName.FindStringSubmatch(c.Name); m != nil {
			rec := m[1] + "000000\t" + c.Name + "\t" + c.Path
			dated = append(dated, rec)
			byRecord[rec] = c
		} else {
			rec := c.Name + "\t" + c.Path
			ordinary = append(ordinary, rec)
			byRecord[rec] = c
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dated)))
	sort.Strings(ordinary)
	out := make([]Child, 0, len(entries))
	for _, r := range dated {
		out = append(out, byRecord[r])
	}
	for _, r := range ordinary {
		out = append(out, byRecord[r])
	}
	return out, nil
}

// Visibility decides which albums a gallery shows. An empty Allowed list
// shows everything (the admin gallery); otherwise an album is visible when it
// is an allowed album, inside one, or on the way to one.
type Visibility struct{ Allowed []string }

// IsVisible reports whether the album (relative path) appears in the gallery.
func (v Visibility) IsVisible(rel string) bool {
	if len(v.Allowed) == 0 {
		return true
	}
	for _, a := range v.Allowed {
		if a == rel || strings.HasPrefix(a, rel+"/") || strings.HasPrefix(rel, a+"/") {
			return true
		}
	}
	return false
}

// ContentAllowed reports whether the album's own photos may be shown.
func (v Visibility) ContentAllowed(rel string) bool {
	if len(v.Allowed) == 0 {
		return true
	}
	for _, a := range v.Allowed {
		if a == rel || strings.HasPrefix(rel, a+"/") {
			return true
		}
	}
	return false
}
