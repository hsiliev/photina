// Package testutil has helpers shared by the tests.
package testutil

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/hsiliev/photina/src/internal/ui"
)

// Capture redirects ui output into buffers for the duration of the test.
func Capture(t *testing.T) (stdout, stderr *bytes.Buffer) {
	t.Helper()
	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	oldOut, oldErr := ui.Stdout, ui.Stderr
	ui.Stdout, ui.Stderr = stdout, stderr
	t.Cleanup(func() { ui.Stdout, ui.Stderr = oldOut, oldErr })
	return
}

// Write creates a file (and its directories) with the given content.
func Write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Exists reports whether the path exists (links not followed).
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// FakeTools puts stub executables on PATH for the test. Each stub is a shell
// script body; the script also appends its name and arguments to the file
// returned as calls.
func FakeTools(t *testing.T, stubs map[string]string) (calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls.log")
	for name, body := range stubs {
		script := "#!/bin/sh\necho \"" + name + " $*\" >> '" + calls + "'\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}
