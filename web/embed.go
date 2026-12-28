// Package web holds the browser UI. The files are embedded into the Go
// binary, so deeptronics is a single program with nothing to install.
package web

import "embed"

//go:embed index.html app.js parts.js style.css vendor
var FS embed.FS
