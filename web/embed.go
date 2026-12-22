package web

import "embed"

// Files holds the embedded static assets for the 3-screen web client.
//
//go:embed index.html app.js
var Files embed.FS
