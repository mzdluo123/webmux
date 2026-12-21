package archtest

import (
	"go/types"
	"path/filepath"
	"testing"
)

// Use the same type-checked program as the layer rules. A launch configuration
// can expose TernChat; a session consumer needs the active runtime instead.
func (p *program) checkSessionRuntime(t *testing.T) {
	field := func(pkg, owner, name string) types.Object {
		t.Helper()
		typ := p.pkgs[pkg].Types.Scope().Lookup(owner)
		if typ == nil {
			t.Fatalf("review runtime guard: %s.%s no longer exists", pkg, owner)
		}
		obj, _, _ := types.LookupFieldOrMethod(typ.Type(), false, nil, name)
		if obj == nil {
			t.Fatalf("review runtime guard: %s.%s no longer exists", owner, name)
		}
		return obj
	}
	preference := field(p.m.contract, "SessionInfo", "TernChat")
	persisted := field("internal/hybrid", "Record", "TernActive")
	for _, rel := range p.relPaths() {
		for id, obj := range p.pkgs[rel].TypesInfo.Uses {
			switch obj {
			case preference:
				if rel != p.m.contract && rel != "internal/featurewire" {
					t.Errorf("%s: use SessionInfo.Mode, ChatMode or AcceptsACP instead of the launch preference", p.fset.Position(id.Pos()))
				}
			case persisted:
				pos := p.fset.Position(id.Pos())
				file := filepath.Base(pos.Filename)
				if rel != "internal/hybrid" || (file != "records.go" && file != "session_runtime.go") {
					t.Errorf("%s: decode persisted state through Record.Mode", pos)
				}
			}
		}
	}
}
