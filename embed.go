// Package photina holds the files the binary embeds: the page and Caddy
// templates and the static assets. They live in the repository root, next to
// the Go sources under src/, and go:embed cannot reach outside its package
// directory, so the embedding happens here.
package photina

import "embed"

// Files is the embedded templates/ and assets/ tree.
//
//go:embed templates assets
var Files embed.FS
