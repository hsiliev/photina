package metadata

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hsiliev/photina/src/internal/media"
	"github.com/hsiliev/photina/src/internal/testutil"
)

func TestParseReadsGroupedTags(t *testing.T) {
	v := Parse([]byte(`[{"SourceFile":"x","ExifIFD:DateTimeOriginal":"2020:05:02 10:00:00","IFD0:Make":"Canon",
	"IFD0:Model":"EOS","ExifIFD:ExposureTime":0.004,"ExifIFD:FNumber":2.8,"ExifIFD:ISO":100,"ExifIFD:Flash":16,
	"GPS:GPSLatitude":41.5,"GPS:GPSLongitude":-2.25,"XMP-dc:Description":"Hello \"x\"","Composite:LensModel":null,
	"ExifIFD:FocalLength":false,"Other:ProfileDescription":"not me"}]`))
	want := Values{Description: `Hello "x"`, DateTime: "2020:05:02 10:00:00", Make: "Canon", Model: "EOS",
		Exposure: "0.004", FNumber: "2.8", ISO: "100", Flash: "16", Latitude: "41.5", Longitude: "-2.25"}
	if v != want {
		t.Errorf("Parse = %+v\nwant   %+v", v, want)
	}
}

func TestParseFirstMatchWinsAndBadInputIsEmpty(t *testing.T) {
	v := Parse([]byte(`[{"A:Model":"first","B:Model":"second","Model":"third"}]`))
	if v.Model != "first" {
		t.Errorf("Model = %q", v.Model)
	}
	for _, bad := range []string{"", "not json", "[]", "{}", `["x"]`} {
		if !Parse([]byte(bad)).Empty() {
			t.Errorf("Parse(%q) must be empty", bad)
		}
	}
	if _, ok := Read(filepath.Join(t.TempDir(), "missing.json")); ok {
		t.Error("a missing file is not read")
	}
}

func TestMD5LineEscapesLikeMd5sum(t *testing.T) {
	if got := MD5Line("abc", "a b.jpg"); got != "abc  a b.jpg\n" {
		t.Errorf("plain = %q", got)
	}
	if got := MD5Line("abc", "a\\b\nc"); got != "\\abc  a\\\\b\\nc\n" {
		t.Errorf("escaped = %q", got)
	}
}

func TestChecksumsNeedUpdate(t *testing.T) {
	root := t.TempDir()
	dir, meta := filepath.Join(root, "albums", "A"), filepath.Join(root, "meta")
	testutil.Write(t, filepath.Join(dir, "a.jpg"), "a")
	testutil.Write(t, filepath.Join(dir, "b.jpg"), "b")
	files := []string{filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg")}
	manifest := filepath.Join(meta, "A", "md5sums.txt")

	if !checksumsNeedUpdate("A", dir, meta, files) {
		t.Error("a missing manifest needs an update")
	}
	if err := writeChecksums("A", dir, meta, files); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(time.Hour)
	if err := os.Chtimes(manifest, old, old); err != nil {
		t.Fatal(err)
	}
	if checksumsNeedUpdate("A", dir, meta, files) {
		t.Error("a current manifest needs no update")
	}
	if !checksumsNeedUpdate("A", dir, meta, files[:1]) {
		t.Error("a manifest listing a removed file needs an update")
	}
	testutil.Write(t, filepath.Join(dir, "c.jpg"), "c")
	if !checksumsNeedUpdate("A", dir, meta, append(files, filepath.Join(dir, "c.jpg"))) {
		t.Error("a manifest missing a new file needs an update")
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(manifest, past, past); err != nil {
		t.Fatal(err)
	}
	if !checksumsNeedUpdate("A", dir, meta, files) {
		t.Error("a manifest older than a media file needs an update")
	}
}

func TestWriteChecksumsMatchesMd5sum(t *testing.T) {
	testutil.Capture(t)
	root := t.TempDir()
	dir, meta := filepath.Join(root, "A"), filepath.Join(root, "meta")
	testutil.Write(t, filepath.Join(dir, "x y.jpg"), "hello")
	if err := writeChecksums("A", dir, meta, []string{filepath.Join(dir, "x y.jpg")}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(meta, "A", "md5sums.txt"))
	if string(got) != "5d41402abc4b2a76b9719d911017c592  x y.jpg\n" {
		t.Errorf("manifest = %q", got)
	}
	if err := writeChecksums("A", dir, meta, []string{filepath.Join(dir, "missing.jpg")}); err == nil {
		t.Error("an unreadable file must fail the album")
	}
	if testutil.Exists(filepath.Join(meta, "A", "md5sums.txt.generating")) {
		t.Error("the temporary manifest must not stay")
	}
}

func TestUpdateWritesRecordsAndCleansStaleFiles(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("exiftool is not installed")
	}
	testutil.Capture(t)
	root := t.TempDir()
	albums, meta := filepath.Join(root, "albums"), filepath.Join(root, "meta")
	testutil.Write(t, filepath.Join(albums, "Album", "p.gif"), "GIF89a")
	testutil.Write(t, filepath.Join(meta, "Album", "gone.gif.json"), "[]")
	testutil.Write(t, filepath.Join(meta, "Deleted", "md5sums.txt"), "x")
	lib := media.NewLibrary([]string{"gif"}, nil)

	if err := Update(lib, albums, meta); err != nil {
		t.Fatal(err)
	}
	rec, err := os.ReadFile(filepath.Join(meta, "Album", "p.gif.json"))
	if err != nil || !strings.HasPrefix(string(rec), "[{") || !strings.HasSuffix(string(rec), "}]\n") {
		t.Fatalf("record = %q (%v)", rec, err)
	}
	if !testutil.Exists(filepath.Join(meta, "Album", "md5sums.txt")) {
		t.Error("the manifest is missing")
	}
	if testutil.Exists(filepath.Join(meta, "Album", "gone.gif.json")) || testutil.Exists(filepath.Join(meta, "Deleted")) {
		t.Error("stale metadata must be removed")
	}
	// A second run reuses the record and the manifest.
	stdout, _ := testutil.Capture(t)
	if err := Update(lib, albums, meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "no new files") || !strings.Contains(stdout.String(), "Checksums: unchanged") {
		t.Errorf("second run output: %s", stdout)
	}
}
