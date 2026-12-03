package threadread

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rainchan/webmux/internal/localclient"
)

func TestReaderPreservesFrozenScope(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   string
		itemID string
	}{
		{"page", `{"view":"activity","snapshotId":"instance_scope1","afterPosition":"2","textOffset":3}`, ""},
		{"item", `{"view":"activity","snapshotId":"instance_scope1","afterPosition":"2","textOffset":3,"itemId":"item+1"}`, "item+1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query := r.URL.Query()
				if query.Has("itemId") != (tc.itemID != "") || query.Get("itemId") != tc.itemID {
					t.Errorf("unexpected itemId in %s", r.URL.RawQuery)
				}
				if r.URL.Path != "/api/sessions/runtime-1/handoff-history" || query.Get("snapshotId") != "instance_scope1" || query.Get("afterPosition") != "2" || query.Get("textOffset") != "3" {
					t.Errorf("request: %s", r.URL)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"snapshotId": "instance_scope1", "records": []any{}, "more": false})
			}))
			defer server.Close()
			client, err := localclient.NewTCP(server.URL, "test-owner-token")
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			reader := Reader{Client: client, SessionID: "runtime-1"}
			result, err := reader.Read(context.Background(), json.RawMessage(tc.args))
			if err != nil || !result.Done || result.SnapshotID != "instance_scope1" {
				t.Fatalf("result %+v %v", result, err)
			}
		})
	}
}
