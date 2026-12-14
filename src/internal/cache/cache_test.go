package cache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hsiliev/photina/src/internal/testutil"
)

func TestOriginalRelative(t *testing.T) {
	for in, want := range map[string]string{
		"A/x.jpg.webp":     "A/x.jpg",
		"A/x.jpg_me.webp":  "A/x.jpg",
		"A/x.jpg_xs.webp":  "A/x.jpg",
		"A/x.jpg_sm.webp":  "A/x.jpg",
		"A/x.jpg_la.webp":  "A/x.jpg",
		"A/x.jpg_xl.webp":  "A/x.jpg",
		"A/x.avi.web.mp4":  "A/x.avi",
		"A/a_la.webp.webp": "A/a_la.webp",
		"A/pic.webp.webp":  "A/pic.webp",
	} {
		if got := OriginalRelative(in); got != want {
			t.Errorf("OriginalRelative(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanupThumbnailsKeepsExistingOriginals(t *testing.T) {
	testutil.Capture(t)
	root := t.TempDir()
	albums, thumbs := filepath.Join(root, "albums"), filepath.Join(root, "thumbs")
	testutil.Write(t, filepath.Join(albums, "Album", "keep.jpg"), "x")
	testutil.Write(t, filepath.Join(thumbs, "Album", "keep.jpg.webp"), "x")     // original exists, scan missed it
	testutil.Write(t, filepath.Join(thumbs, "Album", "gone.jpg.webp"), "x")     // original gone
	testutil.Write(t, filepath.Join(thumbs, "Deleted", "old.jpg.webp"), "x")    // album gone
	testutil.Write(t, filepath.Join(thumbs, "Album", "expected.jpg.webp"), "x") // expected
	expected := Set{filepath.Join(thumbs, "Album", "expected.jpg.webp"): {}}

	if !CleanupThumbnails(albums, thumbs, expected) {
		t.Fatal("cleanup refused")
	}
	if !testutil.Exists(filepath.Join(thumbs, "Album", "keep.jpg.webp")) {
		t.Error("a thumbnail whose original exists must be kept")
	}
	if !testutil.Exists(filepath.Join(thumbs, "Album", "expected.jpg.webp")) {
		t.Error("an expected thumbnail must be kept")
	}
	if testutil.Exists(filepath.Join(thumbs, "Album", "gone.jpg.webp")) || testutil.Exists(filepath.Join(thumbs, "Deleted")) {
		t.Error("stale thumbnails and empty directories must be removed")
	}
}

func TestCleanupRefusesWhenAlbumsDirectoryIsEmpty(t *testing.T) {
	_, stderr := testutil.Capture(t)
	root := t.TempDir()
	albums, thumbs := filepath.Join(root, "albums"), filepath.Join(root, "thumbs")
	if err := os.MkdirAll(albums, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(thumbs, "A", "x.jpg.webp"), "x")
	if CleanupThumbnails(albums, thumbs, Set{}) {
		t.Fatal("cleanup must refuse when the albums directory is empty")
	}
	if !strings.Contains(stderr.String(), "empty or unreadable") || !testutil.Exists(filepath.Join(thumbs, "A", "x.jpg.webp")) {
		t.Errorf("nothing may be removed; stderr: %s", stderr)
	}
}

func TestCleanupMetadata(t *testing.T) {
	testutil.Capture(t)
	root := t.TempDir()
	albums, meta := filepath.Join(root, "albums"), filepath.Join(root, "meta")
	testutil.Write(t, filepath.Join(albums, "Album", "here.jpg"), "x")
	testutil.Write(t, filepath.Join(meta, "Album", "here.jpg.json"), "[]")
	testutil.Write(t, filepath.Join(meta, "Album", "gone.jpg.json"), "[]")
	testutil.Write(t, filepath.Join(meta, "Album", "old.md5"), "x")
	testutil.Write(t, filepath.Join(meta, "Album", "md5sums.txt"), "x")
	if !CleanupMetadata(albums, meta, Set{filepath.Join(meta, "Album", "md5sums.txt"): {}}) {
		t.Fatal("cleanup refused")
	}
	if !testutil.Exists(filepath.Join(meta, "Album", "here.jpg.json")) || !testutil.Exists(filepath.Join(meta, "Album", "md5sums.txt")) {
		t.Error("metadata of existing originals and expected manifests must be kept")
	}
	if testutil.Exists(filepath.Join(meta, "Album", "gone.jpg.json")) || testutil.Exists(filepath.Join(meta, "Album", "old.md5")) {
		t.Error("stale metadata must be removed")
	}
}

func TestDeleteTree(t *testing.T) {
	testutil.Capture(t)
	root := filepath.Join(t.TempDir(), "cache")
	testutil.Write(t, filepath.Join(root, "Album & Friends", "f"), "x")
	testutil.Write(t, filepath.Join(root, "Keep", "f"), "x")
	if err := DeleteTree("thumbnails", root, "Album & Friends"); err != nil {
		t.Fatal(err)
	}
	if testutil.Exists(filepath.Join(root, "Album & Friends")) || !testutil.Exists(filepath.Join(root, "Keep", "f")) {
		t.Error("only the selected album may be deleted")
	}
	for _, bad := range []string{"../outside", "/abs", "..", ".", "a/../../b", "a/.."} {
		if err := DeleteTree("thumbnails", root, bad); err == nil {
			t.Errorf("target %q must be rejected", bad)
		}
	}
	if err := DeleteTree("thumbnails", root, "all"); err != nil || testutil.Exists(root) {
		t.Errorf("all must delete the tree: %v", err)
	}
	if err := DeleteTree("thumbnails", "/", "all"); err == nil {
		t.Error("the filesystem root must be refused")
	}
}
