// Package lock serializes Photina jobs with non-blocking flock locks.
package lock

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/hsiliev/photina/src/internal/cksum"
	"github.com/hsiliev/photina/src/internal/ui"
)

// Kind of lock: "cache" protects the thumbnail and metadata caches (keyed by
// the thumbnail directory); "gallery" protects generated output and the shared
// Caddyfile (keyed by OUTPUT_DIR).
const (
	Cache   = "cache"
	Gallery = "gallery"
)

// Path is the lock file for a kind and target: outside the protected
// directories, so cleanup and deletion never see it.
func Path(kind, target string) string {
	tmp := os.Getenv("TMPDIR")
	if tmp == "" {
		tmp = "/tmp"
	}
	crc, _ := cksum.Sum([]byte(target))
	return filepath.Join(tmp, fmt.Sprintf("photina-%s-%d.lock", kind, crc))
}

// Acquire takes the lock for the life of the process. A second job gets a
// warning naming the lock file and its holder and an error. The lock is
// released when the process exits.
func Acquire(kind, target string) error {
	path := Path(kind, target)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return ui.Errorf("cannot create lock file: %s", path)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		holder, _ := os.ReadFile(path)
		h := strings.TrimSpace(string(holder))
		if h == "" {
			h = "an unknown process"
		}
		ui.Warnf("lock file %s is held by: %s", path, h)
		ui.Warnf("if no other Photina job is really running, delete the lock file and rerun: rm -- '%s'", path)
		f.Close()
		return ui.Errorf("another Photina job is already using the %s for %s", kind, target)
	}
	// Keep f open (and locked) until ReleaseAll or the process exit.
	_ = f.Truncate(0)
	fmt.Fprintf(f, "%d %s\n", os.Getpid(), filepath.Base(os.Args[0]))
	held = append(held, f)
	return nil
}

var held []*os.File

// ReleaseAll drops every lock this process holds. The command line calls it
// when a command ends; a crash releases the locks anyway because the kernel
// drops them with the process, so a leftover file never blocks anything.
func ReleaseAll() {
	for _, f := range held {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}
	held = nil
}
