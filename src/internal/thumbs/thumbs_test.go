package thumbs

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hsiliev/photina/src/internal/media"
	"github.com/hsiliev/photina/src/internal/testutil"
)

func TestHuman(t *testing.T) {
	for in, want := range map[int64]string{0: "0B", 1023: "1023B", 1024: "1.0K", 1536: "1.5K",
		1048576: "1.0M", 5 * 1024 * 1024 * 1024: "5.0G"} {
		if got := Human(in); got != want {
			t.Errorf("Human(%d) = %s, want %s", in, got, want)
		}
	}
}

func TestGroup(t *testing.T) {
	for in, want := range map[string]string{
		"A/x.jpg.webp": "thumbnail", "A/x.jpg_xs.webp": "xs", "A/x.jpg_sm.webp": "sm", "A/x.jpg_me.webp": "me",
		"A/x.jpg_la.webp": "la", "A/x.tif_xl.webp": "xl", "A/x.avi.web.mp4": "video",
		"A/a_xs.webp.webp": "thumbnail", "A/x.jpg.generating.webp": "other", "A/x.video.jpg": "other", "A/notes.txt": "other",
	} {
		if got := Group(in); got != want {
			t.Errorf("Group(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestDiskUsageGroupsAndCountsHardLinksOnce(t *testing.T) {
	stdout, _ := testutil.Capture(t)
	dir := t.TempDir()
	testutil.Write(t, filepath.Join(dir, "A", "a.jpg.webp"), strings.Repeat("x", 5000))
	testutil.Write(t, filepath.Join(dir, "A", "a.jpg_xs.webp"), strings.Repeat("x", 5000))
	testutil.Write(t, filepath.Join(dir, "A", "b.jpg.generating.webp"), "x")
	if err := os.Link(filepath.Join(dir, "A", "a.jpg.webp"), filepath.Join(dir, "A", "copy.jpg.webp")); err != nil {
		t.Fatal(err)
	}
	if err := DiskUsage(dir, true); err != nil {
		t.Fatal(err)
	}
	out := stdout.String()
	row := func(group string, files int) string { return fmt.Sprintf("%-10s %10d", group, files) }
	for _, want := range []string{row("thumbnail", 2), row("xs", 1), row("other", 1), row("total", 4), "(1 hard-linked file(s) counted once in the disk usage)", "A/a.jpg_xs.webp"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestDeleteSizesKeepsEverythingElse(t *testing.T) {
	stdout, _ := testutil.Capture(t)
	dir := t.TempDir()
	for _, f := range []string{"p.jpg.webp", "p.jpg_xs.webp", "p.jpg_la.webp", "p.jpg_me.webp", "a_la.webp.webp", "v.avi.web.mp4"} {
		testutil.Write(t, filepath.Join(dir, "A", f), "x")
	}
	if err := DeleteSizes(dir, []string{"xs", "la"}, true); err != nil || !testutil.Exists(filepath.Join(dir, "A", "p.jpg_xs.webp")) {
		t.Fatalf("a dry run must delete nothing: %v", err)
	}
	if !strings.Contains(stdout.String(), "Would delete 1 xs file(s)") {
		t.Errorf("output: %s", stdout)
	}
	if err := DeleteSizes(dir, []string{"xs", "la"}, false); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"p.jpg_xs.webp", "p.jpg_la.webp"} {
		if testutil.Exists(filepath.Join(dir, "A", gone)) {
			t.Errorf("%s must be deleted", gone)
		}
	}
	for _, kept := range []string{"p.jpg.webp", "p.jpg_me.webp", "a_la.webp.webp", "v.avi.web.mp4"} {
		if !testutil.Exists(filepath.Join(dir, "A", kept)) {
			t.Errorf("%s must be kept", kept)
		}
	}
	if !ValidSize("xl") || ValidSize("huge") || ValidSize("") {
		t.Error("ValidSize")
	}
}

func TestCheckListsMissingOutputs(t *testing.T) {
	stdout, _ := testutil.Capture(t)
	root := t.TempDir()
	albums, thumbs := filepath.Join(root, "albums"), filepath.Join(root, "thumbs")
	testutil.Write(t, filepath.Join(albums, "Album", "photo.jpg"), "x")
	lib := media.NewLibrary([]string{"jpg"}, nil)
	if err := Check(lib, albums, thumbs); err == nil {
		t.Fatal("missing thumbnails must fail")
	}
	if !strings.Contains(stdout.String(), "Scanning album: Album\n") ||
		!strings.Contains(stdout.String(), "\tMissing thumbnail: Album/photo.jpg.webp") ||
		!strings.Contains(stdout.String(), "Album/photo.jpg_xs.webp") ||
		!strings.Contains(stdout.String(), "Checked 5 expected file(s) in 1 album(s)") ||
		!strings.Contains(stdout.String(), "5 missing thumbnail file(s)") {
		t.Errorf("output: %s", stdout)
	}
	for _, s := range []string{".webp", "_xs.webp", "_sm.webp", "_me.webp", "_la.webp"} {
		testutil.Write(t, filepath.Join(thumbs, "Album", "photo.jpg"+s), "x")
	}
	if err := Check(lib, albums, thumbs); err != nil {
		t.Errorf("complete outputs must pass: %v", err)
	}
}

func TestPendingAndExpectedFor(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "albums", "A")
	if !Pending(root, "A", dir, filepath.Join(dir, "p.jpg")) {
		t.Error("nothing generated yet")
	}
	for _, f := range ExpectedFor(root, "A", dir, filepath.Join(dir, "p.jpg")) {
		testutil.Write(t, f, "x")
	}
	if Pending(root, "A", dir, filepath.Join(dir, "p.jpg")) {
		t.Error("everything exists")
	}
}

func TestMagickArgsFollowTheDisplayMode(t *testing.T) {
	cascading := &Maker{ThumbSize: 250, MeSize: 1600, DisplayMode: "cascading"}
	args, temps := cascading.magickArgs("/t/p.jpg", "/a/p.jpg", 90)
	joined := strings.Join(args, " ")
	for _, want := range []string{"-thumbnail 250x -strip -quality 86 -write /t/p.jpg.generating.webp",
		"-thumbnail 800x> -strip -quality 90 -write /t/p.jpg_xs.generating.webp", "-thumbnail 1600x -strip", "-thumbnail 2400x>"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args lack %q:\n%s", want, joined)
		}
	}
	if len(temps) != 5 || temps[0] != "/t/p.jpg.generating.webp" {
		t.Errorf("temps = %v", temps)
	}
	grid := &Maker{ThumbSize: 250, MeSize: 1600, DisplayMode: "grid"}
	args, _ = grid.magickArgs("/t/p.jpg", "/a/p.jpg", 90)
	joined = strings.Join(args, " ")
	if !strings.Contains(joined, "250x250^ -gravity center -extent 250x250") || !strings.Contains(joined, "-thumbnail 1600x1600>") {
		t.Errorf("grid args: %s", joined)
	}
}

func TestMakeWritesEveryVariant(t *testing.T) {
	tool, err := ImageTool()
	if err != nil {
		t.Skip("ImageMagick is not installed")
	}
	testutil.Capture(t)
	root := t.TempDir()
	src := filepath.Join(root, "albums", "A", "p.jpg")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(tool, "-size", "3000x2000", "xc:red", src).CombinedOutput(); err != nil {
		t.Skipf("cannot create a test image: %v %s", err, out)
	}
	m := &Maker{Tool: tool, ThumbSize: 250, MeSize: 1600, DisplayMode: "cascading"}
	thumb := filepath.Join(root, "thumbs", "A", "p.jpg.webp")
	m.Make(src, thumb, "p.jpg")
	for _, f := range media.ExpectedFiles(src, thumb) {
		if info, err := os.Stat(f); err != nil || info.Size() == 0 {
			t.Errorf("%s missing or empty", f)
		}
	}
	// Corrupt media is skipped with a warning and leaves nothing behind.
	bad := filepath.Join(root, "albums", "A", "bad.jpg")
	testutil.Write(t, bad, "not an image")
	m.Make(bad, filepath.Join(root, "thumbs", "A", "bad.jpg.webp"), "bad.jpg")
	if testutil.Exists(filepath.Join(root, "thumbs", "A", "bad.jpg.webp")) || testutil.Exists(filepath.Join(root, "thumbs", "A", "bad.jpg.generating.webp")) {
		t.Error("unreadable media must not leave files")
	}
}
