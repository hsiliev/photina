// Package caddy writes Photina's managed block of the Caddyfile and reloads
// Caddy. Password hashing stays with the caddy binary itself.
package caddy

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/hsiliev/photina/src/internal/ui"
)

const (
	managedStart = "# BEGIN PHOTINA MANAGED"
	managedEnd   = "# END PHOTINA MANAGED"
)

// Settings are the values merged into templates/Caddyfile.template.
type Settings struct {
	Caddyfile      string
	AlbumsDir      string
	AdminOutputDir string
	GuestOutputDir string
	ThumbsDir      string
	Host           string
	Port           string
	AdminPassword  string
	GuestPassword  string
	GuestAlbums    []string
}

// HashPassword hashes a plaintext password with `caddy hash-password`.
func HashPassword(plain string) (string, error) {
	out, err := exec.Command("caddy", "hash-password", "--plaintext", plain).Output()
	if err != nil {
		return "", ui.Errorf("caddy hash-password failed: %v", err)
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func quote(album string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(album)
}

// Render builds the managed block (markers included) for the settings and the
// two password hashes.
func Render(assets fs.FS, s Settings, adminHash, guestHash string) (string, error) {
	data, err := fs.ReadFile(assets, "templates/Caddyfile.template")
	if err != nil {
		return "", ui.Errorf("Caddyfile template: %v", err)
	}
	template := strings.TrimRight(string(data), "\n")

	var guestMedia, guestThumbs string
	if len(s.GuestAlbums) > 0 {
		var media, thumbs strings.Builder
		media.WriteString("\t@guest_allowed_media {\n\t\texpression `{http.auth.user.id} == \"guest\"`\n\t\tpath")
		thumbs.WriteString("\t@guest_allowed_thumbnails {\n\t\texpression `{http.auth.user.id} == \"guest\"`\n\t\tpath")
		for _, album := range s.GuestAlbums {
			fmt.Fprintf(&media, ` "/media/%s/*"`, quote(album))
			fmt.Fprintf(&thumbs, ` "/thumbnails/%s/*"`, quote(album))
		}
		media.WriteString("\n\t}\n\thandle @guest_allowed_media {\n\t\thandle_path /media/* {\n\t\t\troot * \"" + s.AlbumsDir + "\"\n\t\t\tfile_server\n\t\t}\n\t}\n")
		thumbs.WriteString("\n\t}\n\thandle @guest_allowed_thumbnails {\n\t\thandle_path /thumbnails/* {\n\t\t\troot * \"" + s.ThumbsDir + "\"\n\t\t\tfile_server\n\t\t}\n\t}\n")
		guestMedia, guestThumbs = media.String(), thumbs.String()
	}

	// Markers are replaced one at a time by concatenation (first occurrence),
	// so values containing "&" or another marker cannot be reinserted.
	replace := func(marker, value string) {
		if i := strings.Index(template, marker); i >= 0 {
			template = template[:i] + value + template[i+len(marker):]
		}
	}
	replace("__ADMIN_PASSWORD_HASH__", adminHash)
	replace("__GUEST_PASSWORD_HASH__", guestHash)
	replace("__GUEST_ALLOWED_MEDIA__", guestMedia)
	replace("__GUEST_ALLOWED_THUMBNAILS__", guestThumbs)
	replace("__ALBUMS_DIR__", s.AlbumsDir)
	replace("__ADMIN_OUTPUT_DIR__", s.AdminOutputDir)
	replace("__GUEST_OUTPUT_DIR__", s.GuestOutputDir)
	replace("__THUMBNAILS_PARENT__", filepath.Dir(s.ThumbsDir))
	replace("__CADDY_HOST__", s.Host)
	replace("__CADDY_PORT__", s.Port)
	return managedStart + "\n" + template + "\n" + managedEnd, nil
}

// Merge puts the managed block into the existing Caddyfile text: it replaces
// the previous managed block, or is appended when there is none.
func Merge(existing string, hasExisting bool, block string) string {
	if !hasExisting {
		return block
	}
	existing = strings.TrimRight(existing, "\n")
	if strings.Contains(existing, managedStart) && strings.Contains(existing, managedEnd) {
		before, rest, _ := strings.Cut(existing, managedStart)
		_, after, _ := strings.Cut(rest, managedEnd)
		return before + block + after
	}
	return existing + "\n\n" + block
}

// Write generates the managed block and merges it into the Caddyfile.
func Write(assets fs.FS, s Settings) error {
	adminHash, err := HashPassword(s.AdminPassword)
	if err != nil {
		return err
	}
	guestHash, err := HashPassword(s.GuestPassword)
	if err != nil {
		return err
	}
	block, err := Render(assets, s, adminHash, guestHash)
	if err != nil {
		return err
	}
	data, readErr := os.ReadFile(s.Caddyfile)
	merged := Merge(string(data), readErr == nil, block)
	if err := os.MkdirAll(filepath.Dir(s.Caddyfile), 0o755); err != nil {
		return ui.Errorf("cannot create %s: %v", filepath.Dir(s.Caddyfile), err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.Caddyfile), filepath.Base(s.Caddyfile)+".")
	if err != nil {
		return ui.Errorf("cannot write %s: %v", s.Caddyfile, err)
	}
	_, werr := tmp.WriteString(merged + "\n")
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp.Name())
		return ui.Errorf("cannot write %s", s.Caddyfile)
	}
	_ = os.Chmod(tmp.Name(), 0o644)
	if err := os.Rename(tmp.Name(), s.Caddyfile); err != nil {
		_ = os.Remove(tmp.Name())
		return ui.Errorf("cannot write %s: %v", s.Caddyfile, err)
	}
	ui.Printf("Caddy configuration written to %s\n", s.Caddyfile)
	return nil
}

// Reload sets the Caddyfile's ownership and permissions and reloads Caddy,
// both through sudo.
func Reload(caddyfile string) error {
	for _, args := range [][]string{
		{"chown", "caddy:caddy", "--", caddyfile},
		{"chmod", "644", "--", caddyfile},
	} {
		if out, err := exec.Command("sudo", args...).CombinedOutput(); err != nil {
			return ui.Errorf("sudo %s failed: %v\n%s", args[0], err, out)
		}
	}
	ui.Printf("Reloading Caddy\n")
	if out, err := exec.Command("sudo", "systemctl", "reload", "caddy").CombinedOutput(); err != nil {
		return ui.Errorf("systemctl reload caddy failed: %v\n%s", err, out)
	}
	return nil
}

// RequireTools fails unless the programs the Caddy update needs are present.
func RequireTools(caddyfile string) error {
	for _, t := range []struct{ name, why string }{
		{"caddy", "caddy is required to hash passwords and update " + caddyfile},
		{"sudo", "sudo is required to set ownership and permissions on " + caddyfile},
		{"systemctl", "systemctl is required to reload caddy"},
	} {
		if _, err := exec.LookPath(t.name); err != nil {
			return ui.Errorf("%s", t.why)
		}
	}
	return nil
}
