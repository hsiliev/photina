// Package directory mirrors the album directory layout of a remote Photina
// server and cleans empty directories out of a local tree.
package directory

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hsiliev/photina/src/internal/config"
	"github.com/hsiliev/photina/src/internal/ui"
)

// CreateOptions configures Create.
type CreateOptions struct {
	Host       string // ssh destination, e.g. root@server (user/password left to ssh)
	Dest       string // local directory the layout is mirrored into (default ".")
	ConfigPath string // remote configuration path (default config.DefaultPath)
}

// Create connects to Host with ssh, reads its configuration to learn
// ALBUMS_DIR, lists every directory under it, and recreates that tree as empty
// directories under Dest. ssh is run interactively so it can prompt for the
// user and password when needed; only its standard output is captured.
func Create(o CreateOptions) error {
	if _, err := exec.LookPath("ssh"); err != nil {
		return ui.Errorf("ssh is required to read the remote layout")
	}
	dest := o.Dest
	if dest == "" {
		dest = "."
	}
	configPath := o.ConfigPath
	if configPath == "" {
		configPath = config.DefaultPath
	}

	sess, closeSSH := openSSH(o.Host)
	defer closeSSH()

	albums, err := remoteAlbumsDir(sess, configPath)
	if err != nil {
		return err
	}
	rels, err := remoteDirs(sess, albums)
	if err != nil {
		return err
	}
	rels = recentYears(rels, time.Now().Year())
	created, err := mirror(dest, rels)
	if err != nil {
		return err
	}
	ui.Printf("Created %d new directories under %s, mirrored from %s:%s\n", created, dest, o.Host, albums)
	return nil
}

// remoteAlbumsDir reads the session host's configuration over ssh and returns
// its ALBUMS_DIR (the template default when the key is unset). The text is
// interpreted by src/internal/config, the one config parser, never by a shell.
func remoteAlbumsDir(s *sshSession, configPath string) (string, error) {
	ui.Printf("Reading %s from %s ...\n", configPath, s.host)
	raw, err := s.run("cat -- " + shellQuote(configPath))
	if err != nil {
		return "", ui.Errorf("cannot read %s on %s: %v", configPath, s.host, err)
	}
	c, err := config.Parse(string(raw))
	if err != nil {
		return "", ui.Errorf("cannot parse %s from %s: %v", configPath, s.host, err)
	}
	return c.Get("ALBUMS_DIR", config.DefaultAlbums), nil
}

// remoteDirs lists every directory under albums on the session host, as
// relative paths sorted byte-wise so a parent always precedes its children.
func remoteDirs(s *sshSession, albums string) ([]string, error) {
	ui.Printf("Listing directories under %s:%s ...\n", s.host, albums)
	out, err := s.run("cd -- " + shellQuote(albums) + " && find . -type d")
	if err != nil {
		return nil, ui.Errorf("cannot list directories in %s on %s: %v", albums, s.host, err)
	}
	rels := relDirs(string(out))
	sort.Strings(rels)
	return rels, nil
}

// mirror creates each relative directory under dest, skipping those that
// already exist, and returns how many were newly made.
func mirror(dest string, rels []string) (int, error) {
	created := 0
	for _, rel := range rels {
		target := filepath.Join(dest, rel)
		if isDir(target) {
			continue
		}
		if err := os.MkdirAll(target, 0o755); err != nil {
			return created, ui.Errorf("cannot create %s: %v", target, err)
		}
		ui.Printf("Created: %s\n", target)
		created++
	}
	return created, nil
}

// Cleanup removes empty directories under dir, deepest first. Files and
// symbolic links are never touched, and dir itself is kept even when it ends
// up empty.
func Cleanup(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ui.Errorf("invalid directory: %s", dir)
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return ui.Errorf("not a directory: %s", dir)
	}
	removed := 0
	if _, err := removeEmpty(abs, &removed); err != nil {
		return err
	}
	ui.Printf("Removed %d empty directories under %s\n", removed, abs)
	return nil
}

// removeEmpty removes the empty subdirectories of path and reports whether
// path is itself empty afterwards. Only real subdirectories are entered, so a
// symbolic link (IsDir is false for it) keeps its parent and is never removed.
func removeEmpty(path string, removed *int) (bool, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, ui.Errorf("cannot read %s: %v", path, err)
	}
	remaining := 0
	for _, e := range entries {
		if e.IsDir() {
			child := filepath.Join(path, e.Name())
			empty, err := removeEmpty(child, removed)
			if err != nil {
				return false, err
			}
			if empty {
				if err := os.Remove(child); err != nil {
					return false, ui.Errorf("cannot remove %s: %v", child, err)
				}
				ui.Printf("Removed: %s\n", child)
				*removed++
				continue
			}
		}
		remaining++
	}
	return remaining == 0, nil
}

// sshSession runs several remote commands over one multiplexed ssh
// connection, so the user authenticates at most once. The first run opens a
// master connection (ControlMaster) that later runs reuse through a control
// socket; closeSSH shuts it down.
type sshSession struct {
	host string
	sock string // ssh control socket path
}

// openSSH prepares a multiplexed session to host and returns a function that
// closes the shared connection. Nothing connects until the first run.
func openSSH(host string) (*sshSession, func()) {
	s := &sshSession{
		host: host,
		sock: filepath.Join(os.TempDir(), fmt.Sprintf("photina-ssh-%d.sock", os.Getpid())),
	}
	_ = os.Remove(s.sock) // clear a stale socket from a crashed earlier run
	closeSSH := func() {
		_ = exec.Command("ssh", "-o", "ControlPath="+s.sock, "-O", "exit", host).Run()
		_ = os.Remove(s.sock)
	}
	return s, closeSSH
}

// run executes "ssh host remoteCmd" on the shared connection, returning its
// standard output. The user's terminal stays connected so the first run can
// prompt for credentials or a host key; ssh diagnostics go to our standard
// error. ControlPersist keeps the connection briefly so the next run reuses it.
func (s *sshSession) run(remoteCmd string) ([]byte, error) {
	cmd := exec.Command("ssh",
		"-o", "ControlMaster=auto",
		"-o", "ControlPath="+s.sock,
		"-o", "ControlPersist=30",
		s.host, remoteCmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = ui.Stderr
	cmd.Stdin = os.Stdin
	err := cmd.Run()
	return out.Bytes(), err
}

// relDirs turns "find . -type d" output into clean relative paths, dropping
// the "." root entry and the leading "./".
func relDirs(find string) []string {
	var dirs []string
	for _, line := range strings.Split(find, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || line == "." {
			continue
		}
		dirs = append(dirs, strings.TrimPrefix(line, "./"))
	}
	return dirs
}

// leadingYear matches a directory name that is a four-digit year, optionally
// followed by a non-digit and more text, e.g. "2018" or
// "2018_08_14-25 - Елена, Соколски манастир, Шипка". The non-digit boundary
// keeps "12345" or "20180" from being read as a year.
var leadingYear = regexp.MustCompile(`^([0-9]{4})([^0-9].*)?$`)

// recentYears drops any path that passes through a year directory older than
// one year before currentYear. A directory counts as a year when its name is
// or begins with a four-digit year; non-year directories, the years
// currentYear-1 and currentYear, and any future year are all kept.
func recentYears(rels []string, currentYear int) []string {
	cutoff := currentYear - 1
	var out []string
	for _, rel := range rels {
		if !hasOldYear(rel, cutoff) {
			out = append(out, rel)
		}
	}
	return out
}

// hasOldYear reports whether any component of rel begins with a four-digit
// year below cutoff.
func hasOldYear(rel string, cutoff int) bool {
	for _, comp := range strings.Split(rel, "/") {
		if y, ok := dirYear(comp); ok && y < cutoff {
			return true
		}
	}
	return false
}

// dirYear returns the four-digit year a directory name is or begins with (2018
// for both "2018" and "2018_08_14-25 - Елена"), and whether it has one.
func dirYear(name string) (int, bool) {
	m := leadingYear.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	y, _ := strconv.Atoi(m[1])
	return y, true
}

// shellQuote wraps s so a POSIX shell sees it as one literal word.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
