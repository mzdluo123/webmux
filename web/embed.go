package web

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"sync"
)

// Assets returns production resources built by pnpm before go build. Opening
// the embedded ZIP is deferred until first use so internal subcommands such as
// ptyd do not parse frontend assets at package init time.
var Assets = sync.OnceValue(embeddedAssets)

//go:embed dist/embed.zip
var archive []byte

func embeddedAssets() *zip.Reader {
	assets, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		panic("invalid embedded frontend archive: " + err.Error())
	}
	return assets
}
