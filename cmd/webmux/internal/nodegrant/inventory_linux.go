//go:build linux

// Package nodegrant tracks administrator-enrolled Linux identities for one node.
// It does not authenticate OIDC, launch workers, or expose a network interface.
package nodegrant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode"
	"unicode/utf8"
)

var errDenied = errors.New("node grant denied")
var errInvalid = errors.New("invalid node grant inventory")

const maxBytes = 512 << 10
const maxEntries = 1024

type Identity struct{ Controller, Issuer, Subject string }
type Account struct {
	Name     string
	UID, GID uint32
}
type Definition struct {
	Controller string `json:"controller"`
	Issuer     string `json:"issuer"`
	Subject    string `json:"subject"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	UID        uint32 `json:"uid"`
	GID        uint32 `json:"gid"`
}

func (d Definition) identity() Identity { return Identity{d.Controller, d.Issuer, d.Subject} }
func (d Definition) account() Account   { return Account{d.Name, d.UID, d.GID} }

type record struct {
	def     Definition
	revoked chan struct{}
}
type Inventory struct {
	mu         sync.Mutex
	reload     sync.Mutex
	node       string
	byID       map[string]*record
	byIdentity map[Identity]*record
}
type Ticket struct {
	inventory *Inventory
	record    *record
}
type CheckAccount func(context.Context, Account) (byName, byUID Account, err error)

func New(node string) (*Inventory, error) {
	if !identifier(node) {
		return nil, errInvalid
	}
	return &Inventory{node: node}, nil
}

// ReloadFile serializes explicit reloads. Any invalid/unreadable policy clears
// active grants. Install updates by atomic rename and invoke reload explicitly.
func (i *Inventory) ReloadFile(path string) error {
	i.reload.Lock()
	defer i.reload.Unlock()
	data, err := protectedFile(path)
	if err != nil {
		i.replace(nil)
		return errInvalid
	}
	return i.replaceJSON(data)
}

// Resolve selects an exact locally configured ID from trusted identity data.
// It is intended for local policy/management; the opaque ID is not a secret.
func (i *Inventory) Resolve(key Identity) (string, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	r := i.byIdentity[key]
	if r == nil {
		return "", false
	}
	return r.def.ID, true
}

// Check re-resolves a current grant against local NSS in both directions.
// It runs potentially slow calls outside the publish/reload lock.
func (i *Inventory) Check(ctx context.Context, node, id string, lookup CheckAccount) (Ticket, Account, error) {
	i.mu.Lock()
	r := i.byID[id]
	i.mu.Unlock()
	if node != i.node || r == nil || lookup == nil || ctx.Err() != nil {
		return Ticket{}, Account{}, errDenied
	}
	want := r.def.account()
	a, b, err := lookup(ctx, want)
	if err != nil || ctx.Err() != nil || a != want || b != want {
		return Ticket{}, Account{}, errDenied
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.byID[id] != r {
		return Ticket{}, Account{}, errDenied
	}
	return Ticket{i, r}, want, nil
}

// Register is the atomic publication check. A caller must arrange for closing
// its scoped terminal/stream when done closes (including if already closed).
// It must not serve unguarded bytes or revive a retired generation.
func (i *Inventory) Register(ticket Ticket) (done <-chan struct{}, err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if ticket.inventory != i || ticket.record == nil || i.byID[ticket.record.def.ID] != ticket.record {
		return nil, errDenied
	}
	return ticket.record.revoked, nil
}

func (i *Inventory) replaceJSON(data []byte) error {
	rows, err := parse(data, i.node)
	if err != nil {
		i.replace(nil)
		return err
	}
	i.replace(rows)
	return nil
}
func (i *Inventory) replace(rows []Definition) {
	i.mu.Lock()
	defer i.mu.Unlock()
	next := make(map[string]*record, len(rows))
	keys := make(map[Identity]*record, len(rows))
	for _, d := range rows {
		current := i.byID[d.ID]
		if current == nil || current.def != d {
			current = &record{d, make(chan struct{})}
		}
		next[d.ID] = current
		keys[d.identity()] = current
	}
	for id, r := range i.byID {
		if next[id] != r {
			close(r.revoked)
		}
	}
	i.byID, i.byIdentity = next, keys
}

func identifier(s string) bool {
	if len(s) < 1 || len(s) > 96 {
		return false
	}
	for offset, c := range []byte(s) {
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !letter && (offset == 0 || (c != '_' && c != '-' && c != '.')) {
			return false
		}
	}
	return true
}
func exactText(s string) bool {
	if len(s) < 1 || len(s) > 1024 || !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return false
		}
	}
	return true
}
func accountName(s string) bool {
	if !exactText(s) || len(s) > 253 || strings.HasPrefix(s, "-") || strings.ContainsAny(s, ":/\\") {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// Parse JSON objects as tokens before decoding values. Reject repeated or
// differently cased keys, and reject an unknown or incomplete field set.
func object(d *json.Decoder, setters map[string]any) error {
	b, err := d.Token()
	if err != nil || b != json.Delim('{') {
		return errInvalid
	}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return errInvalid
		}
		key, ok := k.(string)
		if !ok {
			return errInvalid
		}
		dest, ok := setters[key]
		if !ok {
			return errInvalid
		}
		delete(setters, key)
		var raw json.RawMessage
		if d.Decode(&raw) != nil || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, dest) != nil {
			return errInvalid
		}
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') || len(setters) != 0 {
		return errInvalid
	}
	if _, err = d.Token(); err != io.EOF {
		return errInvalid
	}
	return nil
}

func parse(data []byte, node string) ([]Definition, error) {
	if len(data) > maxBytes || !utf8.Valid(data) {
		return nil, errInvalid
	}
	var name string
	var items []json.RawMessage
	if err := object(json.NewDecoder(bytes.NewReader(data)), map[string]any{"node": &name, "grants": &items}); err != nil || name != node || len(items) > maxEntries {
		return nil, errInvalid
	}
	ids := make(map[string]bool)
	uids := make(map[uint32]bool)
	names := make(map[string]bool)
	identities := make(map[Identity]bool)
	out := make([]Definition, 0, len(items))
	for _, item := range items {
		var g Definition
		err := object(json.NewDecoder(bytes.NewReader(item)), map[string]any{
			"controller": &g.Controller, "issuer": &g.Issuer, "subject": &g.Subject, "id": &g.ID,
			"name": &g.Name, "uid": &g.UID, "gid": &g.GID,
		})
		if err != nil || !identifier(g.Controller) || !identifier(g.ID) || !exactText(g.Issuer) || !exactText(g.Subject) || !accountName(g.Name) || g.UID == 0 || g.GID == 0 || ids[g.ID] || uids[g.UID] || names[g.Name] || identities[g.identity()] {
			return nil, errInvalid
		}
		ids[g.ID] = true
		uids[g.UID] = true
		names[g.Name] = true
		identities[g.identity()] = true
		out = append(out, g)
	}
	return out, nil
}

func closeFD(fd int) { _ = syscall.Close(fd) }

func protectedFile(path string) ([]byte, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, errInvalid
	}
	parts := strings.Split(path[1:], "/")
	dir, err := syscall.Open("/", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errInvalid
	}
	defer func() { closeFD(dir) }()
	for _, part := range parts[:len(parts)-1] {
		next, err := syscall.Openat(dir, part, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return nil, errInvalid
		}
		closeFD(dir)
		dir = next
		var status syscall.Stat_t
		if syscall.Fstat(dir, &status) != nil || status.Uid != 0 || status.Mode&022 != 0 {
			return nil, errInvalid
		}
	}
	last := parts[len(parts)-1]
	fd, err := syscall.Openat(dir, last, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errInvalid
	}
	f := os.NewFile(uintptr(fd), last)
	defer func() { _ = f.Close() }()
	var status syscall.Stat_t
	if err = syscall.Fstat(fd, &status); err != nil || status.Uid != 0 || status.Mode&syscall.S_IFMT != syscall.S_IFREG || status.Mode&077 != 0 || status.Nlink != 1 || status.Size > maxBytes {
		return nil, errInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return nil, errInvalid
	}
	return data, nil
}
