//go:build linux

package fleetbootcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/cmd/webmux/internal/nodegrant"
	"github.com/rainchan/webmux/internal/fleetbootstrap"
	"github.com/rainchan/webmux/internal/fleetlocal"
)

const gatewayAccount = "webmux-gateway"
const grantFile = "grants.json"
const credentialFile = "node.credential"

type nodeSettings struct {
	Mode             string `json:"mode,omitempty"`
	Version          int    `json:"version"`
	NodeID           string `json:"node_id"`
	ControllerOrigin string `json:"controller_origin"`
	BrokerOrigin     string `json:"broker_origin"`
	BasePath         string `json:"base_path"`
	Password         bool   `json:"broker_password"`
	OIDC             bool   `json:"broker_oidc"`
	OIDCSuffix       string `json:"broker_oidc_nss_suffix"`
}

func number(raw string) (uint32, error) {
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n == 0 || n >= 4294967295 || strconv.FormatUint(n, 10) != raw {
		return 0, fleetbootstrap.ErrUnavailable
	}
	return uint32(n), nil
}
func identity() (uint32, uint32, error) {
	u, err := user.Lookup(gatewayAccount)
	if err != nil || u.Username != gatewayAccount {
		return 0, 0, fleetbootstrap.ErrUnavailable
	}
	uid, err := number(u.Uid)
	if err != nil {
		return 0, 0, err
	}
	gid, err := number(u.Gid)
	if err != nil {
		return 0, 0, err
	}
	v, err := user.LookupId(u.Uid)
	if err != nil || v.Username != gatewayAccount || v.Gid != u.Gid {
		return 0, 0, fleetbootstrap.ErrUnavailable
	}
	return uid, gid, nil
}
func origin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Opaque == "" && u.Path == "" && u.RawPath == "" &&
		u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && !strings.ContainsAny(raw, "\\#") && u.String() == raw
}
func load(path string, gid uint32) (nodeSettings, error) {
	var s nodeSettings
	b, err := fleetbootstrap.ReadNodePolicyFile(path, gid, 8192)
	if err != nil {
		return s, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&s) != nil || dec.Decode(new(any)) != io.EOF || s.Version != 1 || (s.Mode != "" && s.Mode != "multi-user") ||
		!origin(s.ControllerOrigin) || !origin(s.BrokerOrigin) || (!s.Password && !s.OIDC) {
		return nodeSettings{}, fleetbootstrap.ErrUnavailable
	}
	if _, err := nodegrant.New(s.NodeID); err != nil {
		return nodeSettings{}, fleetbootstrap.ErrUnavailable
	}
	return s, nil
}

func nss(ctx context.Context, want nodegrant.Account) (nodegrant.Account, nodegrant.Account, error) {
	read := func(key string) (nodegrant.Account, error) {
		child, cancel := context.WithTimeout(ctx, 900*time.Millisecond)
		defer cancel()
		command := exec.CommandContext(child, "/usr/bin/getent", "--", "passwd", key)
		command.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
		pipe, err := command.StdoutPipe()
		if err != nil {
			return nodegrant.Account{}, fleetbootstrap.ErrUnavailable
		}
		if command.Start() != nil {
			return nodegrant.Account{}, fleetbootstrap.ErrUnavailable
		}
		b, err := io.ReadAll(io.LimitReader(pipe, 4097))
		_ = pipe.Close()
		if waited := command.Wait(); err != nil || waited != nil || child.Err() != nil || len(b) > 4096 {
			return nodegrant.Account{}, fleetbootstrap.ErrUnavailable
		}
		v := strings.Split(strings.TrimSuffix(string(b), "\n"), ":")
		if len(v) != 7 || strings.Contains(string(b[:len(b)-1]), "\n") {
			return nodegrant.Account{}, fleetbootstrap.ErrUnavailable
		}
		uid, err := number(v[2])
		if err != nil {
			return nodegrant.Account{}, err
		}
		gid, err := number(v[3])
		if err != nil {
			return nodegrant.Account{}, err
		}
		return nodegrant.Account{Name: v[0], UID: uid, GID: gid}, nil
	}
	if want.Name == "" || want.Name[0] == '-' || strings.ContainsAny(want.Name, ":\r\n\x00") {
		return nodegrant.Account{}, nodegrant.Account{}, fleetbootstrap.ErrUnavailable
	}
	a, err := read(want.Name)
	if err != nil {
		return a, nodegrant.Account{}, err
	}
	b, err := read(strconv.FormatUint(uint64(want.UID), 10))
	return a, b, err
}

// Before NSS or PAM, seal the activation source in this process. The
// supervisor passes it only via the fixed broker ExtraFiles entry.
func protectActivation() bool {
	_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fleetbootstrap.BrokerActivationFD, syscall.F_SETFD, syscall.FD_CLOEXEC)
	return errno == 0
}

// Dispatch handles only the explicit fleet-node supervisor and its private
// child reexec forms. It does not start a listener or offer a local web UI.
func Dispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	fail := func() int {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node: private node startup or runtime unavailable")
		return 1
	}
	switch args[0] {
	case "fleet-internal-broker":
		if len(args) < 2 {
			return fail()
		}
		pid, err := strconv.Atoi(args[1])
		if err != nil || !protectActivation() {
			return fail()
		}
		return RunBrokerChild(pid, args[2:], stdout, stderr)
	case "fleet-internal-node":
		if len(args) != 4 || os.Geteuid() == 0 {
			return fail()
		}
		parent, err := strconv.Atoi(args[1])
		if err != nil {
			return fail()
		}
		broker, err := strconv.ParseInt(args[2], 10, 32)
		if err != nil {
			return fail()
		}
		path := args[3]
		gid := uint32(os.Getegid())
		s, err := load(path, gid)
		if err != nil {
			return fail()
		}
		d := filepath.Dir(path)
		b, err := fleetbootstrap.ReadNodePolicyFile(filepath.Join(d, credentialFile), gid, 64)
		if err != nil {
			return fail()
		}
		inventory, err := nodegrant.New(s.NodeID)
		if err != nil || inventory.ReloadNodeFile(filepath.Join(d, grantFile), gid) != nil {
			return fail()
		}
		grants, err := multigate.NewNodeGrantTerminals(s.NodeID, inventory, nss)
		if err != nil {
			return fail()
		}
		cfg := multigate.FleetNodeConfig{Enabled: true, Origin: s.ControllerOrigin, BasePath: s.BasePath,
			NodeID: s.NodeID, Credential: strings.TrimSuffix(string(b), "\n"), WorkerDir: fleetlocal.OrdinaryDir,
			LauncherSocket: "/run/webmux-multi/launcher.sock", GatewayGID: gid}
		if RunNodeChild(ctx, parent, int32(broker), cfg, grants) != nil && ctx.Err() == nil {
			return fail()
		}
		return 0
	case "fleet-node":
		flags := flag.NewFlagSet("webmux fleet-node", flag.ContinueOnError)
		flags.SetOutput(stderr)
		path := flags.String("config", "", "absolute root:webmux-gateway 0640 node JSON")
		if err := flags.Parse(args[1:]); err == flag.ErrHelp {
			return 0
		} else if err != nil || flags.NArg() != 0 {
			return 2
		}
		if os.Getuid() != 0 || os.Geteuid() != 0 || os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) ||
			os.Getenv("LISTEN_FDS") != "1" || !protectActivation() {
			return fail()
		}
		uid, gid, err := identity()
		if err != nil {
			return fail()
		}
		s, err := load(*path, gid)
		if err != nil {
			return fail()
		}
		broker := []string{"--gateway", gatewayAccount, "--fleet-worker-listeners", "--origin", s.BrokerOrigin,
			"--password=" + strconv.FormatBool(s.Password), "--oidc=" + strconv.FormatBool(s.OIDC), "--oidc-nss-suffix=" + s.OIDCSuffix}
		f := os.NewFile(fleetbootstrap.BrokerActivationFD, "fleet-node-activation")
		if fleetbootstrap.Run(ctx, f, uid, gid, broker, []string{*path}) != nil && ctx.Err() == nil {
			return fail()
		}
		return 0
	default:
		return 2
	}
}
