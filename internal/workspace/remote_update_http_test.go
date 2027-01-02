package workspace

import (
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// serveRemote publishes the fixture's remote over HTTP with a password and
// points origin at it. With lose set, the server applies a push and then
// answers like a gateway that gave up waiting.
func (f *divergedFixture) serveRemote(password string) (lose *atomic.Bool) {
	f.t.Helper()
	backend := filepath.Join(gitTest(f.t, f.root, "--exec-path"), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		f.t.Skip("requires git http-backend")
	}
	gitTest(f.t, f.remote, "config", "http.receivepack", "true")
	handler := &cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + filepath.Dir(f.remote), "GIT_HTTP_EXPORT_ALL=1"}}
	lose = &atomic.Bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, given, _ := r.BasicAuth(); given != "s3cret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if lose.Load() && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/git-receive-pack") {
			handler.ServeHTTP(httptest.NewRecorder(), r)
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	f.t.Cleanup(server.Close)
	address, err := url.Parse(server.URL + "/" + filepath.Base(f.remote))
	if err != nil {
		f.t.Fatal(err)
	}
	if password != "" {
		address.User = url.UserPassword("alice", password)
	}
	gitTest(f.t, f.root, "remote", "set-url", "origin", address.String())
	return lose
}

func TestRemoteUpdateOverHTTP(t *testing.T) {
	t.Parallel()
	for name, password := range map[string]string{"no credentials": "", "wrong password": "nope"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			eachUpdate(t, func(t *testing.T, f *divergedFixture, _ string, run func() func(string) RemoteUpdateResult) {
				f.serveRemote(password)
				started := time.Now()
				result := run()("")
				if result.Outcome != RemoteUpdateFailed || f.remoteOID("feat/x") != f.old || strings.Contains(result.Summary, "nope") {
					t.Fatalf("result %+v", result)
				}
				if waited := time.Since(started); waited > 15*time.Second {
					t.Fatalf("waited %s for credentials nobody can enter", waited)
				}
			})
		})
	}
	t.Run("lost answer", func(t *testing.T) {
		t.Parallel()
		eachUpdate(t, func(t *testing.T, f *divergedFixture, wanted string, run func() func(string) RemoteUpdateResult) {
			f.serveRemote("s3cret").Store(true)
			result := run()("lost")
			if result.Outcome != RemoteUpdateCompleted || f.remoteOID("feat/x") != wanted {
				t.Fatalf("result %+v, remote %q", result, f.remoteOID("feat/x"))
			}
			op, err := f.s.GetGitOperation(f.repo.ID, result.OperationID)
			if err != nil || strings.Contains(op.SanitizedOutput+op.Summary+op.RecoveryCommand, "s3cret") {
				t.Fatalf("operation %+v, %v", op, err)
			}
		})
	})
	t.Run("moved", func(t *testing.T) {
		t.Parallel()
		eachUpdate(t, func(t *testing.T, f *divergedFixture, _ string, run func() func(string) RemoteUpdateResult) {
			f.serveRemote("s3cret")
			execute := run()
			theirs := f.overtake()
			if result := execute(""); result.Outcome != RemoteUpdateMoved || result.RemoteOID != theirs || f.remoteOID("feat/x") != theirs {
				t.Fatalf("result %+v", result)
			}
		})
	})
}
