package webbase

import (
	"path"
	"strings"
)

// ManagedBundlePath classifies only built application resources common to all
// actors. No document, manifest with a base URL, user file or API is included.
func ManagedBundlePath(name string) bool {
	if !strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || path.Clean(name) != name {
		return false
	}
	if name == "/_app/version.json" {
		return true
	}
	parts := strings.Split(name[1:], "/")
	if len(parts) == 2 && parts[0] == "fonts" {
		return path.Ext(parts[1]) == ".woff2" && bundleFileName(parts[1])
	}
	if len(parts) != 4 || parts[0] != "_app" || parts[1] != "immutable" {
		return false
	}
	group, filename := parts[2], parts[3]
	extension := path.Ext(filename)
	switch group {
	case "entry", "nodes", "chunks":
		if extension != ".js" && extension != ".mjs" {
			return false
		}
	case "assets":
		switch extension {
		case ".js", ".mjs", ".css", ".woff", ".woff2", ".png", ".svg", ".jpg", ".jpeg", ".webp", ".wasm":
		default:
			return false
		}
	default:
		return false
	}
	return bundleFileName(filename)
}

func bundleFileName(filename string) bool {
	stem := strings.TrimSuffix(filename, path.Ext(filename))
	if stem == "" || len(stem) > 128 {
		return false
	}
	for _, part := range strings.Split(stem, ".") {
		if part == "" {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}
