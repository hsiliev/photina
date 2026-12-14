package images

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hsiliev/photina/src/internal/testutil"
)

const hashA = "11111111111111111111111111111111"

func TestCheckDuplicatesReportsSharedChecksums(t *testing.T) {
	stdout, _ := testutil.Capture(t)
	meta := t.TempDir()
	if err := CheckDuplicates(meta); err != nil || !strings.Contains(stdout.String(), "No md5sums.txt manifests found") {
		t.Fatalf("no manifests: %v %s", err, stdout)
	}
	testutil.Write(t, filepath.Join(meta, "Album1", "md5sums.txt"), hashA+"  photo.jpg\n"+"22222222222222222222222222222222  other.jpg\n")
	testutil.Write(t, filepath.Join(meta, "Album2", "md5sums.txt"), strings.ToUpper(hashA)+"  copy of photo.jpg\n")
	err := CheckDuplicates(meta)
	var exit interface{ Error() string } = err
	if err == nil {
		t.Fatal("duplicates must give a failing status")
	}
	_ = exit
	out := stdout.String()
	for _, want := range []string{"Duplicate MD5: " + hashA + " (2 files)", "  Album1/photo.jpg", "  Album2/copy of photo.jpg"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	testutil.Write(t, filepath.Join(meta, "Album2", "md5sums.txt"), "33333333333333333333333333333333  copy.jpg\n")
	stdout.Reset()
	if err := CheckDuplicates(meta); err != nil || !strings.Contains(stdout.String(), "No duplicate files found.") {
		t.Errorf("distinct files: %v %s", err, stdout)
	}
}

func TestEliminateDuplicatesHardLinksGeneratedFiles(t *testing.T) {
	stdout, _ := testutil.Capture(t)
	root := t.TempDir()
	albums, thumbs, meta := filepath.Join(root, "albums"), filepath.Join(root, "thumbs"), filepath.Join(root, "meta")
	testutil.Write(t, filepath.Join(albums, "Album1", "photo.jpg"), "same")
	testutil.Write(t, filepath.Join(albums, "Album2", "copy.jpg"), "same")
	testutil.Write(t, filepath.Join(meta, "Album1", "md5sums.txt"), hashA+"  photo.jpg\n")
	testutil.Write(t, filepath.Join(meta, "Album2", "md5sums.txt"), hashA+"  copy.jpg\n")
	for _, s := range []string{".webp", "_me.webp", "_xs.webp"} {
		testutil.Write(t, filepath.Join(thumbs, "Album1", "photo.jpg"+s), "first"+s)
		testutil.Write(t, filepath.Join(thumbs, "Album2", "copy.jpg"+s), "second"+s)
	}
	testutil.Write(t, filepath.Join(meta, "Album1", "photo.jpg.json"), "[first]")
	testutil.Write(t, filepath.Join(meta, "Album2", "copy.jpg.json"), "[second]")

	if err := EliminateDuplicates(albums, thumbs, meta); err != nil {
		t.Fatal(err)
	}
	same := func(a, b string) {
		t.Helper()
		x, _ := os.Stat(a)
		y, _ := os.Stat(b)
		if x == nil || y == nil || !os.SameFile(x, y) {
			t.Errorf("%s and %s must be hard links", a, b)
		}
	}
	same(filepath.Join(albums, "Album1", "photo.jpg"), filepath.Join(albums, "Album2", "copy.jpg"))
	same(filepath.Join(thumbs, "Album1", "photo.jpg.webp"), filepath.Join(thumbs, "Album2", "copy.jpg.webp"))
	same(filepath.Join(thumbs, "Album1", "photo.jpg_me.webp"), filepath.Join(thumbs, "Album2", "copy.jpg_me.webp"))
	same(filepath.Join(thumbs, "Album1", "photo.jpg_xs.webp"), filepath.Join(thumbs, "Album2", "copy.jpg_xs.webp"))
	same(filepath.Join(meta, "Album1", "photo.jpg.json"), filepath.Join(meta, "Album2", "copy.jpg.json"))
	if testutil.Exists(filepath.Join(thumbs, "Album2", "copy.jpg_la.webp")) {
		t.Error("variants the first copy lacks must not appear")
	}
	if !strings.Contains(stdout.String(), "Eliminated 1 duplicate file(s).") {
		t.Errorf("output: %s", stdout)
	}
}

func TestFixNamesRenamesNestedEntriesAndSkipsConflicts(t *testing.T) {
	_, stderr := testutil.Capture(t)
	root := t.TempDir()
	testutil.Write(t, filepath.Join(root, "Dir ", "photo. "), "x")
	testutil.Write(t, filepath.Join(root, "Dir ", "ok.jpg"), "x")
	testutil.Write(t, filepath.Join(root, "clash "), "x")
	testutil.Write(t, filepath.Join(root, "clash"), "x")
	testutil.Write(t, filepath.Join(root, "dots..."), "x")
	testutil.Write(t, filepath.Join(root, "empty.jpg"), "")

	err := FixNames(FixNamesOptions{Dir: root, DryRun: true, MaxLength: 100})
	if err == nil {
		t.Fatal("a skipped name must give a failing status")
	}
	if !testutil.Exists(filepath.Join(root, "Dir ")) || !testutil.Exists(filepath.Join(root, "empty.jpg")) {
		t.Fatal("a dry run must change nothing")
	}
	if err := FixNames(FixNamesOptions{Dir: root, MaxLength: 100}); err == nil {
		t.Fatal("the conflict must still fail")
	}
	for _, want := range []string{"Dir/photo", "Dir/ok.jpg", "clash", "dots"} {
		if !testutil.Exists(filepath.Join(root, want)) {
			t.Errorf("%s should exist", want)
		}
	}
	if !testutil.Exists(filepath.Join(root, "clash ")) {
		t.Error("the conflicting name must stay")
	}
	if testutil.Exists(filepath.Join(root, "empty.jpg")) {
		t.Error("empty files are deleted")
	}
	if !strings.Contains(stderr.String(), "target already exists; skipping") {
		t.Errorf("stderr: %s", stderr)
	}
}

func TestFixNamesIsQuietWhenNothingNeedsFixing(t *testing.T) {
	testutil.Capture(t)
	root := t.TempDir()
	testutil.Write(t, filepath.Join(root, "fine.jpg"), "x")
	if err := FixNames(FixNamesOptions{Dir: root, MaxLength: 100}); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestFixNamesReportsForbiddenCharacters(t *testing.T) {
	_, stderr := testutil.Capture(t)
	root := t.TempDir()
	testutil.Write(t, filepath.Join(root, "what?.jpg"), "x")
	testutil.Write(t, filepath.Join(root, "pipe|name.jpg"), "x")
	testutil.Write(t, filepath.Join(root, "map\uf022ped.jpg"), "x")
	if err := FixNames(FixNamesOptions{Dir: root, MaxLength: 100}); err == nil {
		t.Fatal("forbidden names must fail")
	}
	for _, want := range []string{"forbidden: " + filepath.Join(root, "what?.jpg"), "pipe|name.jpg", "map\uf022ped.jpg"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr lacks %q: %s", want, stderr)
		}
	}
}

func TestFixNamesReportsOnlyUnopenableMangledAliases(t *testing.T) {
	_, stderr := testutil.Capture(t)
	root := t.TempDir()
	testutil.Write(t, filepath.Join(root, "ABC123~1.JPG"), "x") // an accessible lookalike
	if err := FixNames(FixNamesOptions{Dir: root, MaxLength: 100}); err != nil {
		t.Errorf("an openable lookalike is fine: %v %s", err, stderr)
	}
}

func TestShortenName(t *testing.T) {
	long := strings.Repeat("абвгд", 10) // 50 characters
	got := shortenName(long+".jpg", false, 20)
	if !strings.HasSuffix(got, ".jpg") || !strings.Contains(got, "…") || len([]rune(got)) > 20 {
		t.Errorf("shortenName = %q", got)
	}
	if got := shortenName("short.jpg", false, 20); got != "short.jpg" {
		t.Errorf("a short name stays: %q", got)
	}
	if got := shortenName(strings.Repeat("a", 30)+".jpg", true, 20); len([]rune(got)) > 20 || !strings.Contains(got, "…") {
		t.Errorf("a long directory name is shortened: %q", got)
	}
	if got := shortenName(strings.Repeat("я", 140), false, 200); len(got) > 255 {
		t.Errorf("the result must fit 255 bytes: %d", len(got))
	}
}

func TestSplitByYear(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("exiftool is not installed")
	}
	stdout, stderr := testutil.Capture(t)
	root := t.TempDir()
	dir := filepath.Join(root, "staging")
	// exiftool reads dates from real files; a minimal JPEG gets its date via exiftool itself.
	for name, date := range map[string]string{"a.jpg": "2021:06:01 10:00:00", "b.jpg": "2023:01:02 03:04:05"} {
		testutil.Write(t, filepath.Join(dir, name), "\xff\xd8\xff\xd9")
		if out, err := exec.Command("exiftool", "-q", "-overwrite_original", "-DateTimeOriginal="+date, filepath.Join(dir, name)).CombinedOutput(); err != nil {
			t.Skipf("exiftool cannot write a test image: %v %s", err, out)
		}
	}
	testutil.Write(t, filepath.Join(dir, "undated.jpg"), "\xff\xd8\xff\xd9")
	testutil.Write(t, filepath.Join(dir, "notes.txt"), "x")
	testutil.Write(t, filepath.Join(dir, "Mixed.Jpg"), "\xff\xd8\xff\xd9")

	if err := SplitByYear(dir); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2021/a.jpg", "2023/b.jpg", "undated.jpg", "notes.txt", "Mixed.Jpg"} {
		if !testutil.Exists(filepath.Join(dir, want)) {
			t.Errorf("%s should exist", want)
		}
	}
	if !strings.Contains(stderr.String(), "no usable EXIF date; leaving in place") || !strings.Contains(stdout.String(), "Moved 2 image(s); skipped 1") {
		t.Errorf("stdout: %s stderr: %s", stdout, stderr)
	}
	if err := SplitByYear(filepath.Join(root, "missing")); err == nil {
		t.Error("a missing directory must fail")
	}
}
