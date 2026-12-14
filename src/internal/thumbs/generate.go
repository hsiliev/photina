// Package thumbs generates grid thumbnails, viewer images and web videos.
// Image conversion stays with ImageMagick and video work with ffmpeg and
// ffmpegthumbnailer; this package decides what is needed, runs the tools in
// parallel and publishes the results atomically.
package thumbs

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hsiliev/photina/src/internal/media"
	"github.com/hsiliev/photina/src/internal/ui"
)

// Maker creates the outputs of single media files.
type Maker struct {
	Tool        string // "magick" or "convert"
	ThumbSize   int
	MeSize      int
	DisplayMode string
}

// KeepsAspectRatio is true when the display mode keeps each photo's aspect
// ratio (fixed width, free height); grid modes crop thumbnails to squares.
func KeepsAspectRatio(mode string) bool { return mode == "cascading" || mode == "justified" }

// variantResize returns the ImageMagick resize arguments of a viewer variant.
// xs/sm/la never enlarge; me follows MEDIUM_SIZE and the display mode; xl is
// full resolution (format conversion only).
func variantResize(variant string, meSize int, mode string) []string {
	switch variant {
	case "xs":
		return []string{"-thumbnail", "800x>"}
	case "sm":
		return []string{"-thumbnail", "1280x>"}
	case "la":
		return []string{"-thumbnail", "2400x>"}
	case "me":
		if KeepsAspectRatio(mode) {
			return []string{"-thumbnail", fmt.Sprintf("%dx", meSize)}
		}
		return []string{"-thumbnail", fmt.Sprintf("%dx%d>", meSize, meSize)}
	}
	return nil
}

// magickArgs builds the one ImageMagick argument list that writes the
// thumbnail and every viewer variant of source from a single decode. temps
// lists the temporary files it writes, thumbnail first.
func (m *Maker) magickArgs(base, source string, quality int) (args, temps []string) {
	thumbTmp := base + ".generating.webp"
	temps = []string{thumbTmp}
	size := strconv.Itoa(m.ThumbSize)
	if KeepsAspectRatio(m.DisplayMode) {
		args = []string{"(", "+clone", "-thumbnail", size + "x", "-strip", "-quality", "86",
			"-write", thumbTmp, "+delete", ")"}
	} else {
		args = []string{"(", "+clone", "-thumbnail", size + "x" + size + "^",
			"-gravity", "center", "-extent", size + "x" + size, "-background", "white", "-alpha", "remove",
			"-alpha", "off", "-strip", "-quality", "86", "-write", thumbTmp, "+delete", ")"}
	}
	for _, v := range media.ViewerVariants(source) {
		tmp := base + "_" + v + ".generating.webp"
		temps = append(temps, tmp)
		args = append(args, "(", "+clone")
		args = append(args, variantResize(v, m.MeSize, m.DisplayMode)...)
		args = append(args, "-strip", "-quality", strconv.Itoa(quality), "-write", tmp, "+delete", ")")
	}
	return args, temps
}

// extractVideoFrame writes one frame of a video with ffmpegthumbnailer,
// falling back to ffmpeg. It returns false after a warning when no non-empty
// frame results: unreadable videos must not reach ImageMagick.
func (m *Maker) extractVideoFrame(source, frame, display string) bool {
	err := exec.Command("ffmpegthumbnailer", "-i", source, "-o", frame, "-s", strconv.Itoa(m.ThumbSize), "-q", "8", "-f").Run()
	if err != nil || !nonEmpty(frame) {
		_ = os.Remove(frame)
		_ = exec.Command("ffmpeg", "-v", "error", "-i", source, "-frames:v", "1", "-y", frame).Run()
	}
	if !nonEmpty(frame) {
		_ = os.Remove(frame)
		ui.Warnf("skipping unreadable video: %s", display)
		return false
	}
	return true
}

func nonEmpty(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Size() > 0
}

// makeWebVideo converts source to a browser-compatible MP4. A failure only
// warns: thumbnails are still published.
func makeWebVideo(source, webVideo, display string) {
	tmp := strings.TrimSuffix(webVideo, ".mp4") + ".generating.mp4"
	err := exec.Command("ffmpeg", "-i", source, "-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-movflags", "+faststart", "-y", tmp).Run()
	if err == nil && nonEmpty(tmp) {
		_ = os.Rename(tmp, webVideo)
		return
	}
	_ = os.Remove(tmp)
	ui.Warnf("web video conversion failed: %s", display)
}

// Make generates the thumbnail, viewer images and (for non-MP4 videos) the web
// video of one media file. Unreadable media is skipped with a warning; the
// file stays pending and is retried on the next run.
func (m *Maker) Make(source, thumbnail, display string) {
	base := strings.TrimSuffix(thumbnail, ".webp")
	frame := base + ".video.jpg"
	if err := os.MkdirAll(filepath.Dir(thumbnail), 0o755); err != nil {
		ui.Warnf("cannot create %s: %v", filepath.Dir(thumbnail), err)
		return
	}
	input, quality := source, 90
	var inputArgs []string
	if media.IsVideo(source) {
		if !m.extractVideoFrame(source, frame, display) {
			return
		}
		input, quality = frame, 86
	} else {
		inputArgs = []string{"-auto-orient"}
	}

	args, temps := m.magickArgs(base, source, quality)
	full := append(append([]string{input}, inputArgs...), args...)
	full = append(full, "null:")
	cmd := exec.Command(m.Tool, full...)
	cmd.Stderr = os.Stderr
	_ = cmd.Run()
	_ = os.Remove(frame)
	for _, tmp := range temps {
		if !nonEmpty(tmp) {
			for _, t := range temps {
				_ = os.Remove(t)
			}
			ui.Warnf("skipping unreadable media: %s", display)
			return
		}
	}

	if media.NeedsWebVideo(source) {
		makeWebVideo(source, base+".web.mp4", display)
	}
	_ = os.Rename(base+".generating.webp", base+".webp")
	for _, v := range media.ViewerVariants(source) {
		_ = os.Rename(base+"_"+v+".generating.webp", base+"_"+v+".webp")
	}
	ui.Printf("\t%s\n", display)
}

// ExpectedFor lists the generated files of source inside album name below
// thumbsDir.
func ExpectedFor(thumbsDir, album, albumDir, source string) []string {
	rel := strings.TrimPrefix(strings.TrimPrefix(source, albumDir), "/")
	return media.ExpectedFiles(source, filepath.Join(thumbsDir, album, rel+".webp"))
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// Pending reports whether any generated output of source is missing.
func Pending(thumbsDir, album, albumDir, source string) bool {
	for _, f := range ExpectedFor(thumbsDir, album, albumDir, source) {
		if !isFile(f) {
			return true
		}
	}
	return false
}
