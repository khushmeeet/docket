// Package web holds the templates and static files. They are embedded in the binary.
package web

import "embed"

//go:embed static templates
var FS embed.FS
