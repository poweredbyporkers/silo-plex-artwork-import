package main

import (
	"embed"
	_ "embed"

	"github.com/poweredbyporkers/silo-plugin-common/kit"
)

//go:embed manifest.json
var manifestJSON []byte

//go:embed ui/index.html ui/app.js
var uiFS embed.FS

func main() {
	kit.Serve(manifestJSON, uiFS, newApp(kit.HostState{}))
}
