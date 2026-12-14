package scan

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hsiliev/photina/src/internal/media"
	"github.com/hsiliev/photina/src/internal/testutil"
)

func TestAlbumsRunsStepOnAlbumsWithMediaAndCollectsFailures(t *testing.T) {
	stdout, _ := testutil.Capture(t)
	dir := t.TempDir()
	testutil.Write(t, filepath.Join(dir, "A", "a.jpg"), "x")
	testutil.Write(t, filepath.Join(dir, "A", "Sub", "b.jpg"), "x")
	testutil.Write(t, filepath.Join(dir, "Empty", "notes.txt"), "x")
	testutil.Write(t, filepath.Join(dir, "B", "c.jpg"), "x")
	var seen []string
	failed, err := Albums(media.NewLibrary([]string{"jpg"}, nil), dir, func(name, d string, files []string) error {
		seen = append(seen, name)
		if name == "A/Sub" {
			return errors.New("boom")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, ",") != "A,A/Sub,B" {
		t.Errorf("seen = %v", seen)
	}
	if len(failed) != 1 || failed[0] != "A/Sub (boom)" {
		t.Errorf("failed = %v", failed)
	}
	if !strings.Contains(stdout.String(), "Scanning album: A/Sub") || strings.Contains(stdout.String(), "Empty") {
		t.Errorf("progress: %s", stdout)
	}
	if _, err := Albums(media.Library{}, filepath.Join(dir, "missing"), nil); err == nil {
		t.Error("a missing albums directory must fail")
	}
	stdout.Reset()
	ReportFailed("thumbnail", failed)
	if !strings.Contains(stdout.String(), "Skipping stale thumbnail cleanup because some albums failed:\n\tA/Sub (boom)") {
		t.Errorf("report: %s", stdout)
	}
}
