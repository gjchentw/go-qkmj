package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const moduleInternalPrefix = "github.com/gjchentw/go-qkmj/internal/"

// TestArchitecture_LayeringAndFrameworkBoundaries enforces the unidirectional package dependency
// graph and zero-framework-pollution invariants defined in openspec/specs/architecture/spec.md.
func TestArchitecture_LayeringAndFrameworkBoundaries(t *testing.T) {
	t.Parallel()

	// Allowed internal/* imports per relative package under internal/.
	allowedInternalImports := map[string][]string{
		"metrics":     nil,
		"rules":       nil,
		"store":       nil,
		"table":       {"rules", "metrics"},
		"bot":         {"rules", "table"},
		"lobby":       {"rules", "table", "metrics"},
		"tui":         {"rules", "table", "lobby"},
		"adapter/ssh": {"rules", "table", "lobby", "tui", "metrics"},
		"adapter/web": {"rules", "table", "lobby", "tui", "metrics"},
	}

	// Core layers that must never depend on HTTP/WebSocket/SSH/TUI presentation frameworks.
	corePackages := map[string]bool{
		"metrics": true,
		"rules":   true,
		"store":   true,
		"table":   true,
		"bot":     true,
		"lobby":   true,
	}

	forbiddenCoreFrameworks := []string{
		"github.com/gin-gonic/gin",
		"github.com/ginmills/ginmill",
		"github.com/gjchentw/go-kittyd",
		"charm.land/wish",
		"charm.land/bubbletea",
		"charm.land/lipgloss",
		"github.com/charmbracelet/wish",
		"github.com/charmbracelet/bubbletea",
		"github.com/charmbracelet/lipgloss",
	}

	// Pure domain layer (internal/rules) must not perform I/O, networking, or DB access.
	// Note: importing "time" strictly for time.Duration value types is allowed; wall-clock calls
	// (time.Now/Sleep/After) and goroutines/channels are rejected by TestArchitecture_RulesPurity.
	forbiddenRulesStdlib := []string{
		"database/sql",
		"io",
		"net",
		"net/http",
		"os",
		"os/exec",
	}

	internalRoot := filepath.Join("..", "..", "internal")
	fset := token.NewFileSet()
	seenPackages := make(map[string]int)

	err := filepath.WalkDir(internalRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}

		relDir, err := filepath.Rel(internalRoot, filepath.Dir(path))
		if err != nil {
			return err
		}
		pkgKey := filepath.ToSlash(relDir)

		allowed, known := allowedInternalImports[pkgKey]
		if !known {
			t.Errorf("unregistered internal package %q (%s): declare its allowed layering rules in arch_test.go", pkgKey, path)
			return nil
		}
		seenPackages[pkgKey]++

		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("parse imports in %s: %v", path, err)
			return nil
		}

		for _, spec := range file.Imports {
			impPath, unquoteErr := strconv.Unquote(spec.Path.Value)
			if unquoteErr != nil {
				t.Errorf("unquote import %s in %s: %v", spec.Path.Value, path, unquoteErr)
				continue
			}

			// Security baseline: os/exec is forbidden across all internal packages.
			if impPath == "os/exec" {
				t.Errorf("security violation: %s imports forbidden package %q", path, impPath)
			}

			// Check internal/* unidirectional dependency rules.
			if targetPkg, isInternal := strings.CutPrefix(impPath, moduleInternalPrefix); isInternal {
				if targetPkg != pkgKey && !slices.Contains(allowed, targetPkg) {
					t.Errorf("layering violation: internal/%s (%s) imports disallowed internal/%s (allowed: %v)",
						pkgKey, filepath.Base(path), targetPkg, allowed)
				}
			}

			// Check zero-framework-pollution invariant for core packages.
			if corePackages[pkgKey] {
				for _, forbidden := range forbiddenCoreFrameworks {
					if impPath == forbidden || strings.HasPrefix(impPath, forbidden+"/") {
						t.Errorf("framework pollution: core package internal/%s (%s) imports forbidden framework %q",
							pkgKey, filepath.Base(path), impPath)
					}
				}
			}

			// Check pure-domain I/O restrictions for internal/rules.
			if pkgKey == "rules" && slices.Contains(forbiddenRulesStdlib, impPath) {
				t.Errorf("purity violation: internal/rules (%s) imports forbidden I/O package %q",
					filepath.Base(path), impPath)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir(%s): %v", internalRoot, err)
	}

	for _, required := range []string{"metrics", "rules", "store", "table", "bot", "lobby", "tui", "adapter/ssh", "adapter/web"} {
		if seenPackages[required] == 0 {
			t.Errorf("expected at least one non-test .go file in internal/%s, found 0", required)
		}
	}
}

// TestArchitecture_RulesPurity verifies internal/rules never spawns goroutines, creates channels,
// or reads the wall-clock (time.Now / time.Sleep / time.After).
func TestArchitecture_RulesPurity(t *testing.T) {
	t.Parallel()

	rulesDir := filepath.Join("..", "..", "internal", "rules")
	fset := token.NewFileSet()
	forbiddenTimeCalls := map[string]bool{
		"Now":       true,
		"Since":     true,
		"Until":     true,
		"Sleep":     true,
		"After":     true,
		"AfterFunc": true,
		"NewTimer":  true,
		"NewTicker": true,
		"Tick":      true,
	}

	err := filepath.WalkDir(rulesDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.GoStmt:
				t.Errorf("purity violation: internal/rules (%s) spawns goroutine", filepath.Base(path))
			case *ast.ChanType:
				t.Errorf("purity violation: internal/rules (%s) declares channel type", filepath.Base(path))
			case *ast.SelectorExpr:
				if id, ok := node.X.(*ast.Ident); ok && id.Name == "time" && forbiddenTimeCalls[node.Sel.Name] {
					t.Errorf("purity violation: internal/rules (%s) calls wall-clock time.%s", filepath.Base(path), node.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir(%s): %v", rulesDir, err)
	}
}
