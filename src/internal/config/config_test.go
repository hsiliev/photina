package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hsiliev/photina/src/internal/testutil"
)

func TestParseTemplateStyleFile(t *testing.T) {
	t.Setenv("HOST", "")
	c, err := Parse(`# comment
ALBUMS_DIR=/mnt/gallery/albums
HOST=${HOST:-localhost}
PORT=${PORT:-443}
ADMIN_PASSWORD='pa ss$word'
GUEST_ALBUMS=(
  "Greece/Θεσσαλονίκη"   # trailing comment
  Sadovetz
  'with space & amp'
)
IMAGE_EXTENSIONS=(jpg jpeg)
EMPTY=
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Get("HOST", ""); got != "localhost" {
		t.Errorf("HOST = %q", got)
	}
	if got := c.Get("ADMIN_PASSWORD", ""); got != "pa ss$word" {
		t.Errorf("ADMIN_PASSWORD = %q", got)
	}
	want := []string{"Greece/Θεσσαλονίκη", "Sadovetz", "with space & amp"}
	if got := c.Array("GUEST_ALBUMS", nil); !reflect.DeepEqual(got, want) {
		t.Errorf("GUEST_ALBUMS = %q", got)
	}
	if got := c.Get("EMPTY", "dflt"); got != "dflt" {
		t.Errorf("EMPTY = %q", got)
	}
}

func TestParseRejectsCommandSubstitution(t *testing.T) {
	for _, in := range []string{"A=$(date)\n", "A=`date`\n", "A=\"$(x)\"\n", "echo hi\n"} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) succeeded", in)
		}
	}
}

func TestValidation(t *testing.T) {
	c, _ := Parse("THUMBNAIL_SIZE=abc\nPORT=70000\nTHUMBNAIL_DISPLAY_MODE=bad-mode\n")
	if _, err := c.PositiveInt("THUMBNAIL_SIZE", 250); err == nil {
		t.Error("THUMBNAIL_SIZE accepted")
	}
	if _, _, err := c.HostPort(); err == nil {
		t.Error("PORT accepted")
	}
	if _, err := c.DisplayMode(); err == nil {
		t.Error("display mode accepted")
	}
}

func TestLoadWarnsAboutOpenPermissionsAndReportsMissingFiles(t *testing.T) {
	_, stderr := testutil.Capture(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "photina.conf")
	if err := os.WriteFile(path, []byte("ALBUMS_DIR=/a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PHOTINA_CONFIG", path)
	c, err := Load()
	if err != nil || c.Get("ALBUMS_DIR", "") != "/a" || c.Path != path {
		t.Fatalf("Load = %+v, %v", c, err)
	}
	if !strings.Contains(stderr.String(), "must be private; run chmod 600") {
		t.Errorf("stderr: %s", stderr)
	}
	if err := c.Require("ALBUMS_DIR"); err != nil {
		t.Error(err)
	}
	if err := c.Require("OUTPUT_DIR"); err == nil || !strings.Contains(err.Error(), "OUTPUT_DIR must be set in "+path) {
		t.Errorf("Require = %v", err)
	}
	t.Setenv("PHOTINA_CONFIG", filepath.Join(dir, "none.conf"))
	if _, err := Load(); err == nil {
		t.Error("a missing file must fail")
	}
	t.Setenv("PHOTINA_CONFIG", "")
	if FilePath() != DefaultPath {
		t.Error("the default path")
	}
	os.WriteFile(path, []byte("A=$(date)\n"), 0o600)
	t.Setenv("PHOTINA_CONFIG", path)
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("a syntax error must name the line: %v", err)
	}
}

func TestDefaultsAndArrays(t *testing.T) {
	c, _ := Parse("ONE=single\nLIST=(a b)\n")
	if got := c.Array("ONE", nil); len(got) != 1 || got[0] != "single" {
		t.Errorf("a scalar is a one-element array: %v", got)
	}
	if got := c.ImageExtensions(); len(got) != 11 || got[0] != "jpg" {
		t.Errorf("default image extensions: %v", got)
	}
	if got := c.VideoExtensions(); len(got) != 10 {
		t.Errorf("default video extensions: %v", got)
	}
	host, port, err := c.HostPort()
	if host != "localhost" || port != "443" || err != nil {
		t.Errorf("HostPort = %s %s %v", host, port, err)
	}
	if n, err := c.PositiveInt("MISSING", 250); n != 250 || err != nil {
		t.Errorf("PositiveInt default: %d %v", n, err)
	}
	if m, _ := c.DisplayMode(); m != "cascading" {
		t.Errorf("DisplayMode = %s", m)
	}
}
