// Command photina generates and maintains a static photo and video gallery:
// thumbnails, EXIF metadata, gallery pages and the Caddy configuration. See
// docs/commands.md. ImageMagick, ffmpeg, ffmpegthumbnailer, exiftool and caddy
// are external programs. The page templates and assets are read from src/ of
// the repository the binary sits in (the repository is used as cloned).
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hsiliev/photina/src/internal/cli"
)

// sourceDir returns the directory holding templates/ and assets/: src/ next to
// the binary (symlinks such as /usr/local/bin/photina are resolved), or the
// directory named by PHOTINA_SRC.
func sourceDir() (string, error) {
	if dir := os.Getenv("PHOTINA_SRC"); dir != "" {
		return dir, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(exe), "src"), nil
}

func main() {
	dir, err := sourceDir()
	if err == nil {
		if _, err = os.Stat(filepath.Join(dir, "templates")); err != nil {
			err = fmt.Errorf("%s has no templates/ (set PHOTINA_SRC, or keep the binary in the repository root): %w", dir, err)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	os.Exit(cli.Main(os.Args[1:], os.DirFS(dir)))
}
