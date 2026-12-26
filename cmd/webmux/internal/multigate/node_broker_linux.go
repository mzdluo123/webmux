//go:build linux

package multigate

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

// LocalTerminalGrant is populated by a node's trusted target-owned inventory
// after an existing local terminal is published for one exact owner. Neither
// a browser nor a remote node may announce a UID, socket or worker generation.
type LocalTerminalGrant struct {
	NodeID           string
	Subject          string
	Owner            User
	WorkerGeneration string
	TerminalID       string
	RunGeneration    string
	Lifetime         context.Context
}

// LocalTerminalPolicy must be node-local and independently authorized. It is
// called anew for each attach; a removed grant cannot reuse a cached answer.
type LocalTerminalPolicy func(context.Context, string, string) (LocalTerminalGrant, error)

type NodeBrokerLookup struct {
	node     string
	dir      string
	launcher Launcher
	policy   LocalTerminalPolicy
}

func NewNodeBrokerLookup(nodeID, workerDir string, launcher LocalLauncher, policy LocalTerminalPolicy) (*NodeBrokerLookup, error) {
	if !safeNodeRef(nodeID) || !filepath.IsAbs(workerDir) || filepath.Clean(workerDir) != workerDir || workerDir == "/" || !filepath.IsAbs(launcher.Socket) || filepath.Clean(launcher.Socket) != launcher.Socket || policy == nil {
		return nil, errors.New("invalid private node broker configuration")
	}
	return &NodeBrokerLookup{node: nodeID, dir: workerDir, launcher: launcher, policy: policy}, nil
}

type CheckedLocalTerminal struct {
	owner            User
	socket           string
	workerGeneration string
	binding          multiregistry.TerminalBinding
	lifetime         context.Context
}

func (s *CheckedLocalTerminal) Socket() string                         { return s.socket }
func (s *CheckedLocalTerminal) Lifetime() context.Context              { return s.lifetime }
func (s *CheckedLocalTerminal) Binding() multiregistry.TerminalBinding { return s.binding }

// ResolveAttached consumes the end-user address already bound to the admitted
// coordinator session and delivered by the worker's authenticated WSS data
// handshake. It takes no caller-supplied address or proxy header.
func (n *NodeBrokerLookup) ResolveAttached(ctx context.Context, s multiregistry.DataSpec) (*CheckedLocalTerminal, error) {
	if n == nil || ctx.Err() != nil || !multiregistry.ValidSourceIP(s.SourceIP) || s.Worker != n.node || !safeNodeRef(s.Principal) || !safeNodeRef(s.Terminal) || !safeNodeRef(s.RunGeneration) {
		return nil, multiregistry.ErrAttachment
	}
	grant, err := n.policy(ctx, s.Principal, s.Terminal)
	u := grant.Owner
	if err != nil || grant.NodeID != n.node || grant.Subject != s.Principal || grant.TerminalID != s.Terminal || grant.RunGeneration != s.RunGeneration || !validGeneration(grant.WorkerGeneration) || u.UID == 0 || u.GID == 0 || !validUser(u.Name) || grant.Lifetime == nil || grant.Lifetime.Err() != nil {
		return nil, multiregistry.ErrAttachment
	}
	// Do not use the ordinary gateway's short worker-status cache: target grants
	// and PAM authorization may change between coordinator offer and attach.
	callCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(grant.Lifetime, cancel)
	defer stop()
	defer cancel()
	v, err := n.launcher.Call(callCtx, LaunchRequest{Op: "status", UID: u.UID, Username: u.Name, Generation: grant.WorkerGeneration, RemoteAddr: s.SourceIP.String()})
	expectedPath := filepath.Join(n.dir, strconv.FormatUint(uint64(u.UID), 10)+"-"+grant.WorkerGeneration+".sock")
	if err != nil || callCtx.Err() != nil || grant.Lifetime.Err() != nil || !v.OK || v.UID != u.UID || v.GID != u.GID || v.Username != u.Name || v.Generation != grant.WorkerGeneration || v.WorkerSocket != expectedPath {
		return nil, multiregistry.ErrAttachment
	}
	return &CheckedLocalTerminal{owner: u, socket: expectedPath, workerGeneration: grant.WorkerGeneration,
		binding:  multiregistry.TerminalBinding{Worker: n.node, Principal: s.Principal, Terminal: s.Terminal, RunGeneration: s.RunGeneration},
		lifetime: grant.Lifetime}, nil
}

func safeNodeRef(s string) bool {
	if len(s) == 0 || len(s) > 128 || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' || r == ':' {
			continue
		}
		return false
	}
	return true
}
