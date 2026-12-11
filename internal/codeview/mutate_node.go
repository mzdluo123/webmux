package codeview

import (
	"path"
	"path/filepath"
	"strconv"
	"unicode/utf8"
)

// Bounds for operations that walk a subtree. Copies and archives also share
// the MaxDownloadBytes byte limit; deletion and usage counting only walk.
const (
	MaxTransferEntries = 10000
	maxWalkEntries     = 100000
	// MaxCopyNodes bounds how many nodes one paste copies or moves.
	MaxCopyNodes = 100
)

// Transfer modes of Copy.
const (
	ModeCopy = "copy"
	ModeMove = "move"
)

func displayPath(p string) string {
	if utf8.ValidString(p) {
		return p
	}
	return strconv.QuoteToASCII(p)
}

func (b *binding) node(p, kind string) Node {
	name := path.Base(p)
	if p == "" {
		name = filepath.Base(b.Root)
	}
	n := Node{
		ID:            nodeID(p),
		Path:          displayPath(p),
		Name:          displayPath(name),
		Kind:          kind,
		Referenceable: utf8.ValidString(p),
	}
	if kind == "file" {
		n.MediaType = nodeMediaType(name)
	}
	return n
}

// requireWrite refuses changes to a root the service user cannot write.
func (b *binding) requireWrite() error {
	if !b.Write {
		return problemf(ErrForbidden, "浏览根不可写")
	}
	return nil
}
