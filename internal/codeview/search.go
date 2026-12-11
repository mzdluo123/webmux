package codeview

import (
	"context"
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rainchan/webmux/internal/workspace"
)

type ignoredPaths map[string]bool

func (paths ignoredPaths) contains(path string) bool {
	for {
		if paths[path] {
			return true
		}
		i := strings.LastIndexByte(path, '/')
		if i < 0 {
			return false
		}
		path = path[:i]
	}
}

// Git collapses wholly ignored directories, so the filesystem walk can skip
// them before spending its traversal budget. Tracked files remain visible.
// A bounded index and one final status query replace per-directory Git calls.
func (b *binding) searchIgnored(ctx context.Context) (ignoredPaths, bool, error) {
	paths := ignoredPaths{}
	if !b.Ignore {
		return paths, false, nil
	}
	limitReached := errors.New("search ignore budget")
	bytes := 0
	err := workspace.ReadGitRecords(ctx, b.Root, func(path string) error {
		bytes += len(path)
		if len(paths) >= 100000 || bytes > MaxBytes {
			return limitReached
		}
		paths[strings.TrimSuffix(path, "/")] = true
		return nil
	}, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
	if errors.Is(err, limitReached) {
		return nil, true, nil
	}
	return paths, false, err
}

func (s *Service) Search(ctx context.Context, id, cid, q string, include bool) (Listing, error) {
	return withRoot(ctx, s, id, cid, func(b *binding) (Listing, error) {
		return searchInBinding(ctx, b, q, include)
	})
}

func searchInBinding(ctx context.Context, b *binding, q string, include bool) (Listing, error) {
	if !b.Browse {
		return Listing{}, problemf(ErrReadOnly, "当前上下文没有可用工作树文件目录")
	}
	r := Listing{Children: []Node{}, Complete: true, Checked: time.Now().UTC()}
	ignored, limited, e := b.searchIgnored(ctx)
	if e != nil {
		return r, e
	}
	if limited {
		r.Limited, r.Complete = true, false
		r.Version = version(r.Children)
		return r, nil
	}
	queue := []string{""}
	visited := 0
	query := strings.ToLower(q)
	queryASCII := isASCIIString(query)
	for len(queue) > 0 {
		if e := ctx.Err(); e != nil {
			return r, e
		}
		p := queue[0]
		queue = queue[1:]
		stop, e := b.searchDirectory(ctx, p, include, ignored, query, queryASCII, &visited, &queue, &r)
		if e != nil {
			return r, e
		}
		if stop {
			break
		}
	}
	if b.Ignore {
		if e := b.statuses(ctx, "", r.Children); e != nil {
			return r, e
		}
	}
	r.Version = version(r.Children)
	return r, nil
}

type searchDirEntry struct {
	rel  string
	name string
}

type searchMatchEntry struct {
	rel         string
	rawName     string
	displayRel  string
	displayName string
	kind        string
	ignored     bool
}

func (b *binding) classifySearchEntry(dir *dirListing, p string, entry os.DirEntry, include bool, ignored ignoredPaths) (rel, kind string, isIgnored, keep bool, err error) {
	name := entry.Name()
	if strings.EqualFold(name, ".git") {
		return "", "", false, false, nil
	}
	rel = name
	if p != "" {
		rel = p + "/" + name
	}
	isIgnored = ignored.contains(rel)
	if (isIgnored && !include) || b.isGitDirPath(rel) {
		return "", "", false, false, nil
	}
	kind = "file"
	if entry.IsDir() {
		kind = "directory"
		if b.Kind != RootFilesystem {
			isBoundary, e := dir.childBoundary(name)
			if e != nil {
				return "", "", false, false, e
			}
			if isBoundary {
				kind = "boundary"
			}
		}
	} else if entry.Type()&os.ModeSymlink != 0 {
		kind = "symlink"
	} else if !entry.Type().IsRegular() {
		kind = "special"
	}
	return rel, kind, isIgnored, true, nil
}

// searchDirectory walks one directory for Search without building Nodes,
// base64 IDs, media types, or readlink results for non-matching entries,
// while preserving directory-first BFS traversal and exact match ordering.
func (b *binding) searchDirectory(ctx context.Context, p string, include bool, ignored ignoredPaths, query string, queryASCII bool, visited *int, queue *[]string, r *Listing) (bool, error) {
	dir, e := b.openDir(p)
	if e != nil {
		return false, e
	}
	defer func() { _ = dir.Close() }()
	entries, e := dir.ReadDir(10001)
	if e != nil && e != io.EOF {
		return false, e
	}
	if len(entries) > 10000 {
		entries = entries[:10000]
		r.Limited = true
		r.Complete = false
	}
	var subdirs []searchDirEntry
	var matched []searchMatchEntry
	nonDirCount := 0
	for _, entry := range entries {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		rel, kind, isIgnored, keep, err := b.classifySearchEntry(dir, p, entry, include, ignored)
		if err != nil {
			return false, err
		}
		if !keep {
			continue
		}
		name := entry.Name()
		if kind == "directory" {
			subdirs = append(subdirs, searchDirEntry{rel: rel, name: displayPath(name)})
			continue
		}
		nonDirCount++
		dispRel := displayPath(rel)
		if containsLower(dispRel, query, queryASCII) {
			matched = append(matched, searchMatchEntry{
				rel:         rel,
				rawName:     name,
				displayRel:  dispRel,
				displayName: displayPath(name),
				kind:        kind,
				ignored:     isIgnored,
			})
		}
	}
	sort.Slice(subdirs, func(i, j int) bool { return subdirs[i].name < subdirs[j].name })
	for _, d := range subdirs {
		*visited++
		if *visited >= 100000 || len(r.Children) >= 200 {
			r.Limited = true
			r.Complete = false
			return true, nil
		}
		*queue = append(*queue, d.rel)
	}
	// Fast path: neither the visited limit nor the match limit can trip inside
	// this directory, so only matching entries need sorting and Node materialization.
	if *visited+nonDirCount < 100000 && len(r.Children)+len(matched) < 200 {
		*visited += nonDirCount
		sort.Slice(matched, func(i, j int) bool { return matched[i].displayName < matched[j].displayName })
		for _, m := range matched {
			r.Children = append(r.Children, materializeSearchNode(dir, m))
		}
		return false, nil
	}
	// Boundary path: reproduce exact name-sorted cutoff when hitting 100k visited or 200 matches.
	subdirNames := make(map[string]struct{}, len(subdirs))
	for _, d := range subdirs {
		subdirNames[d.rel] = struct{}{}
	}
	allNonDirs := make([]searchMatchEntry, 0, nonDirCount)
	for _, entry := range entries {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		name := entry.Name()
		rel := name
		if p != "" {
			rel = p + "/" + name
		}
		if _, isSubdir := subdirNames[rel]; isSubdir {
			continue
		}
		rel, kind, isIgnored, keep, err := b.classifySearchEntry(dir, p, entry, include, ignored)
		if err != nil {
			return false, err
		}
		if !keep || kind == "directory" {
			continue
		}
		allNonDirs = append(allNonDirs, searchMatchEntry{
			rel:         rel,
			rawName:     name,
			displayRel:  displayPath(rel),
			displayName: displayPath(name),
			kind:        kind,
			ignored:     isIgnored,
		})
	}
	sort.Slice(allNonDirs, func(i, j int) bool { return allNonDirs[i].displayName < allNonDirs[j].displayName })
	for _, m := range allNonDirs {
		*visited++
		if *visited >= 100000 || len(r.Children) >= 200 {
			r.Limited = true
			r.Complete = false
			return true, nil
		}
		if containsLower(m.displayRel, query, queryASCII) {
			r.Children = append(r.Children, materializeSearchNode(dir, m))
		}
	}
	return false, nil
}

func materializeSearchNode(dir *dirListing, m searchMatchEntry) Node {
	n := Node{
		ID:            nodeID(m.rel),
		Path:          m.displayRel,
		Name:          m.displayName,
		Kind:          m.kind,
		Ignored:       m.ignored,
		Referenceable: utf8.ValidString(m.rel),
	}
	if m.kind == "file" {
		n.MediaType = nodeMediaType(m.rawName)
	}
	if m.kind == "symlink" {
		if target, e := dir.readlink(m.rawName); e == nil {
			n.Link = target
		}
	}
	return n
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func containsLower(s, lowerQuery string, queryASCII bool) bool {
	if lowerQuery == "" {
		return true
	}
	if queryASCII && isASCIIString(s) {
		return indexASCIICaseInsensitive(s, lowerQuery) >= 0
	}
	return strings.Contains(strings.ToLower(s), lowerQuery)
}

func indexASCIICaseInsensitive(s, lowerNeedle string) int {
	n := len(lowerNeedle)
	if n == 0 {
		return 0
	}
	if n > len(s) {
		return -1
	}
	first := lowerNeedle[0]
	limit := len(s) - n
	for i := 0; i <= limit; i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != first {
			continue
		}
		match := true
		for j := 1; j < n; j++ {
			sc := s[i+j]
			if sc >= 'A' && sc <= 'Z' {
				sc += 'a' - 'A'
			}
			if sc != lowerNeedle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
