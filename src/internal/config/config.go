// Package config reads Photina's configuration file. The file keeps its
// historical Bash syntax (KEY=value, KEY="value", KEY=(a "b c"), comments and
// ${VAR:-default} expansions) so existing /etc/photina/photina.conf files keep
// working, but it is parsed here; nothing is executed. Command substitution
// and other shell features are rejected with the line number.
package config

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/hsiliev/photina/src/internal/ui"
)

// Default locations and values, matching the configuration template.
const (
	DefaultPath       = "/etc/photina/photina.conf"
	DefaultAlbums     = "/mnt/gallery/albums"
	DefaultOutput     = "/mnt/gallery/dist"
	DefaultThumbnails = "/mnt/gallery/thumbnails"
	DefaultMetadata   = "/mnt/gallery/metadata"
	DefaultCaddyfile  = "/etc/caddy/Caddyfile"
)

// Config holds the parsed variables and arrays.
type Config struct {
	Path   string
	vars   map[string]string
	arrays map[string][]string
}

// Path returns the configuration file path: PHOTINA_CONFIG or the default.
func FilePath() string {
	if p := os.Getenv("PHOTINA_CONFIG"); p != "" {
		return p
	}
	return DefaultPath
}

// Load reads the configuration file, warning when it is not private.
func Load() (*Config, error) {
	path := FilePath()
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil, ui.Errorf("configuration file does not exist: %s", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		ui.Warnf("%s must be private; run chmod 600 '%s'", path, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, ui.Errorf("cannot read %s: %v", path, err)
	}
	c, err := Parse(string(data))
	if err != nil {
		return nil, ui.Errorf("%s: %v", path, err)
	}
	c.Path = path
	return c, nil
}

// Parse parses configuration text.
func Parse(text string) (*Config, error) {
	c := &Config{vars: map[string]string{}, arrays: map[string][]string{}}
	p := &parser{src: []rune(text), line: 1, cfg: c}
	if err := p.parse(); err != nil {
		return nil, err
	}
	return c, nil
}

// Get returns a scalar variable or def when it is unset or empty.
func (c *Config) Get(name, def string) string {
	if v := c.vars[name]; v != "" {
		return v
	}
	return def
}

// Array returns an array variable, or def when unset. A scalar counts as a
// one-element array, as in Bash.
func (c *Config) Array(name string, def []string) []string {
	if a, ok := c.arrays[name]; ok {
		return a
	}
	if v := c.vars[name]; v != "" {
		return []string{v}
	}
	return def
}

// Require fails unless each named variable is set and non-empty.
func (c *Config) Require(names ...string) error {
	for _, n := range names {
		if c.Get(n, "") == "" {
			return ui.Errorf("%s must be set in %s", n, c.Path)
		}
	}
	return nil
}

var (
	positiveInt = regexp.MustCompile(`^[1-9][0-9]*$`)
	modeName    = regexp.MustCompile(`^[A-Za-z]+$`)
	hostName    = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)
)

// PositiveInt reads a positive integer variable with a default.
func (c *Config) PositiveInt(name string, def int) (int, error) {
	v := c.Get(name, "")
	if v == "" {
		return def, nil
	}
	if !positiveInt.MatchString(v) {
		return 0, ui.Errorf("%s must be a positive integer", name)
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, ui.Errorf("%s must be a positive integer", name)
	}
	return n, nil
}

// DisplayMode returns THUMBNAIL_DISPLAY_MODE (default cascading).
func (c *Config) DisplayMode() (string, error) {
	v := c.Get("THUMBNAIL_DISPLAY_MODE", "cascading")
	if !modeName.MatchString(v) {
		return "", ui.Errorf("THUMBNAIL_DISPLAY_MODE must be a mode name")
	}
	return v, nil
}

// HostPort returns the validated HOST and PORT.
func (c *Config) HostPort() (string, string, error) {
	host := c.Get("HOST", "localhost")
	port := c.Get("PORT", "443")
	if !hostName.MatchString(host) {
		return "", "", ui.Errorf("HOST must be a hostname")
	}
	n, err := strconv.Atoi(port)
	if err != nil || !positiveInt.MatchString(port) || n > 65535 {
		return "", "", ui.Errorf("PORT must be between 1 and 65535")
	}
	return host, port, nil
}

// ImageExtensions and VideoExtensions list the media extensions without dots.
func (c *Config) ImageExtensions() []string {
	return c.Array("IMAGE_EXTENSIONS", strings.Fields("jpg jpeg png gif webp bmp tif tiff avif heic heif"))
}

func (c *Config) VideoExtensions() []string {
	return c.Array("VIDEO_EXTENSIONS", strings.Fields("mp4 m4v mov mkv webm avi mpeg mpg ts mts"))
}

type parser struct {
	src  []rune
	pos  int
	line int
	cfg  *Config
}

func (p *parser) errf(format string, args ...any) error {
	return fmt.Errorf("line %d: %s", p.line, fmt.Sprintf(format, args...))
}

func (p *parser) eof() bool { return p.pos >= len(p.src) }

func (p *parser) peek() rune {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func isNameStart(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isNameChar(r rune) bool { return isNameStart(r) || (r >= '0' && r <= '9') }

func (p *parser) skipBlanks() {
	for !p.eof() && (p.peek() == ' ' || p.peek() == '\t') {
		p.pos++
	}
}

func (p *parser) skipComment() {
	if p.peek() == '#' {
		for !p.eof() && p.peek() != '\n' {
			p.pos++
		}
	}
}

func (p *parser) parse() error {
	for !p.eof() {
		p.skipBlanks()
		p.skipComment()
		if p.eof() {
			break
		}
		if p.peek() == '\n' {
			p.pos++
			p.line++
			continue
		}
		if p.peek() == '\r' {
			p.pos++
			continue
		}
		if err := p.assignment(); err != nil {
			return err
		}
	}
	return nil
}

func (p *parser) assignment() error {
	if !isNameStart(p.peek()) {
		return p.errf("unsupported syntax")
	}
	start := p.pos
	for !p.eof() && isNameChar(p.peek()) {
		p.pos++
	}
	name := string(p.src[start:p.pos])
	if p.peek() != '=' {
		return p.errf("unsupported syntax: expected %s=...", name)
	}
	p.pos++
	if p.peek() == '(' {
		p.pos++
		words, err := p.arrayWords()
		if err != nil {
			return err
		}
		p.cfg.arrays[name] = words
		delete(p.cfg.vars, name)
	} else {
		word, err := p.word()
		if err != nil {
			return err
		}
		p.cfg.vars[name] = word
		delete(p.cfg.arrays, name)
	}
	p.skipBlanks()
	p.skipComment()
	if !p.eof() && p.peek() != '\n' && p.peek() != '\r' {
		return p.errf("unexpected text after the value of %s", name)
	}
	return nil
}

func (p *parser) arrayWords() ([]string, error) {
	words := []string{}
	for {
		p.skipBlanks()
		p.skipComment()
		if p.eof() {
			return nil, p.errf("unterminated array")
		}
		switch p.peek() {
		case ')':
			p.pos++
			return words, nil
		case '\n':
			p.pos++
			p.line++
		case '\r':
			p.pos++
		default:
			w, err := p.word()
			if err != nil {
				return nil, err
			}
			words = append(words, w)
		}
	}
}

// word reads one shell word: adjacent quoted and unquoted parts.
func (p *parser) word() (string, error) {
	var b strings.Builder
	for !p.eof() {
		r := p.peek()
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == ')':
			return b.String(), nil
		case r == '#' && b.Len() == 0:
			return b.String(), nil
		case r == '\'':
			p.pos++
			for !p.eof() && p.peek() != '\'' {
				if p.peek() == '\n' {
					p.line++
				}
				b.WriteRune(p.peek())
				p.pos++
			}
			if p.eof() {
				return "", p.errf("unterminated quote")
			}
			p.pos++
		case r == '"':
			p.pos++
			if err := p.doubleQuoted(&b); err != nil {
				return "", err
			}
		case r == '\\':
			p.pos++
			if p.eof() {
				return "", p.errf("trailing backslash")
			}
			if p.peek() == '\n' {
				p.line++
			} else {
				b.WriteRune(p.peek())
			}
			p.pos++
		case r == '$':
			if err := p.expansion(&b); err != nil {
				return "", err
			}
		case r == '`' || r == '(' || r == '|' || r == ';' || r == '&' || r == '<' || r == '>':
			return "", p.errf("unsupported shell syntax %q", r)
		default:
			b.WriteRune(r)
			p.pos++
		}
	}
	return b.String(), nil
}

func (p *parser) doubleQuoted(b *strings.Builder) error {
	for {
		if p.eof() {
			return p.errf("unterminated quote")
		}
		r := p.peek()
		switch r {
		case '"':
			p.pos++
			return nil
		case '\\':
			p.pos++
			if p.eof() {
				return p.errf("unterminated quote")
			}
			n := p.peek()
			if n == '$' || n == '`' || n == '"' || n == '\\' {
				b.WriteRune(n)
			} else if n == '\n' {
				p.line++
			} else {
				b.WriteRune('\\')
				b.WriteRune(n)
			}
			p.pos++
		case '$':
			if err := p.expansion(b); err != nil {
				return err
			}
		case '`':
			return p.errf("command substitution is not supported")
		default:
			if r == '\n' {
				p.line++
			}
			b.WriteRune(r)
			p.pos++
		}
	}
}

// expansion handles $NAME, ${NAME} and ${NAME:-default}.
func (p *parser) expansion(b *strings.Builder) error {
	p.pos++ // $
	if p.peek() == '(' {
		return p.errf("command substitution is not supported")
	}
	if p.peek() == '{' {
		p.pos++
		start := p.pos
		for !p.eof() && p.peek() != '}' {
			p.pos++
		}
		if p.eof() {
			return p.errf("unterminated ${")
		}
		body := string(p.src[start:p.pos])
		p.pos++
		name, def, hasDefault := strings.Cut(body, ":-")
		if !hasDefault {
			if strings.ContainsAny(body, "#%/:+=?^,@!") {
				return p.errf("unsupported expansion ${%s}", body)
			}
			name = body
		}
		for _, r := range name {
			if !isNameChar(r) {
				return p.errf("unsupported expansion ${%s}", body)
			}
		}
		v := p.lookup(name)
		if v == "" && hasDefault {
			v = def
		}
		b.WriteString(v)
		return nil
	}
	if !isNameStart(p.peek()) {
		b.WriteRune('$')
		return nil
	}
	start := p.pos
	for !p.eof() && isNameChar(p.peek()) {
		p.pos++
	}
	b.WriteString(p.lookup(string(p.src[start:p.pos])))
	return nil
}

func (p *parser) lookup(name string) string {
	if v, ok := p.cfg.vars[name]; ok {
		return v
	}
	return os.Getenv(name)
}
