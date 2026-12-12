package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
)

const (
	configHostUsage   = "usage: webmux config host set|remove [--config PATH] --id ID [--name NAME --url URL --platform PLATFORM --distro DISTRO --token-stdin]"
	maxHostTokenBytes = 4096
)

var (
	hostsHeaderLine = regexp.MustCompile(`(?m)^[ \t]*\[\[[ \t]*hosts[ \t]*\]\][ \t]*(?:#.*)?$`)
	validHeaderLine = regexp.MustCompile(`^[ \t]*(\[\[?[ \t]*[^\]\r\n]+?[ \t]*\]\]?)[ \t]*(?:#.*)?$`)
)

func configHost(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, configHostUsage)
		return contract.ExitUsage
	}
	switch args[0] {
	case "--help", "-h", "help":
		_, _ = fmt.Fprintln(stdout, configHostUsage)
		return contract.ExitOK
	case "set":
		return configHostSet(args[1:], stdin, stdout, stderr)
	case "remove":
		return configHostRemove(args[1:], stdout, stderr)
	}
	_, _ = fmt.Fprintf(stderr, "webmux config host: unknown subcommand %q\n%s\n", args[0], configHostUsage)
	return contract.ExitUsage
}

func readHostToken(stdin io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(stdin, maxHostTokenBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxHostTokenBytes {
		return "", fmt.Errorf("token exceeds %d bytes", maxHostTokenBytes)
	}
	token := strings.TrimRight(string(data), "\r\n")
	for _, r := range token {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("token contains invalid control characters or newlines")
		}
	}
	return token, nil
}

func configHostSet(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var id, name, rawURL, platform, distro *string
	var tokenStdin *bool
	path, _, ok := configFlags("host set", args, stderr, func(f *flag.FlagSet) {
		id = f.String("id", "", "host identifier")
		name = f.String("name", "", "host display name")
		rawURL = f.String("url", "", "loopback host URL")
		platform = f.String("platform", "", "host platform (linux, darwin, windows, wsl)")
		distro = f.String("distro", "", "optional Linux/WSL distribution slug (e.g. debian, ubuntu, arch)")
		tokenStdin = f.Bool("token-stdin", false, "read downstream host token from stdin")
	})
	if !ok {
		return contract.ExitUsage
	}
	if strings.TrimSpace(*id) == "" || strings.TrimSpace(*rawURL) == "" {
		_, _ = fmt.Fprintln(stderr, "webmux config host set: --id and --url are required")
		return contract.ExitUsage
	}
	token := ""
	if *tokenStdin {
		var err error
		token, err = readHostToken(stdin)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux config host set: read token:", err)
			return contract.ExitError
		}
	}
	entry := config.HostConfig{
		ID:       strings.TrimSpace(*id),
		Name:     strings.TrimSpace(*name),
		URL:      strings.TrimSpace(*rawURL),
		Token:    token,
		Platform: strings.TrimSpace(*platform),
		Distro:   strings.TrimSpace(*distro),
	}
	changed, err := writeConfigHostSet(path, entry)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux config host set:", err)
		return contract.ExitError
	}
	if changed {
		_, _ = fmt.Fprintln(stdout, "changed")
	} else {
		_, _ = fmt.Fprintln(stdout, "unchanged")
	}
	return contract.ExitOK
}

func configHostRemove(args []string, stdout, stderr io.Writer) int {
	var id *string
	path, _, ok := configFlags("host remove", args, stderr, func(f *flag.FlagSet) {
		id = f.String("id", "", "host identifier to remove")
	})
	if !ok {
		return contract.ExitUsage
	}
	if strings.TrimSpace(*id) == "" {
		_, _ = fmt.Fprintln(stderr, "webmux config host remove: --id is required")
		return contract.ExitUsage
	}
	changed, err := writeConfigHostRemove(path, strings.TrimSpace(*id))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux config host remove:", err)
		return contract.ExitError
	}
	if changed {
		_, _ = fmt.Fprintln(stdout, "changed")
	} else {
		_, _ = fmt.Fprintln(stdout, "unchanged")
	}
	return contract.ExitOK
}

type hostBlock struct {
	start int
	end   int
	host  config.HostConfig
}

// trimTrailingComments backs end up past any blank or comment-only lines that
// immediately precede the next table header so comments owned by the next
// section are preserved when rewriting or removing a [[hosts]] block.
func trimTrailingComments(text string, start, end int) int {
	pos := end
	for pos > start {
		prev := pos
		if prev > start && text[prev-1] == '\n' {
			prev--
		}
		lineStart := strings.LastIndexByte(text[:prev], '\n') + 1
		if lineStart < start {
			lineStart = start
		}
		line := strings.TrimSpace(text[lineStart:pos])
		if line == "" || strings.HasPrefix(line, "#") {
			pos = lineStart
			continue
		}
		break
	}
	return pos
}

// findTableHeaders locates byte offsets of top-level TOML table and
// array-of-tables headers ([section] / [[section]]) while ignoring brackets
// inside multiline strings and multiline array values.
func findTableHeaders(text string) []int {
	var headers []int
	var multiDelim byte // '"' or '\'' when inside """ or '''
	bracketDepth := 0

	for pos := 0; pos < len(text); {
		lineStart := pos
		nl := strings.IndexByte(text[pos:], '\n')
		var lineEnd int
		if nl < 0 {
			lineEnd = len(text)
			pos = len(text)
		} else {
			lineEnd = pos + nl
			pos = lineEnd + 1
		}
		line := strings.TrimRight(text[lineStart:lineEnd], "\r")

		if multiDelim == 0 && bracketDepth == 0 {
			if m := validHeaderLine.FindStringSubmatch(line); m != nil {
				hdr := m[1]
				if (strings.HasPrefix(hdr, "[[") && strings.HasSuffix(hdr, "]]")) ||
					(!strings.HasPrefix(hdr, "[[") && strings.HasPrefix(hdr, "[") && strings.HasSuffix(hdr, "]")) {
					headers = append(headers, lineStart)
					continue
				}
			}
		}

		// Advance multiline string and array bracket state across line.
		var singleDelim byte
		for i := 0; i < len(line); i++ {
			c := line[i]
			if multiDelim != 0 {
				if multiDelim == '"' && c == '\\' {
					i++
					continue
				}
				if c == multiDelim && i+2 < len(line) && line[i+1] == multiDelim && line[i+2] == multiDelim {
					multiDelim = 0
					i += 2
				}
				continue
			}
			if singleDelim != 0 {
				if singleDelim == '"' && c == '\\' {
					i++
					continue
				}
				if c == singleDelim {
					singleDelim = 0
				}
				continue
			}
			switch c {
			case '#':
				i = len(line)
			case '"', '\'':
				if i+2 < len(line) && line[i+1] == c && line[i+2] == c {
					multiDelim = c
					i += 2
				} else {
					singleDelim = c
				}
			case '[':
				bracketDepth++
			case ']':
				if bracketDepth > 0 {
					bracketDepth--
				}
			}
		}
	}
	return headers
}

func findHostBlocks(text string) []hostBlock {
	headers := findTableHeaders(text)
	var out []hostBlock
	for i, start := range headers {
		lineEnd := len(text)
		if nl := strings.IndexByte(text[start:], '\n'); nl >= 0 {
			lineEnd = start + nl
		}
		line := strings.TrimRight(text[start:lineEnd], "\r")
		if !hostsHeaderLine.MatchString(line) {
			continue
		}
		limit := len(text)
		if i+1 < len(headers) {
			limit = headers[i+1]
		}
		rawEnd := trimTrailingComments(text, start, limit)
		var parsed struct {
			Hosts []config.HostConfig `toml:"hosts"`
		}
		if _, err := toml.Decode(text[start:rawEnd], &parsed); err != nil || len(parsed.Hosts) != 1 {
			continue
		}
		out = append(out, hostBlock{start: start, end: rawEnd, host: parsed.Hosts[0]})
	}
	return out
}

// quoteTOML encodes s as a TOML v1.0 basic string.
func quoteTOML(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				_, _ = fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func formatHostBlock(h config.HostConfig) string {
	var b strings.Builder
	b.WriteString("[[hosts]]\n")
	b.WriteString("id = " + quoteTOML(h.ID) + "\n")
	if h.Name != "" {
		b.WriteString("name = " + quoteTOML(h.Name) + "\n")
	}
	b.WriteString("url = " + quoteTOML(h.URL) + "\n")
	if h.Platform != "" {
		b.WriteString("platform = " + quoteTOML(h.Platform) + "\n")
	}
	if h.Distro != "" {
		b.WriteString("distro = " + quoteTOML(h.Distro) + "\n")
	}
	if h.Token != "" {
		b.WriteString("token = " + quoteTOML(h.Token) + "\n")
	}
	return b.String()
}

func defaultConfig() config.Config {
	c, _ := config.Load("", false)
	return c
}

func parseConfigText(text string) (config.Config, error) {
	c := defaultConfig()
	if _, err := toml.Decode(text, &c); err != nil {
		return config.Config{}, err
	}
	if err := c.Validate(); err != nil {
		return config.Config{}, err
	}
	return c, nil
}

func validateConfigText(text string) error {
	c := defaultConfig()
	if _, err := toml.Decode(text, &c); err != nil {
		return errors.New("updated config.toml failed TOML validation")
	}
	if err := c.Validate(); err != nil {
		return err
	}
	return nil
}

func writeConfigHostSet(path string, entry config.HostConfig) (bool, error) {
	probeCfg := defaultConfig()
	probeCfg.Hosts = []config.HostConfig{entry}
	if err := probeCfg.Validate(); err != nil {
		return false, err
	}
	normalized := probeCfg.Hosts[0]

	for attempt := range 2 {
		changed, err := writeConfigHostSetOnce(path, normalized)
		if errors.Is(err, os.ErrExist) && attempt == 0 {
			continue
		}
		return changed, err
	}
	return false, os.ErrExist
}

func writeConfigHostSetOnce(path string, normalized config.HostConfig) (bool, error) {
	raw, err := os.ReadFile(path)
	created := false
	hasBOM := false
	var text string
	var existing config.Config
	switch {
	case errors.Is(err, os.ErrNotExist):
		text, err = newConfigContent("")
		if err != nil {
			return false, err
		}
		created = true
	case err != nil:
		return false, err
	default:
		hasBOM = strings.HasPrefix(string(raw), "\xef\xbb\xbf")
		text = strings.TrimPrefix(string(raw), "\xef\xbb\xbf")
		existing, err = parseConfigText(text)
		if err != nil {
			return false, fmt.Errorf("%s", describeConfigError(path, err))
		}
	}

	blocks := findHostBlocks(text)
	if len(existing.Hosts) > len(blocks) {
		return false, errors.New("inline hosts array in config.toml cannot be modified automatically; use [[hosts]] blocks")
	}

	blockText := formatHostBlock(normalized)
	matched := -1
	for i, blk := range blocks {
		if strings.EqualFold(strings.TrimSpace(blk.host.ID), normalized.ID) {
			matched = i
			break
		}
	}

	var next string
	if matched >= 0 {
		blk := blocks[matched]
		if strings.TrimSpace(blk.host.ID) == normalized.ID &&
			strings.TrimSpace(blk.host.Name) == normalized.Name &&
			strings.TrimRight(strings.TrimSpace(blk.host.URL), "/") == normalized.URL &&
			strings.EqualFold(strings.TrimSpace(blk.host.Platform), normalized.Platform) &&
			blk.host.Token == normalized.Token {
			return false, nil
		}
		suffix := text[blk.end:]
		if suffix != "" && !strings.HasPrefix(suffix, "\n") {
			blockText += "\n"
		}
		next = text[:blk.start] + blockText + suffix
	} else {
		prefix := strings.TrimRight(text, "\r\n")
		if prefix != "" {
			next = prefix + "\n\n" + blockText
		} else {
			next = blockText
		}
	}

	if err := validateConfigText(next); err != nil {
		return false, err
	}
	if hasBOM {
		next = "\xef\xbb\xbf" + next
	}
	if err := publishConfig(path, next, created, false); err != nil {
		return false, err
	}
	return true, nil
}

func writeConfigHostRemove(path, id string) (bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	hasBOM := strings.HasPrefix(string(raw), "\xef\xbb\xbf")
	text := strings.TrimPrefix(string(raw), "\xef\xbb\xbf")
	existing, err := parseConfigText(text)
	if err != nil {
		return false, fmt.Errorf("%s", describeConfigError(path, err))
	}
	blocks := findHostBlocks(text)
	if len(existing.Hosts) > len(blocks) {
		return false, errors.New("inline hosts array in config.toml cannot be modified automatically; use [[hosts]] blocks")
	}

	var keep strings.Builder
	cursor := 0
	removed := false
	for _, blk := range blocks {
		if !strings.EqualFold(strings.TrimSpace(blk.host.ID), id) {
			continue
		}
		removed = true
		before := strings.TrimRight(text[cursor:blk.start], "\r\n")
		if before != "" {
			keep.WriteString(before)
			keep.WriteString("\n\n")
		}
		cursor = blk.end
	}
	if !removed {
		return false, nil
	}
	tail := strings.TrimLeft(text[cursor:], "\r\n")
	keep.WriteString(tail)
	next := strings.TrimRight(keep.String(), "\r\n") + "\n"
	if err := validateConfigText(next); err != nil {
		return false, err
	}
	if hasBOM {
		next = "\xef\xbb\xbf" + next
	}
	if err := publishConfig(path, next, false, false); err != nil {
		return false, err
	}
	return true, nil
}
