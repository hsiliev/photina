package media

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestViewerVariantsAndExpectedFiles(t *testing.T) {
	cases := []struct {
		file string
		want []string
	}{
		{"a.jpg", []string{"xs", "sm", "me", "la"}},
		{"a.JPEG", []string{"xs", "sm", "me", "la"}},
		{"a.heic", []string{"xs", "sm", "me", "la", "xl"}},
		{"a.tif", []string{"xs", "sm", "me", "la", "xl"}},
		{"a.mp4", []string{"me"}},
		{"a.avi", []string{"me"}},
	}
	for _, c := range cases {
		if got := ViewerVariants(c.file); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ViewerVariants(%s) = %v, want %v", c.file, got, c.want)
		}
	}
	got := ExpectedFiles("x/a.avi", "t/a.avi.webp")
	want := []string{"t/a.avi.webp", "t/a.avi_me.webp", "t/a.avi.web.mp4"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ExpectedFiles(avi) = %v", got)
	}
	if got := ExpectedFiles("a.mp4", "t/a.mp4.webp"); len(got) != 2 {
		t.Errorf("an MP4 needs no web video: %v", got)
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChildAlbumsOrder(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"banana", "apple", "2020", "2021-05-01 B", "2021_05_02", "2007_06_22,23,24",
		"2019-13-01 bad month", "Zebra", "2021-05-01 A"} {
		if err := os.Mkdir(filepath.Join(dir, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	touch(t, filepath.Join(dir, "file.jpg"))
	children, err := ChildAlbums(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range children {
		got = append(got, c.Name)
	}
	// Dated albums newest first (ties in reverse name order), then the rest
	// ascending; an invalid date makes an album ordinary.
	want := []string{"2021_05_02", "2021-05-01 B", "2021-05-01 A", "2020", "2007_06_22,23,24",
		"2019-13-01 bad month", "Zebra", "apple", "banana"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %q\nwant    %q", got, want)
	}
}

func TestAlbumsAndListMedia(t *testing.T) {
	dir := t.TempDir()
	touch(t, filepath.Join(dir, "B", "x.jpg"))
	touch(t, filepath.Join(dir, "A", "Sub", "y.JPG"))
	touch(t, filepath.Join(dir, "A", "z.txt"))
	touch(t, filepath.Join(dir, ".hidden", "q.jpg"))
	names, err := Albums(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"A", "A/Sub", "B"}; !reflect.DeepEqual(names, want) {
		t.Errorf("Albums = %v, want %v", names, want)
	}
	lib := NewLibrary([]string{"jpg"}, []string{"mp4"})
	files, _ := lib.ListMedia(filepath.Join(dir, "A", "Sub"))
	if len(files) != 1 || filepath.Base(files[0]) != "y.JPG" {
		t.Errorf("ListMedia = %v", files)
	}
	if files, _ := lib.ListMedia(filepath.Join(dir, "A")); len(files) != 0 {
		t.Errorf("only direct media is listed: %v", files)
	}
}

func TestVisibility(t *testing.T) {
	v := Visibility{Allowed: []string{"Greece/Θεσσαλονίκη", "Sadovetz"}}
	for rel, want := range map[string][2]bool{
		"Greece":                 {true, false},
		"Greece/Θεσσαλονίκη":     {true, true},
		"Greece/Θεσσαλονίκη/Sub": {true, true},
		"Greece/Other":           {false, false},
		"Sadovetz":               {true, true},
		"Other":                  {false, false},
	} {
		if got := v.IsVisible(rel); got != want[0] {
			t.Errorf("IsVisible(%q) = %v", rel, got)
		}
		if got := v.ContentAllowed(rel); got != want[1] {
			t.Errorf("ContentAllowed(%q) = %v", rel, got)
		}
	}
	if !(Visibility{}).IsVisible("anything") || !(Visibility{}).ContentAllowed("anything") {
		t.Error("an empty list shows everything")
	}
}
