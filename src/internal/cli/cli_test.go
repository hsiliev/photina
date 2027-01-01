package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hsiliev/photina/src/internal/testutil"
)

func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	out, errOut := testutil.Capture(t)
	code = Main(args, fstest.MapFS{})
	return code, out.String(), errOut.String()
}

// setup writes a private configuration file and points PHOTINA_CONFIG at it.
func setup(t *testing.T) (root string) {
	t.Helper()
	root = t.TempDir()
	conf := "ALBUMS_DIR='" + root + "/albums'\nTHUMBNAILS_DIR='" + root + "/thumbs'\nMETADATA_DIR='" + root + "/meta'\n" +
		"OUTPUT_DIR='" + root + "/out'\nIMAGE_EXTENSIONS=(jpg)\nVIDEO_EXTENSIONS=(mp4)\n"
	path := filepath.Join(root, "photina.conf")
	if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PHOTINA_CONFIG", path)
	t.Setenv("TMPDIR", root)
	return root
}

func TestUsageErrorsExitWithStatusTwo(t *testing.T) {
	for _, args := range [][]string{
		{}, {"bogus"}, {"thumbnails"}, {"thumbnails", "bogus"}, {"gallery", "update", "other"}, {"gallery", "delete"},
		{"thumbnails", "delete", "--size", "huge"}, {"thumbnails", "delete", "--size"}, {"thumbnails", "delete", "a", "b"},
		{"images", "duplicates"}, {"images", "split-by-year"}, {"metadata", "delete"},
		{"images", "fix-names", "a", "b"},
		{"thumbnails", "disk-usage", "--bogus"}, {"completion", "fish"},
		{"directory"}, {"directory", "layout"}, {"directory", "layout", "bogus"},
		{"directory", "layout", "create"}, {"directory", "layout", "create", "a", "b", "c"},
		{"directory", "layout", "cleanup", "a", "b"},
		{"update", "extra"},
	} {
		if code, _, stderr := run(t, args...); code != 2 || !strings.Contains(stderr, "sage") {
			t.Errorf("%v: code %d, stderr %q", args, code, stderr)
		}
	}
	if code, out, _ := run(t, "--help"); code != 0 || !strings.Contains(out, "photina thumbnails") && !strings.Contains(out, "thumbnails update") {
		t.Errorf("--help: %d %q", code, out)
	}
}

func TestMissingConfigurationIsAnError(t *testing.T) {
	t.Setenv("PHOTINA_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	if code, _, stderr := run(t, "thumbnails", "check"); code != 1 || !strings.Contains(stderr, "configuration file does not exist") {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
}

func TestThumbnailsAndMetadataDeleteAreIndependent(t *testing.T) {
	root := setup(t)
	for _, d := range []string{"thumbs", "meta"} {
		testutil.Write(t, filepath.Join(root, d, "A", "f"), "x")
		testutil.Write(t, filepath.Join(root, d, "B", "f"), "x")
	}
	if code, _, stderr := run(t, "metadata", "delete", "A"); code != 0 {
		t.Fatalf("code %d %s", code, stderr)
	}
	if testutil.Exists(filepath.Join(root, "meta", "A")) || !testutil.Exists(filepath.Join(root, "meta", "B", "f")) || !testutil.Exists(filepath.Join(root, "thumbs", "A", "f")) {
		t.Error("metadata delete must touch only that album's metadata")
	}
	if code, _, _ := run(t, "thumbnails", "delete", "all"); code != 0 || testutil.Exists(filepath.Join(root, "thumbs")) || !testutil.Exists(filepath.Join(root, "meta", "B", "f")) {
		t.Error("thumbnails delete all must keep the metadata")
	}
	if code, _, stderr := run(t, "metadata", "delete", "../x"); code != 1 || !strings.Contains(stderr, "must stay inside") {
		t.Errorf("traversal: %d %s", code, stderr)
	}
	if code, _, _ := run(t, "metadata", "delete", "all"); code != 0 || testutil.Exists(filepath.Join(root, "meta")) {
		t.Error("metadata delete all")
	}
}

func TestThumbnailsDeleteBySize(t *testing.T) {
	root := setup(t)
	for _, f := range []string{"p.jpg.webp", "p.jpg_xs.webp", "p.jpg_la.webp"} {
		testutil.Write(t, filepath.Join(root, "thumbs", "A", f), "x")
	}
	if code, out, _ := run(t, "thumbnails", "delete", "--dry-run", "--size", "xs,la"); code != 0 || !strings.Contains(out, "Would delete") || !testutil.Exists(filepath.Join(root, "thumbs", "A", "p.jpg_xs.webp")) {
		t.Errorf("dry run: %d %s", code, out)
	}
	if code, _, _ := run(t, "thumbnails", "delete", "--size", "xs", "--size", "la"); code != 0 {
		t.Fatal("delete failed")
	}
	if testutil.Exists(filepath.Join(root, "thumbs", "A", "p.jpg_xs.webp")) || !testutil.Exists(filepath.Join(root, "thumbs", "A", "p.jpg.webp")) {
		t.Error("only the chosen sizes may go")
	}
	if code, _, _ := run(t, "thumbnails", "delete", "--size", "xs", "A"); code != 2 {
		t.Error("--size cannot be combined with an album")
	}
}

func TestGalleryDelete(t *testing.T) {
	root := setup(t)
	testutil.Write(t, filepath.Join(root, "out", "admin", "index.html"), "x")
	testutil.Write(t, filepath.Join(root, "out", "guest", "index.html"), "x")
	if code, _, _ := run(t, "gallery", "delete", "admin"); code != 0 || testutil.Exists(filepath.Join(root, "out", "admin")) || !testutil.Exists(filepath.Join(root, "out", "guest", "index.html")) {
		t.Error("only the admin output may be deleted")
	}
	if code, out, _ := run(t, "gallery", "delete", "admin"); code != 0 || !strings.Contains(out, "gallery does not exist") {
		t.Errorf("repeat: %d %s", code, out)
	}
}

func TestCheckAndDiskUsageNeedAlbumsAndThumbnails(t *testing.T) {
	root := setup(t)
	if code, _, stderr := run(t, "thumbnails", "check"); code != 1 || !strings.Contains(stderr, "albums directory does not exist") {
		t.Errorf("check: %d %s", code, stderr)
	}
	if code, _, stderr := run(t, "thumbnails", "disk-usage"); code != 1 || !strings.Contains(stderr, "thumbnails directory does not exist") {
		t.Errorf("disk-usage: %d %s", code, stderr)
	}
	testutil.Write(t, filepath.Join(root, "albums", "A", "p.jpg"), "x")
	if code, out, _ := run(t, "thumbnails", "check"); code != 1 || !strings.Contains(out, "Missing thumbnail: A/p.jpg.webp") {
		t.Errorf("check: %d %s", code, out)
	}
}

func TestFixNamesDefaultsToAlbumsDir(t *testing.T) {
	root := setup(t)
	testutil.Write(t, filepath.Join(root, "albums", "Trip ", "p.jpg"), "x")
	// No DIRECTORY argument: fix-names must target ALBUMS_DIR from the config.
	if code, out, stderr := run(t, "images", "fix-names", "-n"); code != 0 || !strings.Contains(out, "Would rename 1") {
		t.Fatalf("dry-run default: code %d out=%s err=%s", code, out, stderr)
	}
	if testutil.Exists(filepath.Join(root, "albums", "Trip")) {
		t.Fatal("dry-run must not rename")
	}
	if code, _, stderr := run(t, "images", "fix-names"); code != 0 {
		t.Fatalf("rename default: code %d err=%s", code, stderr)
	}
	if testutil.Exists(filepath.Join(root, "albums", "Trip ")) || !testutil.Exists(filepath.Join(root, "albums", "Trip")) {
		t.Error("fix-names with no argument should trim the trailing space under ALBUMS_DIR")
	}
}

func TestFixNamesFlags(t *testing.T) {
	root := setup(t)
	testutil.Write(t, filepath.Join(root, "albums", "x.jpg"), "x")
	if code, out, _ := run(t, "images", "fix-names", "-h"); code != 0 || !strings.Contains(out, "Usage: photina images fix-names") {
		t.Errorf("help: %d %s", code, out)
	}
	if code, _, stderr := run(t, "images", "fix-names", "-l", "4", "."); code != 1 || !strings.Contains(stderr, "max-length needs a number >= 8") {
		t.Errorf("bad max-length: %d %s", code, stderr)
	}
	if code, _, stderr := run(t, "images", "fix-names", "--bogus"); code != 2 || !strings.Contains(stderr, "sage") {
		t.Errorf("unknown flag: %d %s", code, stderr)
	}
	if code, _, stderr := run(t, "images", "fix-names", "-n", "-l", "50"); code != 0 {
		t.Errorf("good -l on default dir: %d %s", code, stderr)
	}
}

func TestDirectoryLayoutCreateAndCleanup(t *testing.T) {
	testutil.FakeTools(t, map[string]string{
		"ssh": `for a; do last="$a"; done
case "$last" in
  *find*) printf './Album\n./Album/Sub\n.\n' ;;
  *cat*) printf "ALBUMS_DIR='/mnt/gallery/albums'\n" ;;
esac`,
	})
	dest := filepath.Join(t.TempDir(), "mirror")
	if code, out, stderr := run(t, "directory", "layout", "create", "root@server", dest); code != 0 {
		t.Fatalf("create: code %d out=%s err=%s", code, out, stderr)
	}
	if !testutil.Exists(filepath.Join(dest, "Album", "Sub")) {
		t.Fatal("create did not mirror the remote directories")
	}
	if code, out, _ := run(t, "directory", "layout", "cleanup", dest); code != 0 || !strings.Contains(out, "Removed 2 empty directories") {
		t.Errorf("cleanup: code %d out=%s", code, out)
	}
	if testutil.Exists(filepath.Join(dest, "Album")) {
		t.Error("cleanup should have removed the empty mirrored directories")
	}
}

func TestDirectoryLayoutHelpExitsZero(t *testing.T) {
	if code, out, _ := run(t, "directory", "layout", "create", "--help"); code != 0 || !strings.Contains(out, "Mirror the album directory") {
		t.Errorf("create --help: %d %s", code, out)
	}
}

func TestUpdateRunsStepsInOrder(t *testing.T) {
	setup(t) // valid config, but no albums directory exists yet
	// "update" dispatches to the first step (thumbnails update), which prints
	// its header and then fails because the albums directory is missing. This
	// proves the single-word command is dispatched and runs the steps.
	code, out, stderr := run(t, "update")
	if code != 1 || !strings.Contains(stderr, "albums directory does not exist") {
		t.Fatalf("update: code %d stderr %q", code, stderr)
	}
	if !strings.Contains(out, "==> photina thumbnails update") {
		t.Errorf("update must announce each step: %q", out)
	}
	if strings.Contains(out, "==> photina metadata update") {
		t.Error("update must stop at the first failing step")
	}
}

func TestCompletion(t *testing.T) {
	if code, out, _ := run(t, "completion"); code != 0 || !strings.Contains(out, `eval "$(photina completion bash)"`) {
		t.Errorf("help: %d %s", code, out)
	}
	_, script, _ := run(t, "completion", "bash")
	if !strings.HasPrefix(script, "# photina tab completion.") || !strings.Contains(script, `eval "$(photina completion bash)"`) ||
		!strings.Contains(script, "~/.bashrc") {
		t.Errorf("the script must start with how to enable it:\n%s", script)
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	check := exec.Command("bash", "-n")
	check.Stdin = strings.NewReader(script)
	if out, err := check.CombinedOutput(); err != nil {
		t.Fatalf("the script has a syntax error: %s", out)
	}
	// Drive the completion function the way bash would.
	driver := script + `
COMP_WORDS=(photina thumbnails de) COMP_CWORD=2; _photina; echo "${COMPREPLY[*]}"
COMP_WORDS=(photina thumbnails delete --size '') COMP_CWORD=4; _photina; echo "${COMPREPLY[*]}"
COMP_WORDS=(photina images '') COMP_CWORD=2; _photina; echo "${COMPREPLY[*]}"
COMP_WORDS=(photina directory layout '') COMP_CWORD=3; _photina; echo "${COMPREPLY[*]}"
`
	cmd := exec.Command("bash")
	cmd.Stdin = strings.NewReader(driver)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := "delete\nxs sm me la xl\nduplicates fix-names split-by-year\ncreate cleanup\n"
	if string(out) != want {
		t.Errorf("completions = %q, want %q", out, want)
	}
	if _, zsh, _ := run(t, "completion", "zsh"); !strings.HasPrefix(zsh, "autoload -U +X bashcompinit") {
		t.Error("the zsh script must load bashcompinit first")
	}
}
