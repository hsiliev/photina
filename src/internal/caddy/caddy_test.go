package caddy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hsiliev/photina/src/internal/testutil"
)

func settings(root string) Settings {
	return Settings{
		Caddyfile: filepath.Join(root, "etc", "Caddyfile"), AlbumsDir: "/albums", ThumbsDir: "/data/thumbnails",
		AdminOutputDir: "/out/admin", GuestOutputDir: "/out/guest", Host: "example.org", Port: "8443",
		AdminPassword: "a", GuestPassword: "g",
	}
}

func TestRenderFillsEveryMarker(t *testing.T) {
	s := settings(t.TempDir())
	s.GuestAlbums = []string{`Greece/Θεσσαλονίκη`, `Q "uoted" & Co`}
	block, err := Render(os.DirFS("../../.."), s, "ADMINHASH", "GUESTHASH")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(block, "__") {
		t.Errorf("an unreplaced marker remains:\n%s", block)
	}
	for _, want := range []string{"# BEGIN PHOTINA MANAGED", "# END PHOTINA MANAGED", "example.org:8443 {",
		"admin ADMINHASH", "guest GUESTHASH", `root * "/albums"`, `root * "/data"`, `root * "/out/admin"`, `root * "/out/guest"`,
		`path "/media/Greece/Θεσσαλονίκη/*" "/media/Q \"uoted\" & Co/*"`, `"/thumbnails/Q \"uoted\" & Co/*"`,
		"@guest_allowed_media", `root * "/data/thumbnails"`} {
		if !strings.Contains(block, want) {
			t.Errorf("the block lacks %q", want)
		}
	}
}

func TestRenderWithoutGuestAlbumsHasNoAllowBlocks(t *testing.T) {
	block, err := Render(os.DirFS("../../.."), settings(t.TempDir()), "A", "G")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(block, "@guest_allowed_media") || strings.Contains(block, "__") {
		t.Errorf("block:\n%s", block)
	}
}

func TestRenderDoesNotReinsertMarkersFromValues(t *testing.T) {
	s := settings(t.TempDir())
	s.GuestAlbums = []string{"__CADDY_HOST__ & more"}
	block, err := Render(os.DirFS("../../.."), s, "A", "G")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(block, "example.org:8443 {") != 1 {
		t.Errorf("a marker inside a value must stay literal where it was inserted:\n%s", block)
	}
}

func TestMerge(t *testing.T) {
	block := "# BEGIN PHOTINA MANAGED\nnew\n# END PHOTINA MANAGED"
	if got := Merge("", false, block); got != block {
		t.Errorf("no Caddyfile: %q", got)
	}
	if got := Merge("global {\n}\n\n", true, block); got != "global {\n}\n\n"+block {
		t.Errorf("append: %q", got)
	}
	old := "before\n# BEGIN PHOTINA MANAGED\nold\n# END PHOTINA MANAGED\nafter"
	if got := Merge(old, true, block); got != "before\n"+block+"\nafter" {
		t.Errorf("replace: %q", got)
	}
}

func TestWriteHashesPasswordsAndKeepsForeignConfig(t *testing.T) {
	stdout, _ := testutil.Capture(t)
	calls := testutil.FakeTools(t, map[string]string{"caddy": `echo "HASH-$3"`})
	s := settings(t.TempDir())
	testutil.Write(t, s.Caddyfile, "other.example {\n}\n")
	if err := Write(os.DirFS("../../.."), s); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(s.Caddyfile)
	if !strings.HasPrefix(string(got), "other.example {\n}\n\n# BEGIN PHOTINA MANAGED") || !strings.Contains(string(got), "admin HASH-a") ||
		!strings.Contains(string(got), "guest HASH-g") || !strings.HasSuffix(string(got), "# END PHOTINA MANAGED\n") {
		t.Errorf("Caddyfile:\n%s", got)
	}
	log, _ := os.ReadFile(calls)
	if !strings.Contains(string(log), "caddy hash-password --plaintext a") || !strings.Contains(stdout.String(), "Caddy configuration written to") {
		t.Errorf("calls: %s out: %s", log, stdout)
	}
	// Writing again replaces the block instead of appending a second one.
	if err := Write(os.DirFS("../../.."), s); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(s.Caddyfile)
	if strings.Count(string(again), "# BEGIN PHOTINA MANAGED") != 1 {
		t.Error("the managed block must be replaced, not duplicated")
	}
}

func TestWriteFailsWhenHashingFails(t *testing.T) {
	testutil.Capture(t)
	testutil.FakeTools(t, map[string]string{"caddy": "exit 1"})
	s := settings(t.TempDir())
	if err := Write(os.DirFS("../../.."), s); err == nil || testutil.Exists(s.Caddyfile) {
		t.Errorf("err = %v; nothing may be written", err)
	}
}

func TestReloadRunsSudoCommands(t *testing.T) {
	stdout, _ := testutil.Capture(t)
	calls := testutil.FakeTools(t, map[string]string{"sudo": "exit 0"})
	if err := Reload("/etc/caddy/Caddyfile"); err != nil {
		t.Fatal(err)
	}
	log, _ := os.ReadFile(calls)
	for _, want := range []string{"sudo chown caddy:caddy -- /etc/caddy/Caddyfile", "sudo chmod 644 -- /etc/caddy/Caddyfile", "sudo systemctl reload caddy"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("missing call %q in:\n%s", want, log)
		}
	}
	if !strings.Contains(stdout.String(), "Reloading Caddy") {
		t.Error("no progress line")
	}
	testutil.FakeTools(t, map[string]string{"sudo": "exit 3"})
	if err := Reload("/x"); err == nil {
		t.Error("a failing sudo must fail")
	}
}

func TestRequireTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if err := RequireTools("/etc/caddy/Caddyfile"); err == nil || !strings.Contains(err.Error(), "caddy is required") {
		t.Errorf("err = %v", err)
	}
	testutil.FakeTools(t, map[string]string{"caddy": "", "sudo": "", "systemctl": ""})
	if err := RequireTools("/x"); err != nil {
		t.Errorf("err = %v", err)
	}
}
