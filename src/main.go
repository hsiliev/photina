// Command photina generates and maintains a static photo and video gallery:
// thumbnails, EXIF metadata, gallery pages and the Caddy configuration. See
// docs/commands.md. ImageMagick, ffmpeg, ffmpegthumbnailer, exiftool and caddy
// are external programs; everything else is in this binary, which embeds the
// page templates and assets.
package main

import (
	"embed"
	"os"

	"github.com/hsiliev/photina/internal/cli"
)

//go:embed templates assets
var files embed.FS

func main() {
	os.Exit(cli.Main(os.Args[1:], files))
}
