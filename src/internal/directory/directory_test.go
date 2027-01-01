package directory

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hsiliev/photina/src/internal/testutil"
)

// fakeSSH stubs ssh so the cat call returns a configuration and the find call
// returns a directory listing. It dispatches on the remote command, which is
// the last argument (after the -o connection-multiplexing options); the
// control-socket "-O exit" teardown has no remote command and is ignored.
func fakeSSH(t *testing.T) {
	t.Helper()
	testutil.FakeTools(t, map[string]string{
		"ssh": `for a; do last="$a"; done
case "$last" in
  *find*) printf './Holidays\n./Holidays/Beach\n./Misc\n.\n' ;;
  *cat*) printf "ALBUMS_DIR='/mnt/gallery/albums'\n" ;;
esac`,
	})
}

func TestCreateMirrorsRemoteDirectories(t *testing.T) {
	testutil.Capture(t)
	fakeSSH(t)
	dest := filepath.Join(t.TempDir(), "mirror")
	if err := Create(CreateOptions{Host: "root@server", Dest: dest}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	for _, d := range []string{"Holidays", filepath.Join("Holidays", "Beach"), "Misc"} {
		if !testutil.Exists(filepath.Join(dest, d)) {
			t.Errorf("missing mirrored directory %s", d)
		}
	}
	// Only directories, no files, are created.
	entries, _ := os.ReadDir(filepath.Join(dest, "Holidays", "Beach"))
	if len(entries) != 0 {
		t.Errorf("leaf should be empty, has %d entries", len(entries))
	}
}

func TestCreateIsIdempotent(t *testing.T) {
	out, _ := testutil.Capture(t)
	fakeSSH(t)
	dest := filepath.Join(t.TempDir(), "mirror")
	if err := Create(CreateOptions{Host: "h", Dest: dest}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := Create(CreateOptions{Host: "h", Dest: dest}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Created 0 new directories") {
		t.Errorf("second run should create nothing:\n%s", out.String())
	}
}

func TestRecentYearsKeepsOnlyRecentYearDirectories(t *testing.T) {
	in := []string{
		"2024", "2024/Trip", // two years back -> dropped
		"2024_08_14-25 - Елена, Соколски манастир, Шипка", // old, year prefix -> dropped
		"2025", "2025/Trip", // one year back -> kept
		"2025_07 Пловдив",  // recent, year prefix -> kept
		"2026",             // current -> kept
		"2030",             // future -> kept
		"12345",            // five digits, not a year -> kept
		"Misc", "Misc/Sub", // not years -> kept
		"2026/2019", // nested old year -> dropped
	}
	got := recentYears(in, 2026)
	want := []string{"2025", "2025/Trip", "2025_07 Пловдив", "2026", "2030", "12345", "Misc", "Misc/Sub"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("recentYears = %v, want %v", got, want)
	}
}

func TestCreateSkipsOldYears(t *testing.T) {
	testutil.Capture(t)
	now := time.Now().Year()
	old := strconv.Itoa(now - 5)
	oldPrefixed := old + "_08_14-25 - Елена"
	recent := strconv.Itoa(now - 1)
	body := fmt.Sprintf(`for a; do last="$a"; done
case "$last" in
  *find*) printf './%s\n./%s\n./%s\n./%s/Trip\n.\n' ;;
  *cat*) printf "ALBUMS_DIR=/albums\n" ;;
esac`, old, oldPrefixed, recent, recent)
	testutil.FakeTools(t, map[string]string{"ssh": body})
	dest := filepath.Join(t.TempDir(), "m")
	if err := Create(CreateOptions{Host: "h", Dest: dest}); err != nil {
		t.Fatal(err)
	}
	if testutil.Exists(filepath.Join(dest, old)) {
		t.Errorf("year %s is more than one year back and must be skipped", old)
	}
	if testutil.Exists(filepath.Join(dest, oldPrefixed)) {
		t.Errorf("year-prefixed %s is more than one year back and must be skipped", oldPrefixed)
	}
	if !testutil.Exists(filepath.Join(dest, recent, "Trip")) {
		t.Errorf("year %s is one year back and must be created", recent)
	}
}

func TestCleanupRemovesOnlyEmptyDirectories(t *testing.T) {
	out, _ := testutil.Capture(t)
	root := t.TempDir()
	mk := func(p string) {
		if err := os.MkdirAll(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mk("a")                                               // empty -> removed
	mk("b/c")                                             // both empty -> both removed
	mk("d")                                               // has a file -> kept
	testutil.Write(t, filepath.Join(root, "d", "x"), "x") //
	mk("e/f")                                             // f empty -> removed; e kept
	testutil.Write(t, filepath.Join(root, "e", "g"), "x") //

	if err := Cleanup(root); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	gone := []string{"a", "b", filepath.Join("b", "c"), filepath.Join("e", "f")}
	for _, p := range gone {
		if testutil.Exists(filepath.Join(root, p)) {
			t.Errorf("%s should have been removed", p)
		}
	}
	kept := []string{filepath.Join("d", "x"), filepath.Join("e", "g")}
	for _, p := range kept {
		if !testutil.Exists(filepath.Join(root, p)) {
			t.Errorf("%s must be kept", p)
		}
	}
	if !testutil.Exists(root) {
		t.Error("the root directory itself must be kept")
	}
	if !strings.Contains(out.String(), "Removed 4 empty directories") {
		t.Errorf("want 4 removed:\n%s", out.String())
	}
}

func TestCreateReportsRemoteFailures(t *testing.T) {
	// ssh succeeds for cat (config) but fails for find.
	out, errOut := testutil.Capture(t)
	testutil.FakeTools(t, map[string]string{
		"ssh": `for a; do last="$a"; done
case "$last" in
  *find*) echo "find: No such file" >&2; exit 2 ;;
  *cat*) printf "ALBUMS_DIR='/albums'\n" ;;
esac`,
	})
	dest := filepath.Join(t.TempDir(), "m")
	err := Create(CreateOptions{Host: "h", Dest: dest})
	if err == nil || !strings.Contains(err.Error(), "cannot list directories") {
		t.Fatalf("want a listing error, got out=%s err=%v", out.String(), err)
	}
	if !strings.Contains(errOut.String(), "find: No such file") {
		t.Errorf("ssh diagnostics should reach standard error:\n%s", errOut.String())
	}
	if testutil.Exists(dest) {
		t.Error("no directories should be created when listing fails")
	}
}

func TestCreateReadsDefaultConfigPath(t *testing.T) {
	testutil.Capture(t)
	calls := testutil.FakeTools(t, map[string]string{
		"ssh": `for a; do last="$a"; done
case "$last" in
  *find*) printf '.\n' ;;
  *cat*) printf "ALBUMS_DIR='/albums'\n" ;;
esac`,
	})
	if err := Create(CreateOptions{Host: "h", Dest: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	logged, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "/etc/photina/photina.conf") {
		t.Errorf("an empty ConfigPath must default to /etc/photina/photina.conf; calls:\n%s", logged)
	}
}

func TestCleanupRejectsMissingDirectory(t *testing.T) {
	testutil.Capture(t)
	if err := Cleanup(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("expected an error for a missing directory")
	}
}

func TestCreateReportsConfigFailure(t *testing.T) {
	testutil.Capture(t)
	testutil.FakeTools(t, map[string]string{"ssh": `exit 255`})
	err := Create(CreateOptions{Host: "h", Dest: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Fatalf("want a config read error, got %v", err)
	}
}

func TestCleanupRejectsNonDirectory(t *testing.T) {
	testutil.Capture(t)
	file := filepath.Join(t.TempDir(), "f")
	testutil.Write(t, file, "x")
	if err := Cleanup(file); err == nil {
		t.Error("expected an error for a non-directory")
	}
}
