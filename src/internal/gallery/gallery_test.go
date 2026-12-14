package gallery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/hsiliev/photina/src/internal/media"
	"github.com/hsiliev/photina/src/internal/testutil"
)

// assets is a minimal template set with the same placeholders as the real one.
func assets() fstest.MapFS {
	return fstest.MapFS{
		"templates/index.html.template":             {Data: []byte("<html>size=__THUMBNAIL_SIZE__ list=[__ALBUM_LIST__]</html>\n")},
		"templates/gallery/album-start.html":        {Data: []byte("<div class=\"album-fragment\">\n")},
		"templates/gallery/album-end.html":          {Data: []byte("</div>\n")},
		"templates/gallery/album-child.html":        {Data: []byte("<div class=\"album-child\" hidden data-url=\"%s\" data-thumb=\"%s\" data-albums=\"%s\" data-photos=\"%s\" data-title=\"%s\"></div>\n")},
		"templates/gallery/items-start.html":        {Data: []byte("<div id=\"%s\"></div><script>$(\"#%s\").nanogallery2({w:\"%s\",h:\"%s\",x:\"\\\\\",items:[\n")},
		"templates/gallery/items-end.html":          {Data: []byte("]});</script>\n")},
		"templates/gallery/item.html":               {Data: []byte("{\"srct\":\"%s\",\"src\":\"%s\"%s,\"downloadURL\":\"%s\",\"title\":\"%s\"}\n")},
		"templates/gallery/item-with-metadata.html": {Data: []byte("{\"srct\":\"%s\",\"src\":\"%s\"%s,\"downloadURL\":\"%s\",\"title\":\"%s\",\"exifModel\":\"%s\",\"exifTime\":\"%s\"}\n")},
		"assets/favicon.png":                        {Data: []byte("png")},
		"assets/fonts/fonts.css":                    {Data: []byte("css")},
	}
}

type fixture struct {
	t                          *testing.T
	root, albums, thumbs, meta string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	testutil.Capture(t)
	root := t.TempDir()
	return &fixture{t: t, root: root, albums: filepath.Join(root, "albums"),
		thumbs: filepath.Join(root, "thumbs"), meta: filepath.Join(root, "meta")}
}

// photo adds a photo with its generated thumbnails and an md5 manifest line.
func (f *fixture) photo(album, name string) {
	f.t.Helper()
	testutil.Write(f.t, filepath.Join(f.albums, album, name), "image")
	for _, suffix := range []string{".webp", "_xs.webp", "_sm.webp", "_me.webp", "_la.webp"} {
		testutil.Write(f.t, filepath.Join(f.thumbs, album, name+suffix), "t")
	}
	manifest := filepath.Join(f.meta, album, "md5sums.txt")
	old, _ := os.ReadFile(manifest)
	testutil.Write(f.t, manifest, string(old)+"d41d8cd98f00b204e9800998ecf8427e  "+name+"\n")
}

func (f *fixture) exif(album, name, json string) {
	testutil.Write(f.t, filepath.Join(f.meta, album, name+".json"), json)
}

func (f *fixture) generate(vis media.Visibility, target string) *Generator {
	f.t.Helper()
	g := &Generator{
		Lib: media.NewLibrary([]string{"jpg", "tif"}, []string{"mp4", "avi"}), Vis: vis,
		AlbumsDir: f.albums, OutputDir: filepath.Join(f.root, "out", target),
		ThumbsDir: f.thumbs, MetadataDir: f.meta, ThumbSize: 250, DisplayMode: "cascading", Assets: assets(),
	}
	if err := g.Generate(); err != nil {
		f.t.Fatal(err)
	}
	return g
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEscapes(t *testing.T) {
	if got := URLEscape(`A & B #1? "q" 'x' 100%`); got != "A%20%26%20B%20%231%3F%20%22q%22%20%27x%27%20100%25" {
		t.Errorf("URLEscape = %q", got)
	}
	if got := JSEscape("a\"b\\c\nd\re"); got != `a\"b\\c\nd\re` {
		t.Errorf("JSEscape = %q", got)
	}
	if got := HTMLEscape(`<a href="x">&'`); got != "&lt;a href=&quot;x&quot;&gt;&amp;&#39;" {
		t.Errorf("HTMLEscape = %q", got)
	}
	if got := formatTemplate(`a="%s" \\ \" %s %%`, "1"); got != `a="1" \ " `+` %` {
		t.Errorf("formatTemplate = %q", got)
	}
}

func TestShallowFragmentsAndIndexCounts(t *testing.T) {
	f := newFixture(t)
	f.photo("Top", "root.jpg")
	f.photo("Top/Level1", "middle.jpg")
	f.photo("Top/Level1/Level2", "deep.jpg")
	g := f.generate(media.Visibility{}, "admin")

	top := read(t, filepath.Join(g.OutputDir, "albums", "Top.html"))
	if strings.Contains(top, "<details") || strings.Contains(top, "deep.jpg") {
		t.Error("a fragment must not embed descendants")
	}
	if !strings.Contains(top, `data-url="/admin/albums/Top/Level1.html"`) ||
		!strings.Contains(top, `data-albums="1" data-photos="1"`) {
		t.Errorf("the child record needs its URL and counts:\n%s", top)
	}
	if !strings.Contains(top, "root.jpg") {
		t.Error("the album's own photo is missing")
	}
	for _, rel := range []string{"Top/Level1.html", "Top/Level1/Level2.html"} {
		if !testutil.Exists(filepath.Join(g.OutputDir, "albums", rel)) {
			t.Errorf("fragment %s was not written", rel)
		}
	}
	index := read(t, filepath.Join(g.OutputDir, "index.html"))
	if !strings.Contains(index, `"title":"Top"`) || !strings.Contains(index, `"albums":1,"photos":1`) ||
		!strings.Contains(index, `"url":"/admin/albums/Top.html"`) || !strings.Contains(index, "size=250") {
		t.Errorf("index: %s", index)
	}
	if !testutil.Exists(filepath.Join(g.OutputDir, "assets", "fonts", "fonts.css")) {
		t.Error("assets were not copied")
	}
}

func TestIndexKeepsAmpersandsAndNeverReinsertsTheMarker(t *testing.T) {
	f := newFixture(t)
	f.photo("Sub & Co/Kid", "a.jpg") // preview URL comes from the nested album
	g := f.generate(media.Visibility{}, "admin")
	index := read(t, filepath.Join(g.OutputDir, "index.html"))
	if !strings.Contains(index, `"title":"Sub & Co"`) || strings.Contains(index, "__ALBUM_LIST__") {
		t.Errorf("index: %s", index)
	}
	if !strings.Contains(index, "Sub%20%26%20Co/Kid/a.jpg.webp") {
		t.Errorf("the parent preview must come from the nested album with %%26: %s", index)
	}
}

func TestMissingListMarkerFails(t *testing.T) {
	f := newFixture(t)
	a := assets()
	a["templates/index.html.template"] = &fstest.MapFile{Data: []byte("<html></html>")}
	g := &Generator{Lib: media.NewLibrary([]string{"jpg"}, nil), AlbumsDir: f.albums, OutputDir: filepath.Join(f.root, "o"),
		ThumbsDir: f.thumbs, MetadataDir: f.meta, ThumbSize: 250, DisplayMode: "cascading", Assets: a}
	_ = os.MkdirAll(f.albums, 0o755)
	if err := g.Generate(); err == nil || !strings.Contains(err.Error(), "__ALBUM_LIST__") {
		t.Errorf("err = %v", err)
	}
}

func TestFragmentIsReusedUntilTheManifestChanges(t *testing.T) {
	f := newFixture(t)
	f.photo("Album", "photo1.jpg")
	g := f.generate(media.Visibility{}, "admin")
	frag := filepath.Join(g.OutputDir, "albums", "Album.html")
	if !strings.Contains(read(t, frag), "photo1.jpg") {
		t.Fatal("photo1 missing")
	}

	// Unchanged: the fragment file is left alone.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(frag, old, old); err != nil {
		t.Fatal(err)
	}
	f.generate(media.Visibility{}, "admin")
	if info, _ := os.Stat(frag); !info.ModTime().Equal(old.Truncate(time.Second)) && info.ModTime().After(old.Add(time.Minute)) {
		t.Error("an unchanged fragment must be reused")
	}

	// A new photo and a new manifest regenerate it.
	f.photo("Album", "photo2.jpg")
	f.generate(media.Visibility{}, "admin")
	if got := read(t, frag); !strings.Contains(got, "photo2.jpg") {
		t.Errorf("the changed manifest must regenerate the fragment:\n%s", got)
	}
}

func TestChildChangeInvalidatesTheParentFragment(t *testing.T) {
	f := newFixture(t)
	f.photo("Parent", "own.jpg")
	f.photo("Parent/Child1", "a.jpg")
	g := f.generate(media.Visibility{}, "admin")
	parent := filepath.Join(g.OutputDir, "albums", "Parent.html")
	if !strings.Contains(read(t, parent), `data-photos="1"`) {
		t.Fatal("child count missing")
	}
	f.photo("Parent/Child1", "b.jpg")
	f.photo("Parent/Child2", "c.jpg")
	f.generate(media.Visibility{}, "admin")
	got := read(t, parent)
	if !strings.Contains(got, `data-photos="2"`) || !strings.Contains(got, "Child2") {
		t.Errorf("the parent's own manifest did not change but its child records must:\n%s", got)
	}
}

func TestGuestOnlySeesAllowedAlbums(t *testing.T) {
	f := newFixture(t)
	f.photo("Greece/Allowed", "a.jpg")
	f.photo("Greece/Hidden", "secret.jpg")
	f.photo("Private", "p.jpg")
	g := f.generate(media.Visibility{Allowed: []string{"Greece/Allowed"}}, "guest")
	index := read(t, filepath.Join(g.OutputDir, "index.html"))
	for _, hidden := range []string{"Hidden", "Private", "secret.jpg"} {
		if strings.Contains(index, hidden) {
			t.Errorf("the guest index leaks %q: %s", hidden, index)
		}
	}
	if !strings.Contains(index, `"paths":["Allowed"]`) || !strings.Contains(index, "Greece/Allowed/a.jpg.webp") {
		t.Errorf("guest index: %s", index)
	}
	// Greece has no photos of its own, so the index lists its children and only
	// the allowed one has a fragment.
	if !testutil.Exists(filepath.Join(g.OutputDir, "albums", "Greece", "Allowed.html")) {
		t.Error("the allowed album needs its fragment")
	}
	if testutil.Exists(filepath.Join(g.OutputDir, "albums", "Private.html")) ||
		testutil.Exists(filepath.Join(g.OutputDir, "albums", "Greece", "Hidden.html")) {
		t.Error("fragments of hidden albums must not exist")
	}
}

func TestViewerSourcesPerBreakpoint(t *testing.T) {
	f := newFixture(t)
	f.photo("Album", "a.jpg")
	testutil.Write(t, filepath.Join(f.albums, "Album", "b.tif"), "tif")
	for _, s := range []string{".webp", "_xs.webp", "_sm.webp", "_me.webp", "_la.webp", "_xl.webp"} {
		testutil.Write(t, filepath.Join(f.thumbs, "Album", "b.tif"+s), "t")
	}
	testutil.Write(t, filepath.Join(f.albums, "Album", "v.avi"), "video")
	for _, s := range []string{".webp", "_me.webp", ".web.mp4"} {
		testutil.Write(t, filepath.Join(f.thumbs, "Album", "v.avi"+s), "t")
	}
	testutil.Write(t, filepath.Join(f.albums, "Album", "m.mp4"), "video")
	g := f.generate(media.Visibility{}, "admin")
	frag := read(t, filepath.Join(g.OutputDir, "albums", "Album.html"))
	for _, want := range []string{
		`"srcXS":"/thumbnails/Album/a.jpg_xs.webp`, `"srcLA":"/thumbnails/Album/a.jpg_la.webp`,
		`"srcXL":"/media/Album/a.jpg"`,             // browsers show the original
		`"srcXL":"/thumbnails/Album/b.tif_xl.webp`, // a converted copy
		`"src":"/thumbnails/Album/v.avi.web.mp4`,   // non-MP4 video plays the web copy
		`"src":"/media/Album/m.mp4"`,               // MP4 plays as it is
	} {
		if !strings.Contains(frag, want) {
			t.Errorf("fragment lacks %s:\n%s", want, frag)
		}
	}
	if strings.Contains(frag, `"srcXS":"/thumbnails/Album/v.avi`) {
		t.Error("videos only get the single viewer source")
	}
}

func TestPhotosAreOrderedByExifDate(t *testing.T) {
	f := newFixture(t)
	for _, n := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		f.photo("Album", n)
	}
	f.exif("Album", "a.jpg", `[{"ExifIFD:DateTimeOriginal":"2020:05:02 10:00:00","IFD0:Model":"Cam"}]`)
	f.exif("Album", "b.jpg", `[{"ExifIFD:DateTimeOriginal":"2019:01:01 08:00:00"}]`)
	// c.jpg has no metadata: it goes last.
	g := f.generate(media.Visibility{}, "admin")
	frag := read(t, filepath.Join(g.OutputDir, "albums", "Album.html"))
	b, a, c := strings.Index(frag, `"title":"b"`), strings.Index(frag, `"title":"a"`), strings.Index(frag, `"title":"c"`)
	if !(b < a && a < c) {
		t.Errorf("order b,a,c expected; positions %d %d %d", b, a, c)
	}
	if !strings.Contains(frag, `"exifModel":"Cam","exifTime":"2020:05:02 10:00:00"`) {
		t.Errorf("metadata fields missing: %s", frag)
	}
}

func TestStaleFragmentsAreRemoved(t *testing.T) {
	f := newFixture(t)
	f.photo("Keep", "a.jpg")
	g := f.generate(media.Visibility{}, "admin")
	testutil.Write(t, filepath.Join(g.OutputDir, "albums", "Gone.html"), "x")
	testutil.Write(t, filepath.Join(g.OutputDir, "albums", "Gone2", "Sub.html"), "x")
	f.generate(media.Visibility{}, "admin")
	if testutil.Exists(filepath.Join(g.OutputDir, "albums", "Gone.html")) || testutil.Exists(filepath.Join(g.OutputDir, "albums", "Gone2")) {
		t.Error("fragments of deleted albums and their empty directories must be removed")
	}
}

func TestAlbumCoverIsThePreview(t *testing.T) {
	f := newFixture(t)
	f.photo("Album", "z.jpg")
	f.photo("Album", "Album.JPG")
	g := f.generate(media.Visibility{}, "admin")
	index := read(t, filepath.Join(g.OutputDir, "index.html"))
	if !strings.Contains(index, "/thumbnails/Album/Album.JPG.webp") {
		t.Errorf("album.jpg must be the cover: %s", index)
	}
}

func TestDescendantPathsAreSortedAndCoverEveryDepth(t *testing.T) {
	f := newFixture(t)
	f.photo("A/b/c", "x.jpg")
	f.photo("A/a b", "y.jpg")
	g := f.generate(media.Visibility{}, "admin")
	index := read(t, filepath.Join(g.OutputDir, "index.html"))
	if !strings.Contains(index, `"paths":["a b","b","b/c"]`) {
		t.Errorf("paths: %s", index)
	}
}
