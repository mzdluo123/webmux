//go:build linux || windows

package multigate

import (
	"net/http"
	"net/url"
	"testing"
)

func TestTerminalRoutesAllowsFileTransferAndCodeReads(t *testing.T) {
	const session = "abcdefgh"
	allowed := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/sessions/" + session + "/upload"},
		{http.MethodGet, "/api/sessions/" + session + "/upload"},
		{http.MethodPost, "/api/sessions/" + session + "/uploads/dir"},
		{http.MethodPost, "/api/sessions/" + session + "/code/upload"},
		{http.MethodPost, "/api/sessions/" + session + "/code/check"},
		{http.MethodGet, "/api/sessions/" + session + "/code/context"},
		{http.MethodGet, "/api/sessions/" + session + "/code/tree"},
		{http.MethodGet, "/api/sessions/" + session + "/code/files"},
		{http.MethodGet, "/api/sessions/" + session + "/code/directory"},
		{http.MethodGet, "/api/sessions/" + session + "/code/locate"},
		{http.MethodGet, "/api/sessions/" + session + "/code/node"},
		{http.MethodGet, "/api/sessions/" + session + "/code/archive"},
		{http.MethodPost, "/api/sessions/" + session + "/code/mkdir"},
		{http.MethodPost, "/api/uploads"},
		{http.MethodGet, "/api/fs/dirs"},
	}

	for _, tt := range allowed {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			r := &http.Request{Method: tt.method, URL: &url.URL{Path: tt.path}}
			if !TerminalRoutes(r) {
				t.Fatalf("TerminalRoutes denied %s %s", tt.method, tt.path)
			}
		})
	}
}

func TestTerminalRoutesDeniesFileMutationAndRawPreview(t *testing.T) {
	const session = "abcdefgh"
	forbidden := []struct {
		method string
		path   string
	}{
		{http.MethodDelete, "/api/sessions/" + session + "/upload"},
		{http.MethodGet, "/api/sessions/" + session + "/uploads/dir"},
		{http.MethodDelete, "/api/sessions/" + session + "/uploads/dir"},
		{http.MethodGet, "/api/sessions/" + session + "/code/upload"},
		{http.MethodDelete, "/api/sessions/" + session + "/code/upload"},
		{http.MethodGet, "/api/sessions/" + session + "/code/check"},
		{http.MethodDelete, "/api/sessions/" + session + "/code/check"},
		{http.MethodPost, "/api/sessions/" + session + "/code/context"},
		{http.MethodPost, "/api/sessions/" + session + "/code/tree"},
		{http.MethodPost, "/api/sessions/" + session + "/code/files"},
		{http.MethodPost, "/api/sessions/" + session + "/code/directory"},
		{http.MethodPost, "/api/sessions/" + session + "/code/locate"},
		{http.MethodPost, "/api/sessions/" + session + "/code/node"},
		{http.MethodPost, "/api/sessions/" + session + "/code/archive"},
		{http.MethodDelete, "/api/sessions/" + session + "/code/node"},
		{http.MethodPost, "/api/sessions/" + session + "/code/rename"},
		{http.MethodDelete, "/api/sessions/" + session + "/code/rename"},
		{http.MethodGet, "/api/sessions/" + session + "/code/preview"},
		{http.MethodGet, "/api/sessions/" + session + "/code/raw"},
		{http.MethodGet, "/api/sessions/" + session + "/code/file"},
		{http.MethodGet, "/api/sessions/" + session + "/code/snapshots/abcdefgh/raw"},
		{http.MethodGet, "/api/uploads"},
		{http.MethodPost, "/api/fs/dirs"},
		{http.MethodGet, "/api/fs/mkdir"},
		{http.MethodPost, "/api/fs/mkdir"},
		{http.MethodGet, "/api/sessions/not valid/upload"},
		{http.MethodGet, "/api/sessions/" + session + "/code/../../preview"},
		{http.MethodGet, "/api/unreviewed/files"},
	}

	for _, tt := range forbidden {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			r := &http.Request{Method: tt.method, URL: &url.URL{Path: tt.path}}
			if TerminalRoutes(r) {
				t.Fatalf("TerminalRoutes allowed %s %s", tt.method, tt.path)
			}
		})
	}
}
