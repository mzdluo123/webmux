//go:build linux

package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestMultiServiceDispatchDoesNotChangeLegacyCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"-h"}, {"help"}, {"serve"}, {"multi-worker"}, {"multi-gatewayx"}, {"--multi-launcher"}} {
		if code, handled := multiServiceDispatch(args, io.Discard, io.Discard); handled {
			t.Fatalf("legacy arguments %q intercepted with code %d", args, code)
		}
	}
}

func TestMultiServiceGatewayHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	code, handled := multiServiceDispatch([]string{"multi-gateway", "-h"}, &out, &errOut)
	if !handled || code != 0 || !strings.Contains(out.String(), "multi-gateway") || errOut.Len() != 0 {
		t.Fatalf("handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errOut.String())
	}
}
