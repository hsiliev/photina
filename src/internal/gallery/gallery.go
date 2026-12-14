// Package gallery generates the static gallery pages: the index with its
// album list and one HTML fragment per album, which the page loads when the
// album is opened. Fragments are shallow (an album's own photos plus one
// hidden record per immediate sub-album) and are reused while the album's md5
// manifest and its children's counts are unchanged.
package gallery

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/hsiliev/photina/src/internal/cache"
	"github.com/hsiliev/photina/src/internal/cksum"
	"github.com/hsiliev/photina/src/internal/media"
	"github.com/hsiliev/photina/src/internal/metadata"
	"github.com/hsiliev/photina/src/internal/ui"
)

// FragmentVersion identifies the fragment markup and NanoGallery options.
// Bump it when either changes; never lower it.
const FragmentVersion = 16

// Generator renders one gallery (admin or guest).
type Generator struct {
	Lib         media.Library
	Vis         media.Visibility
	AlbumsDir   string
	OutputDir   string
	ThumbsDir   string
	MetadataDir string
	ThumbSize   int
	DisplayMode string
	// Assets holds templates/ and assets/ (the embedded files).
	Assets fs.FS

	prefix        string
	fragmentDir   string
	indexTemplate string
	albumList     []string
	templates     map[string]string
}

var templateNames = []string{"album-start.html", "album-end.html", "album-child.html",
	"items-start.html", "items-end.html", "item.html", "item-with-metadata.html"}

// loadTemplates reads every gallery template once, without trailing newlines
// (as the Bash $(<file) did). The map is never written afterwards, so the
// goroutines that render nested albums can share it.
func (g *Generator) loadTemplates() error {
	g.templates = map[string]string{}
	for _, name := range templateNames {
		data, err := fs.ReadFile(g.Assets, "templates/gallery/"+name)
		if err != nil {
			return ui.Errorf("gallery template %s: %v", name, err)
		}
		g.templates[name] = strings.TrimRight(string(data), "\n")
	}
	return nil
}

func (g *Generator) render(name string, args ...string) string {
	return formatTemplate(g.templates[name], args...)
}

// Generate writes the gallery.
func (g *Generator) Generate() error {
	if err := g.loadTemplates(); err != nil {
		return err
	}
	g.prefix = "/" + filepath.Base(g.OutputDir)
	g.fragmentDir = filepath.Join(g.OutputDir, "albums")
	g.albumList = nil

	ui.Printf("Generating gallery in %s\n", g.OutputDir)
	if err := g.copyAssets(); err != nil {
		return err
	}
	if err := os.MkdirAll(g.fragmentDir, 0o755); err != nil {
		return ui.Errorf("cannot create %s: %v", g.fragmentDir, err)
	}
	g.cleanupStaleFragments()

	raw, err := fs.ReadFile(g.Assets, "templates/index.html.template")
	if err != nil {
		return ui.Errorf("gallery template: %v", err)
	}
	g.indexTemplate = strings.ReplaceAll(strings.TrimRight(string(raw), "\n"), "__THUMBNAIL_SIZE__", strconv.Itoa(g.ThumbSize))
	if !strings.Contains(g.indexTemplate, "__ALBUM_LIST__") {
		return ui.Errorf("gallery template is missing __ALBUM_LIST__")
	}
	ui.Printf("Writing gallery index skeleton\n")
	if err := g.writeIndex(); err != nil {
		return err
	}

	albums, err := media.ChildAlbums(g.AlbumsDir)
	if err != nil {
		return ui.Errorf("cannot list albums in %s: %v", g.AlbumsDir, err)
	}
	for _, album := range albums {
		if !g.Vis.IsVisible(album.Name) {
			continue
		}
		hasMedia := false
		if g.Vis.ContentAllowed(album.Name) {
			files, _ := g.findMedia(album.Path)
			hasMedia = len(files) > 0
		}
		if hasMedia {
			err = g.generateLeaf(album.Path, album.Name)
		} else {
			err = g.generateParent(album.Path, album.Name)
		}
		if err != nil {
			return err
		}
		if err := g.writeIndex(); err != nil {
			return err
		}
	}
	ui.Printf("Gallery generation complete\n")
	ui.Printf("Gallery written to %s\n", filepath.Join(g.OutputDir, "index.html"))
	return nil
}

func (g *Generator) copyAssets() error {
	dest := filepath.Join(g.OutputDir, "assets")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return ui.Errorf("cannot create %s: %v", dest, err)
	}
	return fs.WalkDir(g.Assets, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != "assets/favicon.png" && p != "assets/fonts" && !strings.HasPrefix(p, "assets/fonts/") {
			if d.IsDir() && p == "assets" {
				return nil
			}
			return fs.SkipDir
		}
		target := filepath.Join(g.OutputDir, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(g.Assets, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// writeAtomic writes data to a temporary file next to path and renames it.
func writeAtomic(p string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(p), ".tmp-")
	if err != nil {
		return err
	}
	name := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Rename(name, p)
}

// writeIndex renders the index with the album list collected so far. The
// marker is replaced by concatenation, never by a replacement that
// interprets "&".
func (g *Generator) writeIndex() error {
	prefix, suffix, _ := strings.Cut(g.indexTemplate, "__ALBUM_LIST__")
	html := prefix + strings.Join(g.albumList, ",") + suffix
	if err := writeAtomic(filepath.Join(g.OutputDir, "index.html"), []byte(html)); err != nil {
		return ui.Errorf("cannot write the gallery index: %v", err)
	}
	return nil
}

func (g *Generator) cleanupStaleFragments() {
	if info, err := os.Stat(g.fragmentDir); err != nil || !info.IsDir() {
		return
	}
	ui.Printf("Checking for stale gallery fragments in %s ...\n", g.fragmentDir)
	_ = filepath.WalkDir(g.fragmentDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".html") {
			return nil
		}
		rel := strings.TrimPrefix(p, g.fragmentDir+"/")
		album := strings.TrimSuffix(rel, ".html")
		if info, err := os.Stat(filepath.Join(g.AlbumsDir, album)); err == nil && info.IsDir() {
			return nil
		}
		ui.Printf("\tRemoving stale gallery fragment: %s (no such original album)\n", rel)
		_ = os.Remove(p)
		return nil
	})
	cache.RemoveEmptyDirs(g.fragmentDir)
}

// findMedia lists the media files directly inside dir, sorted byte-wise.
func (g *Generator) findMedia(dir string) ([]string, error) { return g.Lib.ListMedia(dir) }

func (g *Generator) countMedia(dir, rel string) int {
	if !g.Vis.ContentAllowed(rel) {
		return 0
	}
	files, _ := g.findMedia(dir)
	return len(files)
}

func (g *Generator) visibleChildren(dir, rel string) []media.Child {
	children, _ := media.ChildAlbums(dir)
	var out []media.Child
	for _, c := range children {
		if g.Vis.IsVisible(rel + "/" + c.Name) {
			out = append(out, c)
		}
	}
	return out
}

func (g *Generator) countChildAlbums(dir, rel string) int {
	return len(g.visibleChildren(dir, rel))
}

type childInfo struct {
	Name    string
	Path    string
	Albums  int
	Photos  int
	Preview string
}

// collectChildren makes one pass over the visible immediate children. The
// signature, the fragment's child records and the index entry all read the
// result, so they cannot drift apart. Previews are looked up only on request.
func (g *Generator) collectChildren(dir, rel string, previews bool) []childInfo {
	var out []childInfo
	for _, c := range g.visibleChildren(dir, rel) {
		crel := rel + "/" + c.Name
		ci := childInfo{
			Name: c.Name, Path: c.Path,
			Albums: g.countChildAlbums(c.Path, crel),
			Photos: g.countMedia(c.Path, crel),
		}
		if previews {
			ci.Preview = g.previewURL(c.Path, crel)
		}
		out = append(out, ci)
	}
	return out
}

// childrenSignature checksums the names and counts shown on the children's
// tiles. A fragment embeds its child records, so adding, removing, renaming or
// filling a child must invalidate it even when the album's own manifest is
// unchanged.
func childrenSignature(children []childInfo) string {
	var b strings.Builder
	for _, c := range children {
		fmt.Fprintf(&b, "%s:%d:%d\n", c.Name, c.Albums, c.Photos)
	}
	return cksum.String([]byte(b.String()))
}

func (g *Generator) manifestChecksum(rel string) (string, bool) {
	sum, err := cksum.File(filepath.Join(g.MetadataDir, rel, "md5sums.txt"))
	return sum, err == nil
}

// needsRegeneration is true when the fragment is missing or no longer
// matches the album's manifest and children.
func (g *Generator) needsRegeneration(dir, rel, fragmentPath string) bool {
	frag, err := os.ReadFile(fragmentPath)
	if err != nil {
		return true
	}
	if !bytes.Contains(frag, []byte(fmt.Sprintf("<!-- photina-fragment-version: %d -->", FragmentVersion))) {
		return true
	}
	sum, ok := g.manifestChecksum(rel)
	if !ok || !bytes.Contains(frag, []byte("<!-- photina-media-manifest: "+sum+" -->")) {
		return true
	}
	sig := childrenSignature(g.collectChildren(dir, rel, false))
	return !bytes.Contains(frag, []byte("<!-- photina-children: "+sig+" -->"))
}

// thumbnailURL builds /thumbnails/<escaped rel>?v=<mtime>; the version makes
// browsers refetch a regenerated thumbnail.
func (g *Generator) thumbnailURL(thumbPath, rel string) string {
	version := int64(0)
	if info, err := os.Stat(thumbPath); err == nil {
		version = info.ModTime().Unix()
	}
	return "/thumbnails/" + URLEscape(rel) + "?v=" + strconv.FormatInt(version, 10)
}

// previewURL is the thumbnail representing an album: album.jpg, else its
// first photo, else the preview of its first visible sub-album that has one.
func (g *Generator) previewURL(dir, rel string) string {
	if g.Vis.ContentAllowed(rel) {
		if cover := g.albumCover(dir); cover != "" {
			return g.thumbnailURL(filepath.Join(g.ThumbsDir, rel, cover+".webp"), rel+"/"+cover+".webp")
		}
		if files, _ := g.findMedia(dir); len(files) > 0 {
			name := filepath.Base(files[0])
			return g.thumbnailURL(filepath.Join(g.ThumbsDir, rel, name+".webp"), rel+"/"+name+".webp")
		}
	}
	for _, c := range g.visibleChildren(dir, rel) {
		if p := g.previewURL(c.Path, rel+"/"+c.Name); p != "" {
			return p
		}
	}
	return ""
}

func (g *Generator) albumCover(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var covers []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.EqualFold(e.Name(), "album.jpg") {
			covers = append(covers, e.Name())
		}
	}
	sort.Strings(covers)
	if len(covers) == 0 {
		return ""
	}
	return covers[0]
}

var takenAt = regexp.MustCompile(`^[0-9]{4}:[0-9]{2}:[0-9]{2}\s[0-9]{2}:[0-9]{2}:[0-9]{2}`)

type mediaItem struct {
	source string
	rel    string
	values metadata.Values
	key    string
}

// mediaByDate lists an album's photos oldest first by EXIF DateTimeOriginal;
// photos without a usable date come last. Ties keep path order.
func (g *Generator) mediaByDate(dir, rel string) []mediaItem {
	files, _ := g.findMedia(dir)
	items := make([]mediaItem, 0, len(files))
	for _, f := range files {
		r := strings.TrimPrefix(strings.TrimPrefix(f, dir), "/")
		values, _ := metadata.Read(filepath.Join(g.MetadataDir, rel, r+".json"))
		key := "9999:99:99 99:99:99"
		if takenAt.MatchString(values.DateTime) {
			key = values.DateTime
		}
		items = append(items, mediaItem{source: f, rel: r, values: values, key: key})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].key != items[j].key {
			return items[i].key < items[j].key
		}
		return items[i].source < items[j].source
	})
	return items
}

// renderMediaItem renders one NanoGallery item.
func (g *Generator) renderMediaItem(it mediaItem, rel string, index int) string {
	r := it.rel
	thumbPath := filepath.Join(g.ThumbsDir, rel, r+".webp")
	mediaURL := "/media/" + URLEscape(rel+"/"+r)
	base := strings.TrimSuffix(thumbPath, ".webp")
	meURL := g.thumbnailURL(base+"_me.webp", rel+"/"+r+"_me.webp")
	thumbURL := g.thumbnailURL(thumbPath, rel+"/"+r+".webp")
	title := path.Base(r)
	if i := strings.LastIndex(title, "."); i >= 0 {
		title = title[:i]
	}

	v := it.values
	model := v.Model
	if v.Make != "" && v.Make != model {
		model = v.Make + " " + model
	}
	location := ""
	if v.Latitude != "" && v.Longitude != "" {
		location = v.Latitude + ", " + v.Longitude
	}

	// "src" is the _me image; NanoGallery swaps in srcXS/SM/LA/XL by viewport
	// width when present. XL is the original when browsers can show its format
	// (also what downloadURL serves), else the converted _xl.webp.
	viewerURL := meURL
	var variants strings.Builder
	if !media.IsVideo(it.source) {
		for _, variant := range media.ViewerVariants(it.source) {
			if variant == "me" {
				continue
			}
			u := g.thumbnailURL(base+"_"+variant+".webp", rel+"/"+r+"_"+variant+".webp")
			fmt.Fprintf(&variants, `,"src%s":"%s"`, strings.ToUpper(variant), JSEscape(u))
		}
		if media.BrowserImage(it.source) {
			fmt.Fprintf(&variants, `,"srcXL":"%s"`, JSEscape(mediaURL))
		}
	} else if media.NeedsWebVideo(it.source) {
		viewerURL = g.thumbnailURL(base+".web.mp4", rel+"/"+r+".web.mp4")
	} else {
		viewerURL = mediaURL
	}

	js := JSEscape
	prefix := ""
	if index > 0 {
		prefix = ","
	}
	if v.Lens != "" || location != "" || model != "" || v.DateTime != "" || v.FocalLength != "" ||
		v.FNumber != "" || v.ISO != "" || v.Exposure != "" || v.Flash != "" {
		return prefix + g.render("item-with-metadata.html",
			js(thumbURL), js(viewerURL), variants.String(), js(mediaURL), js(title), js(model), js(v.DateTime),
			js(v.FocalLength), js(v.FNumber), js(v.ISO), js(v.Exposure), js(v.Flash), js(location), js(v.Lens))
	}
	// item.html has one placeholder fewer than item-with-metadata.html; with
	// no EXIF at all every field is empty anyway.
	return prefix + g.render("item.html",
		js(thumbURL), js(viewerURL), variants.String(), js(mediaURL), js(title), js(model), js(v.DateTime),
		js(v.FocalLength), js(v.FNumber), js(v.ISO), js(location))
}

// renderAlbum renders the fragment of one album.
func (g *Generator) renderAlbum(dir, rel string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<!-- photina-fragment-version: %d -->\n", FragmentVersion)
	if sum, ok := g.manifestChecksum(rel); ok {
		fmt.Fprintf(&b, "<!-- photina-media-manifest: %s -->\n", sum)
	} else {
		b.WriteString("<!-- photina-media-manifest: missing -->\n")
	}
	children := g.collectChildren(dir, rel, true)
	fmt.Fprintf(&b, "<!-- photina-children: %s -->\n", childrenSignature(children))

	// NanoGallery's XS (<480px) and SM (<992px) sizes follow the viewport.
	// Cap mobile sizes without enlarging thumbnails configured smaller.
	width := fmt.Sprintf("%d XS%d SM%d", g.ThumbSize, min(g.ThumbSize, 120), min(g.ThumbSize, 180))
	height := width
	switch g.DisplayMode {
	case "cascading":
		height = "auto"
	case "justified":
		width = "auto"
	}
	var items []mediaItem
	if g.Vis.ContentAllowed(rel) {
		items = g.mediaByDate(dir, rel)
	}

	b.WriteString(g.render("album-start.html"))
	for _, c := range children {
		childURL := URLEscape(rel + "/" + c.Name)
		b.WriteString(g.render("album-child.html", g.prefix+"/albums/"+childURL+".html",
			HTMLEscape(c.Preview), strconv.Itoa(c.Albums), strconv.Itoa(c.Photos), HTMLEscape(c.Name)))
	}
	if len(items) > 0 {
		sum, size := cksum.Sum([]byte(rel))
		id := fmt.Sprintf("gallery-%d-%d", sum, size)
		b.WriteString(g.render("items-start.html", id, id, width, height))
		for i, it := range items {
			b.WriteString(g.renderMediaItem(it, rel, i))
		}
		b.WriteString(g.render("items-end.html"))
	}
	b.WriteString(g.render("album-end.html"))
	return b.String()
}

// descendantPathsJSON is the JSON list body of every visible descendant album
// path of dir relative to it, for the page's search. The visibility check
// keeps names hidden from guests out of the guest index.
func (g *Generator) descendantPathsJSON(dir, rel string) string {
	base := strings.TrimSuffix(dir, "/")
	var paths []string
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != base {
			paths = append(paths, strings.TrimPrefix(p, base+"/"))
		}
		return nil
	})
	sort.Strings(paths)
	var out []string
	for _, p := range paths {
		if g.Vis.IsVisible(rel + "/" + p) {
			out = append(out, `"`+JSEscape(p)+`"`)
		}
	}
	return strings.Join(out, ",")
}

func (g *Generator) generateParent(dir, name string) error {
	ui.Printf("Generating album fragment: %s ...\n", name)
	preview := g.previewURL(dir, name)
	children := g.collectChildren(dir, name, true)
	var urls []string
	for _, c := range children {
		urls = append(urls, fmt.Sprintf(`{"title":"%s","thumbnail":"%s","albums":%d,"photos":%d,"url":"%s/albums/%s/%s.html"}`,
			JSEscape(c.Name), JSEscape(c.Preview), c.Albums, c.Photos, g.prefix,
			JSEscape(URLEscape(name)), JSEscape(URLEscape(c.Name))))
	}
	g.albumList = append(g.albumList, fmt.Sprintf(`{"title":"%s","thumbnail":"%s","albums":%d,"photos":0,"children":[%s],"paths":[%s]}`,
		JSEscape(name), JSEscape(preview), len(children), strings.Join(urls, ","), g.descendantPathsJSON(dir, name)))
	if err := g.writeIndex(); err != nil {
		return err
	}
	return g.writeNested(dir, name)
}

func (g *Generator) generateLeaf(dir, name string) error {
	ui.Printf("Generating album fragment: %s ...\n", name)
	fragmentRel := name + ".html"
	if err := g.ensureFragment(dir, name, filepath.Join(g.fragmentDir, fragmentRel)); err != nil {
		return err
	}
	preview := g.previewURL(dir, name)
	children := g.collectChildren(dir, name, false)
	g.albumList = append(g.albumList, fmt.Sprintf(`{"title":"%s","thumbnail":"%s","albums":%d,"photos":%d,"url":"%s/albums/%s","paths":[%s]}`,
		JSEscape(name), JSEscape(preview), len(children), g.countMedia(dir, name),
		g.prefix, URLEscape(fragmentRel), g.descendantPathsJSON(dir, name)))
	if err := g.writeIndex(); err != nil {
		return err
	}
	return g.writeNested(dir, name)
}

// ensureFragment renders the fragment unless the existing one is current.
func (g *Generator) ensureFragment(dir, rel, fragmentPath string) error {
	if !g.needsRegeneration(dir, rel, fragmentPath) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(fragmentPath), 0o755); err != nil {
		return ui.Errorf("cannot create %s: %v", filepath.Dir(fragmentPath), err)
	}
	if err := writeAtomic(fragmentPath, []byte(g.renderAlbum(dir, rel))); err != nil {
		return ui.Errorf("cannot write %s: %v", fragmentPath, err)
	}
	return nil
}

// writeNested generates the fragments of every visible descendant, a few
// albums at a time.
func (g *Generator) writeNested(dir, rel string) error {
	workers := min(runtime.NumCPU(), 5)
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first error
	for _, c := range g.visibleChildren(dir, rel) {
		crel := rel + "/" + c.Name
		sem <- struct{}{}
		wg.Add(1)
		go func(c media.Child, crel string) {
			defer wg.Done()
			err := g.generateNested(c.Path, crel)
			<-sem
			if err != nil {
				mu.Lock()
				if first == nil {
					first = err
				}
				mu.Unlock()
			}
		}(c, crel)
	}
	wg.Wait()
	return first
}

func (g *Generator) generateNested(dir, rel string) error {
	ui.Printf("Generating album fragment: %s ...\n", rel)
	if err := g.ensureFragment(dir, rel, filepath.Join(g.fragmentDir, filepath.FromSlash(rel)+".html")); err != nil {
		return err
	}
	return g.writeNested(dir, rel)
}
