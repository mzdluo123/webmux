//go:build linux

package multigate

import (
	"archive/zip"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

const fleetTerminalAssetsRoute = coordinatorMount + "/terminal-assets/"
const fleetTerminalZipPrefix = "fleet-coordinator/"
const maxFleetTerminalAsset = 512 << 10

var fleetTerminalTypes = map[string]string{
	"ui.js": "text/javascript; charset=utf-8", "path.js": "text/javascript; charset=utf-8",
	"transport.js": "text/javascript; charset=utf-8", "xterm.mjs": "text/javascript; charset=utf-8",
	"fit.mjs": "text/javascript; charset=utf-8", "xterm.css": "text/css; charset=utf-8",
	"xterm-license.txt": "text/plain; charset=utf-8", "fit-license.txt": "text/plain; charset=utf-8",
}

func (f *FleetCoordinator) BrowserTerminalAssets(bundle *zip.Reader) (http.Handler, error) {
	missing := errors.New("missing reviewed coordinator terminal assets")
	if !f.HasBrowserAssignments() || bundle == nil {
		return nil, missing
	}
	assets := make(map[string][]byte, len(fleetTerminalTypes))
	for _, item := range bundle.File {
		name, ok := strings.CutPrefix(item.Name, fleetTerminalZipPrefix)
		if !ok || fleetTerminalTypes[name] == "" {
			continue
		}
		if assets[name] != nil || item.UncompressedSize64 == 0 || item.UncompressedSize64 > maxFleetTerminalAsset || !item.Mode().IsRegular() {
			return nil, missing
		}
		in, err := item.Open()
		if err != nil {
			return nil, missing
		}
		data, err := io.ReadAll(io.LimitReader(in, maxFleetTerminalAsset+1))
		_ = in.Close()
		if err != nil || len(data) == 0 || len(data) > maxFleetTerminalAsset {
			return nil, missing
		}
		assets[name] = data
	}
	if len(assets) != len(fleetTerminalTypes) {
		return nil, missing
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, fleetTerminalAssetsRoute)
		data := assets[name]
		if !ok || len(data) == 0 || r.Method != http.MethodGet || r.TLS == nil || r.Host != f.host ||
			r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery ||
			r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			http.NotFound(w, r)
			return
		}
		site := r.Header.Values("Sec-Fetch-Site")
		if len(site) > 1 || len(site) == 1 && site[0] != "same-origin" {
			http.NotFound(w, r)
			return
		}
		_, actor := f.sessions.session(r)
		if actor.lifetime == nil || actor.lifetime.Err() != nil || !multiregistry.ValidSourceIP(actor.sourceIP) ||
			requestClientAddr(r, f.sessions.trustedProxies) != actor.sourceIP {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", fleetTerminalTypes[name])
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		_, _ = w.Write(data)
	}), nil
}
