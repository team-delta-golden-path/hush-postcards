// Package web holds the front end, so the whole app is one file.
package web

import "embed"

//go:embed index.html style.css app.js icon.svg fonts/*.woff2
var Files embed.FS
