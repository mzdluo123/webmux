//go:build windows

package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
	"github.com/rainchan/webmux/internal/statefile"
)

const maxWinSetupINIBytes = 256 << 10

type winINIPair struct {
	key string
	val string
}

type winINIValues map[string]string

func (v winINIValues) get(key string) string {
	return v[strings.ToLower(key)]
}

func (v winINIValues) has(key string) bool {
	_, ok := v[strings.ToLower(key)]
	return ok
}

func (v winINIValues) assign(dst *string, key string, cleanPath bool) {
	if !v.has(key) {
		return
	}
	val := v.get(key)
	if cleanPath {
		val = cleanOptWinPath(val)
	}
	*dst = val
}

func (v winINIValues) boolVal(key string) (val, ok bool, err error) {
	if !v.has(key) {
		return false, false, nil
	}
	raw := strings.ToLower(strings.TrimSpace(v.get(key)))
	switch raw {
	case "1", "true", "yes", "on":
		return true, true, nil
	case "0", "false", "no", "off", "":
		return false, true, nil
	default:
		return false, true, fmt.Errorf("invalid boolean for %s: %q", key, v.get(key))
	}
}

func (v winINIValues) intVal(key string) (val int, ok bool, err error) {
	if !v.has(key) {
		return 0, false, nil
	}
	raw := strings.TrimSpace(v.get(key))
	if raw == "" {
		return 0, false, nil
	}
	n, convErr := strconv.Atoi(raw)
	if convErr != nil {
		return 0, true, fmt.Errorf("invalid integer for %s: %w", key, convErr)
	}
	return n, true, nil
}

func formatBoolINI(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func splitCommaINI(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func encodeStringSliceINI(items []string) string {
	if len(items) == 0 {
		return ""
	}
	b, err := json.Marshal(items)
	if err != nil {
		return strings.Join(items, ";;")
	}
	return string(b)
}

func decodeStringSliceINI(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}, nil
	}
	if strings.HasPrefix(raw, "[") {
		var out []string
		if err := json.Unmarshal([]byte(raw), &out); err == nil {
			return out, nil
		}
	}
	var out []string
	for _, part := range strings.Split(raw, ";;") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out, nil
}

func winSetupDispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "win-setup" {
		args = args[1:]
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printWinSetupUsage(stdout)
		return 0
	}
	action := strings.ToLower(args[0])
	if action != "read-config" && action != "write-config" {
		printWinSetupUsage(stderr)
		return 2
	}
	flags := flag.NewFlagSet("webmux win-setup "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	mode := flags.String("mode", "", "configuration mode: tray, standalone, standalone-user, node, or controller")
	iniPath := flags.String("ini", "", "INI file path")
	cfgFlagName := "config"
	if action == "write-config" {
		cfgFlagName = "out"
	}
	cfgPath := flags.String(cfgFlagName, "", "configuration file path")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil || flags.NArg() != 0 || *mode == "" || *iniPath == "" || *cfgPath == "" {
		printWinSetupUsage(stderr)
		return 2
	}
	absINI, err := filepath.Abs(*iniPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "webmux win-setup %s: %v\n", action, err)
		return 1
	}
	absCfg, err := filepath.Abs(*cfgPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "webmux win-setup %s: %v\n", action, err)
		return 1
	}
	m := strings.ToLower(*mode)
	switch m {
	case "tray", "standalone", "standalone-user", "node", "controller":
	default:
		_, _ = fmt.Fprintf(stderr, "webmux win-setup %s: unsupported mode %q\n", action, *mode)
		return 2
	}
	if action == "read-config" {
		if err := runWinSetupRead(m, absCfg, absINI); err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux win-setup read-config:", err)
			return 1
		}
		_, _ = fmt.Fprintln(stdout, absINI)
		return 0
	}
	if err := runWinSetupWrite(m, absINI, absCfg); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux win-setup write-config:", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, absCfg)
	return 0
}

func printWinSetupUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintln(w, "  webmux win-setup read-config --mode <tray|standalone|standalone-user|node|controller> --config <path> --ini <out.ini>")
	_, _ = fmt.Fprintln(w, "  webmux win-setup write-config --mode <tray|standalone|standalone-user|node|controller> --ini <in.ini> --out <configPath>")
}

func runWinSetupRead(mode, cfgPath, iniPath string) error {
	var (
		pairs []winINIPair
		err   error
	)
	switch mode {
	case "tray":
		pairs, err = readWinSetupTray(cfgPath)
	case "standalone", "standalone-user":
		pairs, err = readWinSetupStandalone(cfgPath)
	case "node":
		pairs, err = readWinSetupNode(cfgPath)
	case "controller":
		pairs, err = readWinSetupController(cfgPath)
	}
	if err != nil {
		return err
	}
	userOwned := mode == "tray" || mode == "standalone-user"
	return writeWinSetupINIWithPerm(iniPath, pairs, userOwned)
}

func runWinSetupWrite(mode, iniPath, outPath string) error {
	vals, err := readWinSetupINI(iniPath)
	if err != nil {
		return err
	}
	switch mode {
	case "tray":
		return writeWinSetupTray(vals, outPath)
	case "standalone":
		return writeWinSetupStandalone(vals, outPath, false)
	case "standalone-user":
		return writeWinSetupStandalone(vals, outPath, true)
	case "node":
		return writeWinSetupNode(vals, outPath)
	case "controller":
		return writeWinSetupController(vals, outPath)
	default:
		return fmt.Errorf("unsupported mode %q", mode)
	}
}

func decodeWinSetupINIText(raw []byte) string {
	switch {
	case len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE:
		return decodeUTF16Bytes(raw[2:], binary.LittleEndian)
	case len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF:
		return decodeUTF16Bytes(raw[2:], binary.BigEndian)
	case len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF:
		return string(raw[3:])
	default:
		return string(raw)
	}
}

func decodeUTF16Bytes(b []byte, order binary.ByteOrder) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u))
}

func encodeUTF16LEWithBOM(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 2+len(units)*2)
	out[0], out[1] = 0xFF, 0xFE
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[2+i*2:], u)
	}
	return out
}

func readWinSetupINI(path string) (winINIValues, error) {
	raw, err := readWinNodeFile(path, maxWinSetupINIBytes)
	if err != nil {
		return nil, fmt.Errorf("read ini: %w", err)
	}
	vals := make(winINIValues)
	inSection := false
	for _, line := range strings.Split(decodeWinSetupINIText(raw), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		if line[0] == '[' && line[len(line)-1] == ']' {
			inSection = strings.EqualFold(strings.TrimSpace(line[1:len(line)-1]), "WebMux")
			continue
		}
		if !inSection {
			continue
		}
		if key, val, ok := strings.Cut(line, "="); ok {
			if key = strings.TrimSpace(key); key != "" {
				vals[strings.ToLower(key)] = strings.TrimSpace(val)
			}
		}
	}
	return vals, nil
}

func writeWinSetupINIWithPerm(path string, pairs []winINIPair, userOwned bool) error {
	var b strings.Builder
	b.WriteString("[WebMux]\r\n")
	clean := strings.NewReplacer("\r", "", "\n", "")
	for _, p := range pairs {
		b.WriteString(p.key)
		b.WriteByte('=')
		b.WriteString(clean.Replace(p.val))
		b.WriteString("\r\n")
	}
	if userOwned {
		return writeAtomicUserWinFile(path, encodeUTF16LEWithBOM(b.String()), ".win-setup-ini-*")
	}
	return writeAtomicWinFile(path, encodeUTF16LEWithBOM(b.String()), ".win-setup-ini-*")
}

func writeAtomicUserWinFile(path string, data []byte, pattern string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return statefile.Write(path, data, statefile.Options{TempPattern: pattern})
}

func writeAtomicWinFile(path string, data []byte, pattern string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := winnode.ProtectAdminDir(dir); err != nil {
		return err
	}
	if err := statefile.Write(path, data, statefile.Options{TempPattern: pattern}); err != nil {
		return err
	}
	return winnode.ProtectAdminFile(path)
}

func cleanOptWinPath(p string) string {
	if p = strings.TrimSpace(p); p == "" {
		return ""
	}
	return filepath.Clean(p)
}
