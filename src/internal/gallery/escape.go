package gallery

import (
	"strings"
)

var (
	htmlReplacer = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	// URL path components must pass through URLEscape: ampersands become %26
	// so nested album URLs stay valid in HTML attributes, JavaScript and
	// Caddy requests.
	urlReplacer = strings.NewReplacer("%", "%25", " ", "%20", "#", "%23", "?", "%3F", "&", "%26", `"`, "%22", "'", "%27")
	jsReplacer  = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`)
)

// HTMLEscape escapes text for an HTML attribute.
func HTMLEscape(s string) string { return htmlReplacer.Replace(s) }

// URLEscape escapes the characters that break a URL path inside HTML,
// JavaScript or Caddy matchers. Slashes and non-ASCII text stay as they are.
func URLEscape(s string) string { return urlReplacer.Replace(s) }

// JSEscape escapes text for a double-quoted JavaScript string.
func JSEscape(s string) string { return jsReplacer.Replace(s) }

// formatTemplate applies a template the way the Bash printf did: each %s takes
// the next argument (empty when there are none left), %% is a percent sign,
// and the backslash escapes \\ \" \n \r \t are decoded.
func formatTemplate(format string, args ...string) string {
	var b strings.Builder
	next := 0
	for i := 0; i < len(format); i++ {
		c := format[i]
		switch {
		case c == '%' && i+1 < len(format) && format[i+1] == 's':
			if next < len(args) {
				b.WriteString(args[next])
			}
			next++
			i++
		case c == '%' && i+1 < len(format) && format[i+1] == '%':
			b.WriteByte('%')
			i++
		case c == '\\' && i+1 < len(format):
			i++
			switch format[i] {
			case '\\':
				b.WriteByte('\\')
			case '"':
				b.WriteByte('"')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte('\\')
				b.WriteByte(format[i])
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
