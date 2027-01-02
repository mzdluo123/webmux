// Package deploy embeds the example configuration used by `webmux config init`
// and the default cluster server catalog assets.
package deploy

import "embed"

// ConfigExample is deploy/config.example.toml.
//
//go:embed config.example.toml
var ConfigExample string

// MasterCatalogFS holds the default cluster server catalog UI assets under multi/master/.
//
//go:embed multi/master/index.html multi/master/master.css multi/master/servers.js
var MasterCatalogFS embed.FS
