package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/rainchan/webmux/internal/clicmd"
	"github.com/rainchan/webmux/internal/client"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/localclient"
)

// clientFlags creates a flag set with the shared --config flag.
func clientFlags(name string, stderr io.Writer) (*flag.FlagSet, *string) {
	flags := flag.NewFlagSet("webmux "+name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("config", config.DefaultPath(), "TOML configuration path")
	return flags, path
}

// parseClient parses args and locates the configured instance. ok is false
// after a usage error.
func parseClient(flags *flag.FlagSet, path *string, args []string) (client.Target, bool) {
	if err := flags.Parse(args); err != nil {
		return client.Target{}, false
	}
	if flags.NArg() > 0 {
		_, _ = fmt.Fprintf(flags.Output(), "webmux: unexpected argument %q\n", flags.Arg(0))
		return client.Target{}, false
	}
	explicit := false
	flags.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })
	return client.Locate(*path, explicit), true
}

func writeJSON(w io.Writer, v any) {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(v)
}

// versionCommand never reads configuration or starts anything: the Windows
// tray runs it to decide compatibility before any other call.
func versionCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("webmux version", flag.ContinueOnError)
	flags.SetOutput(stderr)
	asJSON := flags.Bool("json", false, "print the version and control contract as JSON")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return contract.ExitOK
		}
		return contract.ExitUsage
	}
	if flags.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "webmux: unexpected argument %q\n", flags.Arg(0))
		return contract.ExitUsage
	}
	if *asJSON {
		writeJSON(stdout, contract.VersionV1{V: contract.V, Version: version, Contract: contract.V})
		return contract.ExitOK
	}
	_, _ = fmt.Fprintln(stdout, "webmux", version)
	return contract.ExitOK
}

func statusCommand(args []string, stdout, stderr io.Writer) int {
	flags, path := clientFlags("status", stderr)
	asJSON := flags.Bool("json", false, "print the status contract v1 as JSON")
	reveal := flags.Bool("reveal-token", false, "include the token in the JSON output")
	target, ok := parseClient(flags, path, args)
	if !ok {
		return contract.ExitUsage
	}
	status, code := client.Status(context.Background(), target, *reveal && *asJSON, client.NetInterfaces)
	if *asJSON {
		writeJSON(stdout, status)
	} else {
		clicmd.PrintStatus(stdout, status)
	}
	if status.Config.Error != "" {
		_, _ = fmt.Fprintln(stderr, "webmux: configuration:", status.Config.Error)
	}
	return code
}

func stopCommand(args []string, stdout, stderr io.Writer) int {
	flags, path := clientFlags("stop", stderr)
	asJSON := flags.Bool("json", false, "print the stop result as JSON")
	force := flags.Bool("force", false, "stop an instance managed by systemd or launchd")
	killSessions := flags.Bool("kill-sessions", false, "also end all surviving terminal sessions")
	timeout := flags.Duration("timeout", client.DefaultStopTimeout, "wait this long before SIGKILL")
	target, ok := parseClient(flags, path, args)
	if !ok {
		return contract.ExitUsage
	}
	result, code := client.StopWithOptions(context.Background(), target, client.StopOptions{
		Force:        *force,
		KillSessions: *killSessions,
		Timeout:      *timeout,
	})
	switch {
	case *asJSON:
		writeJSON(stdout, result)
	case code == contract.ExitOK:
		_, _ = fmt.Fprintln(stdout, stopMessage(result))
	default:
		_, _ = fmt.Fprintln(stderr, "webmux:", result.Message)
	}
	return code
}

func stopMessage(r contract.StopV1) string {
	switch r.Result {
	case contract.StopStopped:
		if r.PreservedSessions > 0 {
			return fmt.Sprintf("WebMux stopped (%d terminal session(s) kept running in background; use `webmux stop --kill-sessions` to end them)", r.PreservedSessions)
		}
		if r.Message != "" && r.Message != "stopped" {
			if rest, ok := strings.CutPrefix(r.Message, "stopped "); ok {
				return "WebMux stopped (" + rest + ")"
			}
			return "WebMux stopped: " + r.Message
		}
		return "WebMux stopped"
	case contract.StopKilled:
		return "WebMux was forcibly killed: " + r.Message
	case contract.StopNotRunning:
		return "WebMux is not running"
	}
	return r.Message
}

// bridgeCommand copies bytes between stdio and one local API connection.
// Nothing reaches stdout unless the connection succeeds.
func bridgeCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	ignoreBrokenPipe()
	flags, path := clientFlags("bridge", stderr)
	target, ok := parseClient(flags, path, args)
	if !ok {
		return contract.ExitUsage
	}
	if target.ConfigErr != nil {
		_, _ = fmt.Fprintln(stderr, "webmux bridge: configuration:", target.ConfigErr)
		return contract.ExitError
	}
	ctx, cancel := context.WithTimeout(context.Background(), client.RequestTimeout)
	conn, err := localclient.UnixDialer{Path: target.Socket}.DialContext(ctx)
	cancel()
	if errors.Is(err, localclient.ErrNotRunning) {
		_, _ = fmt.Fprintln(stderr, "webmux bridge: WebMux is not running:", err)
		return contract.ExitNotRunning
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux bridge:", err)
		return contract.ExitError
	}
	defer func() { _ = conn.Close() }()
	go func() {
		_, _ = io.Copy(conn, stdin)
		// End of input: let the server finish its responses, then close.
		if half, ok := conn.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		}
	}()
	// Returns when the server closes or stdout is closed (EPIPE, not SIGPIPE).
	_, _ = io.Copy(stdout, conn)
	return contract.ExitOK
}
