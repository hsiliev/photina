// Package cli parses the photina command line and runs the commands.
package cli

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/hsiliev/photina/src/internal/lock"
	"github.com/hsiliev/photina/src/internal/ui"
)

const usageText = `Usage: photina COMMAND ACTION [ARGUMENTS]

Commands:
  update                                  thumbnails, metadata, then the admin
                                          and guest galleries, in that order
  thumbnails update                       generate thumbnails, viewer images,
                                          and web videos
  thumbnails check                        list missing thumbnails (exit 1 if any)
  thumbnails disk-usage [-l|--list]       disk usage of the thumbnails by size
  thumbnails delete ALBUM                 delete one album's thumbnails
  thumbnails delete all                   delete all thumbnails
  thumbnails delete [-n] --size SIZE,...  delete viewer images (xs sm me la xl)
  metadata update                         extract EXIF metadata and md5 manifests
  metadata delete ALBUM|all               delete one album's or all metadata
  gallery update admin|guest              generate a gallery and reload Caddy
  gallery delete admin|guest              delete a generated gallery
  caddy update                            regenerate the Caddy block and reload
  images duplicates check                 list files sharing an MD5 (exit 1 if any)
  images duplicates eliminate             hard-link duplicates' generated files
  images fix-names [-n] [-l N] DIRECTORY  make names SMB-safe (trim, shorten, report)
  images split-by-year DIRECTORY          move images into YYYY folders by EXIF date
  directory layout create HOST [DEST]     mirror a remote server's album folders
  directory layout cleanup [DIR]          remove empty directories
  completion [bash|zsh]                   tab completion script, or setup help

Run "photina thumbnails delete --help" for details.
`

// usageError prints the usage text and exits with status 2.
func usageError(text string) error {
	ui.Errf("%s", text)
	return ui.Status(2)
}

func fail() error { return usageError(usageText) }

// Run executes the command line (without the program name). assets is the
// templates/ and assets/ tree (read from disk).
func Run(args []string, assets fs.FS) error {
	if len(args) == 0 {
		return fail()
	}
	switch args[0] {
	case "-h", "--help", "help":
		ui.Printf("%s", usageText)
		return nil
	case "completion":
		return completion(args[1:])
	case "update":
		return update(args[1:], assets)
	}
	if len(args) < 2 {
		return fail()
	}
	command, action, rest := args[0], args[1], args[2:]
	if (command == "images" && action == "duplicates") || (command == "directory" && action == "layout") {
		if len(rest) < 1 {
			return fail()
		}
		action, rest = action+" "+rest[0], rest[1:]
	}
	switch command + " " + action {
	case "thumbnails update":
		return thumbnailsUpdate(rest)
	case "thumbnails check":
		return thumbnailsCheck(rest)
	case "thumbnails disk-usage":
		return thumbnailsDiskUsage(rest)
	case "thumbnails delete":
		return thumbnailsDelete(rest)
	case "metadata update":
		return metadataUpdate(rest)
	case "metadata delete":
		return metadataDelete(rest)
	case "gallery update":
		return galleryUpdate(rest, assets)
	case "gallery delete":
		return galleryDelete(rest)
	case "caddy update":
		return caddyUpdate(rest, assets)
	case "images duplicates check":
		return duplicatesCheck(rest)
	case "images duplicates eliminate":
		return duplicatesEliminate(rest)
	case "images fix-names":
		return fixNames(rest)
	case "images split-by-year":
		return splitByYear(rest)
	case "directory layout create":
		return directoryLayoutCreate(rest)
	case "directory layout cleanup":
		return directoryLayoutCleanup(rest)
	}
	return fail()
}

// Main runs the command line and returns the process exit status.
func Main(args []string, assets fs.FS) int {
	defer lock.ReleaseAll()
	err := Run(args, assets)
	if err == nil {
		return 0
	}
	var exit *ui.ExitError
	if errors.As(err, &exit) {
		if exit.Msg != "" {
			ui.Errf("error: %s\n", exit.Msg)
		}
		return exit.Code
	}
	ui.Errf("error: %v\n", err)
	return 1
}

func abs(path string) string {
	if a, err := filepath.Abs(path); err == nil {
		return filepath.Clean(a)
	}
	return path
}

func hasPrefixAny(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
