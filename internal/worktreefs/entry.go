package worktreefs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
)

var (
	// ErrOccupied marks a path held by a directory or a special file.
	ErrOccupied = errors.New("worktree path is not a regular file or symlink")
	// ErrTooLarge marks a file above the caller's size limit.
	ErrTooLarge = errors.New("worktree file exceeds size limit")
)

// Snapshot is the exact on-disk state of one path; the zero value means the
// path does not exist. Content holds the link target of a symlink.
type Snapshot struct {
	Exists  bool
	Symlink bool
	Perm    os.FileMode
	Content []byte
}

// SHA256 identifies the content of an existing entry; it is empty for a
// missing path.
func (s Snapshot) SHA256() string {
	if !s.Exists {
		return ""
	}
	sum := sha256.Sum256(s.Content)
	return hex.EncodeToString(sum[:])
}

// Expect is the state a caller verified before writing; the zero value
// requires the path to be absent.
type Expect struct {
	Exists  bool
	Symlink bool
	SHA256  string
}

func (e Expect) matches(s Snapshot) bool {
	return e.Exists == s.Exists && e.Symlink == s.Symlink && e.SHA256 == s.SHA256()
}

// Entry is the state Publish writes. Content holds the target of a symlink.
type Entry struct {
	Symlink    bool
	Executable bool
	// Perm is the exact mode of a newly created regular file. Zero follows
	// the umask. Replacing a regular file keeps its mode either way, apart
	// from the executable bits.
	Perm    os.FileMode
	Content []byte
}

// replacedPerm keeps the read and write bits of an existing file and adds or
// drops its executable bits, like Git's 100644/100755 distinction.
func replacedPerm(current os.FileMode, executable bool) os.FileMode {
	perm := current.Perm() &^ 0o111
	if executable {
		perm |= perm&0o444>>2 | 0o100
	}
	return perm
}
