package lock

import (
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/hsiliev/photina/src/internal/testutil"
)

func TestHeldLockWarnsAndFails(t *testing.T) {
	_, stderr := testutil.Capture(t)
	t.Setenv("TMPDIR", t.TempDir())
	path := Path(Cache, "/some/thumbs")
	if !strings.HasPrefix(path, os.Getenv("TMPDIR")+"/photina-cache-") {
		t.Fatalf("path = %s", path)
	}
	// Another process (here: another open file) holds the lock.
	holder, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	_, _ = holder.WriteString("4242 other-job\n")

	err = Acquire(Cache, "/some/thumbs")
	if err == nil || !strings.Contains(err.Error(), "another Photina job is already using the cache for /some/thumbs") {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{path, "4242 other-job", "rm -- '" + path + "'"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr lacks %q: %s", want, stderr)
		}
	}
	if Path(Cache, "/x") == Path(Gallery, "/x") {
		t.Error("kinds need separate lock files")
	}
}

func TestFreeLockIsAcquired(t *testing.T) {
	testutil.Capture(t)
	t.Setenv("TMPDIR", t.TempDir())
	if err := Acquire(Gallery, "/out"); err != nil {
		t.Fatal(err)
	}
}
