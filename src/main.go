// Command photina generates and maintains a static photo and video gallery:
// thumbnails, EXIF metadata, gallery pages and the Caddy configuration. See
// docs/commands.md. ImageMagick, ffmpeg, ffmpegthumbnailer, exiftool and caddy
// are external programs; everything else is in this binary, which embeds the
// page templates and assets.
package main

import (
	"os"

	"github.com/hsiliev/photina"
	"github.com/hsiliev/photina/src/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], photina.Files))
}
