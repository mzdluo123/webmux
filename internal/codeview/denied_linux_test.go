//go:build linux

package codeview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDirectoryMarksUnreadableChildrenAndContinues(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission checks require an unprivileged user")
	}

	for _, kind := range []string{RootFilesystem, RootWorkspace} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			rootInfo, err := os.Stat(root)
			if err != nil {
				t.Fatal(err)
			}

			denied := filepath.Join(root, "denied")
			if err := os.Mkdir(denied, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(denied, 0700); err != nil {
					t.Errorf("restore denied directory permissions: %v", err)
				}
			})

			noSearch := filepath.Join(root, "no-search")
			if err := os.Mkdir(noSearch, 0400); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(noSearch, 0700); err != nil {
					t.Error(err)
				}
			})
			readable := filepath.Join(root, "readable")
			if err := os.Mkdir(readable, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(readable, "nested.txt"), []byte("ok"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "visible.txt"), []byte("ok"), 0600); err != nil {
				t.Fatal(err)
			}

			b := &binding{
				Context:  Context{Kind: kind, Root: root},
				identity: rootInfo,
			}
			listing, err := b.directory(context.Background(), "", false, nil)
			if err != nil {
				t.Fatalf("directory listing failed: %v", err)
			}

			byName := make(map[string]Node, len(listing.Children))
			for _, node := range listing.Children {
				byName[node.Name] = node
			}
			if node, ok := byName["visible.txt"]; !ok || node.Kind != "file" {
				t.Errorf("visible sibling missing or misclassified: %+v, present=%v", node, ok)
			}
			if node, ok := byName["readable"]; !ok || node.Kind != "directory" {
				t.Errorf("readable directory missing or misclassified: %+v, present=%v", node, ok)
			}
			if byName["no-search"].Kind != "inaccessible" {
				t.Error("missing search permission")
			}
			if node, ok := byName["denied"]; !ok || node.Kind != "inaccessible" {
				t.Errorf("unreadable directory missing or misclassified: %+v, present=%v", node, ok)
			}
		})
	}
}
