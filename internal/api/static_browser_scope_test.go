package api

import (
	"bytes"
	"strings"
	"testing"
)

func TestScopedBrowserEntryOnlyInjectsValidatedOpaqueMeta(t *testing.T) {
	t.Parallel()
	head := []byte(`<meta name="webmux-base-path" content="" />`)
	body := append([]byte(`<html lang="zh-CN">`), head...)
	opaque := strings.Repeat("A", 43)
	actual := scopedBrowserEntry(body, opaque, opaque, "/lab")
	if !bytes.Contains(actual, []byte(`name="webmux-browser-scope" content="`+opaque+`"`)) ||
		!bytes.Contains(actual, head) || !bytes.Contains(actual, []byte(`data-webmux-base="/lab"`)) ||
		!bytes.Contains(actual, []byte(`data-webmux-browser-expected="`+opaque+`"`)) || bytes.Contains(body, []byte("webmux-browser-scope")) {
		t.Fatal("unexpected embedded-entry mutation")
	}
	if scopedBrowserEntry(body, "", opaque, "") != nil || scopedBrowserEntry(body, opaque, "", "") != nil ||
		scopedBrowserEntry(body, strings.Repeat("A", 42)+`"`, opaque, "") != nil ||
		scopedBrowserEntry([]byte("<p>Not the embedded application</p>"), opaque, opaque, "") != nil ||
		scopedBrowserEntry(body, opaque, opaque, `/a"`) != nil ||
		scopedBrowserEntry(bytes.Repeat(body, 2), opaque, opaque, "") != nil {
		t.Fatal("invalid shared bootstrap must fail closed")
	}
}
