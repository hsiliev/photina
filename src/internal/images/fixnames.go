package images

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hsiliev/photina/src/internal/ui"
)

// FixNamesOptions configure FixNames.
type FixNamesOptions struct {
	Dir       string
	DryRun    bool
	MaxLength int // characters; default 100, minimum 8
}

var (
	mangledName = regexp.MustCompile(`^[A-Z0-9]{6}~[A-Z0-9](\.[A-Za-z0-9]{1,3})?$`)
	stemExt     = regexp.MustCompile(`^(.+)(\.[A-Za-z0-9]{1,8})$`)
)

// hasForbiddenCharacter reports names SMB cannot store: \ : * ? " < > |,
// control characters, and the private-use characters U+F020-U+F029 that a
// mapposix CIFS mount shows in their place.
func hasForbiddenCharacter(name string) bool {
	for _, r := range name {
		if strings.ContainsRune(`\:*?"<>|`, r) || unicode.IsControl(r) || (r >= 0xF020 && r <= 0xF029) {
			return true
		}
	}
	return false
}

// shortenName replaces the middle of the stem with "…" when the name exceeds
// maxLength characters or 255 bytes; a short extension of a file is kept.
func shortenName(name string, isDir bool, maxLength int) string {
	stem, ext := name, ""
	if !isDir {
		if m := stemExt.FindStringSubmatch(name); m != nil {
			stem, ext = m[1], m[2]
		}
	}
	if utf8.RuneCountInString(name) <= maxLength && len(name) <= 255 {
		return name
	}
	out := name
	stemRunes := []rune(stem)
	for allowed := maxLength - utf8.RuneCountInString(ext); allowed > 2; allowed-- {
		keep := allowed - 1
		head := keep - keep/2
		var b strings.Builder
		b.WriteString(string(stemRunes[:min(head, len(stemRunes))]))
		b.WriteString("…")
		if tail := keep / 2; tail > 0 && tail <= len(stemRunes) {
			b.WriteString(string(stemRunes[len(stemRunes)-tail:]))
		}
		b.WriteString(ext)
		out = b.String()
		if len(out) <= 255 {
			return out
		}
	}
	return out
}

// candidate mirrors the find prefilter: only these names need a closer look.
func candidate(name string, maxLength int) bool {
	return utf8.RuneCountInString(name) > maxLength ||
		strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") ||
		hasForbiddenCharacter(name) ||
		(utf8.RuneCountInString(name) >= 8 && mangledName.MatchString(name))
}

// FixNames makes the names below the directory SMB-safe: it deletes empty
// files, trims trailing spaces and dots, shortens overlong names, and reports
// names it cannot fix. It returns ui.Status(1) when anything was skipped,
// forbidden or mangled.
func FixNames(o FixNamesOptions) error {
	abs, err := filepath.Abs(o.Dir)
	if err != nil {
		return ui.Errorf("directory does not exist: %s", o.Dir)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	info, err := os.Stat(abs)
	if err != nil {
		return ui.Errorf("directory does not exist: %s", o.Dir)
	}
	if !info.IsDir() {
		return ui.Errorf("not a directory: %s", o.Dir)
	}
	ui.Printf("Scanning %s ...\n", abs)

	// Delete empty regular files first.
	deleted := 0
	_ = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == abs || !d.Type().IsRegular() {
			return nil
		}
		if st, err := d.Info(); err == nil && st.Size() == 0 {
			if o.DryRun {
				ui.Printf("Would delete empty file: %s\n", p)
			} else {
				_ = os.Remove(p)
				ui.Printf("Deleted empty file: %s\n", p)
			}
			deleted++
		}
		return nil
	})

	// Children before parents, so renaming a directory never invalidates the
	// paths still to be processed.
	var paths []string
	var walk func(dir string)
	walk = func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if e.IsDir() {
				walk(p)
			}
			if candidate(e.Name(), o.MaxLength) {
				paths = append(paths, p)
			}
		}
	}
	walk(abs)

	renamed, skipped := 0, 0
	var forbidden, mangled []string
	for _, p := range paths {
		parent, name := filepath.Dir(p), filepath.Base(p)
		trimmed := strings.TrimRight(name, " .")
		if trimmed == "" && name != "" {
			ui.Warnf("name consists only of spaces or dots; skipping: %s", p)
			skipped++
			continue
		}
		st, err := os.Lstat(p)
		isDir := err == nil && st.IsDir()
		trimmed = shortenName(trimmed, isDir, o.MaxLength)
		if trimmed == name {
			if mangledName.MatchString(name) && err != nil {
				mangled = append(mangled, p)
			} else if hasForbiddenCharacter(name) {
				forbidden = append(forbidden, p)
			}
			continue
		}
		target := filepath.Join(parent, trimmed)
		if _, err := os.Lstat(target); err == nil {
			ui.Warnf("target already exists; skipping: %s -> %s", p, target)
			skipped++
			continue
		}
		if o.DryRun {
			ui.Printf("Would rename: %s -> %s\n", p, target)
		} else {
			if err := os.Rename(p, target); err != nil {
				ui.Warnf("cannot rename %s: %v", p, err)
				skipped++
				continue
			}
			ui.Printf("Renamed: %s -> %s\n", p, target)
		}
		renamed++
		if hasForbiddenCharacter(trimmed) {
			forbidden = append(forbidden, target)
		}
	}

	sort.Strings(mangled)
	if len(mangled) > 0 {
		ui.Warnf("%d SMB-mangled alias(es) cannot be opened; the real name probably ends with a space or dot. Rename them via FTP/SFTP or on the server:", len(mangled))
		for _, m := range mangled {
			ui.Errf("  mangled: %s\n", m)
		}
	}
	if len(forbidden) > 0 {
		ui.Warnf("%d name(s) contain characters SMB cannot store; rename them manually:", len(forbidden))
		for _, f := range forbidden {
			ui.Errf("  forbidden: %s\n", f)
		}
	}
	if o.DryRun {
		ui.Printf("Would rename %d item(s); skipped %d; forbidden %d; mangled %d.\n", renamed, skipped, len(forbidden), len(mangled))
		ui.Printf("Would delete %d empty file(s).\n", deleted)
	} else {
		ui.Printf("Renamed %d item(s); skipped %d; forbidden %d; mangled %d.\n", renamed, skipped, len(forbidden), len(mangled))
		ui.Printf("Deleted %d empty file(s).\n", deleted)
	}
	if skipped != 0 || len(forbidden) != 0 || len(mangled) != 0 {
		return ui.Status(1)
	}
	return nil
}
