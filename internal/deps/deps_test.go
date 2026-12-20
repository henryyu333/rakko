package deps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	cmdPrefix  = "rakko/cmd/"
	intPrefix  = "rakko/internal/"
	appPrefix  = "rakko/internal/app/"
	shellPath  = "rakko/internal/app/shell"
	listBudget = 60 * time.Second
)

// pkg is the subset of `go list -json` the check reads. The patterns given
// to go list are the module's own roots, never a bare directory scan, so a
// stray .go file cannot smuggle in. TestImports and XTestImports keep the
// package's own tests in the graph:
// an in-package test can invert a dependency just as a production file can.
type pkg struct {
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

// allImports lists every package p imports, production and test files.
func (p pkg) allImports() []string {
	out := make([]string, 0, len(p.Imports)+len(p.TestImports)+len(p.XTestImports))
	out = append(out, p.Imports...)
	out = append(out, p.TestImports...)
	out = append(out, p.XTestImports...)
	return out
}

// TestDependencyDirections checks the layout rules of the app:
//
//  1. base packages (rakko/internal/… other than internal/app/…) must not
//     import rakko/cmd/… or rakko/internal/app/…;
//  2. feature packages (rakko/internal/app/<feature>) must not import each
//     other or the shell; internal/app/shell may import every feature;
//  3. nothing under rakko/internal/app/… may import rakko/cmd/….
//
// Every package is listed for macOS and Windows and its test imports count
// too, so a Windows-only or test-only inversion cannot hide behind the
// host's GOOS. A violation fails the run. The test also prints the import
// graph of the current base packages.
func TestDependencyDirections(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := listPackages(root)
	if err != nil {
		t.Fatal(err)
	}
	var cmd, base, app, other int
	for _, p := range pkgs {
		switch {
		case strings.HasPrefix(p.ImportPath, cmdPrefix):
			cmd++
		case isBase(p.ImportPath):
			base++
		case strings.HasPrefix(p.ImportPath, appPrefix):
			app++
		case strings.HasPrefix(p.ImportPath, "rakko/"):
			other++
		}
	}
	t.Logf("packages under the module roots: %d (cmd %d, internal base %d, internal/app %d, other %d)",
		len(pkgs), cmd, base, app, other)

	rakko := func(p pkg) []string {
		seen := map[string]bool{}
		var own []string
		for _, imp := range p.allImports() {
			if strings.HasPrefix(imp, "rakko/") && imp != p.ImportPath && !seen[imp] {
				seen[imp] = true
				own = append(own, imp)
			}
		}
		slices.Sort(own)
		return own
	}

	for _, v := range dependencyViolations(pkgs) {
		violationf(t, "%s", v)
	}

	// Current base-package graph: the check's own evidence trail, printed
	// every run.
	graph := map[string][]string{}
	for _, p := range pkgs {
		if strings.HasPrefix(p.ImportPath, intPrefix) {
			graph[p.ImportPath] = rakko(p)
		}
	}
	t.Logf("internal packages: %d; base-package import edges:", len(graph))
	for _, p := range slices.Sorted(maps.Keys(graph)) {
		if own := graph[p]; len(own) > 0 {
			t.Logf("  %s -> %s", p, strings.Join(own, " "))
		}
	}
}

// dependencyViolations lists every rule break in pkgs, in rule order. The
// caller decides whether a break fails the run; TestShellLayerRules feeds it
// packages that break each rule and asserts they are caught, so the check
// itself cannot silently stop working.
func dependencyViolations(pkgs []pkg) []string {
	var out []string
	add := func(format string, args ...any) {
		out = append(out, fmt.Sprintf(format, args...))
	}
	// Rule 1 and rule 3.
	for _, p := range pkgs {
		if isBase(p.ImportPath) {
			for _, imp := range p.allImports() {
				if strings.HasPrefix(imp, cmdPrefix) || strings.HasPrefix(imp, appPrefix) {
					add("rule 1: base package %s imports %s", p.ImportPath, imp)
				}
			}
		}
		if strings.HasPrefix(p.ImportPath, appPrefix) {
			for _, imp := range p.allImports() {
				if strings.HasPrefix(imp, cmdPrefix) {
					add("rule 3: %s imports %s", p.ImportPath, imp)
				}
			}
		}
	}
	// Rule 2: a feature may not import another feature or the shell; the
	// shell may import every feature.
	for _, p := range pkgs {
		if !strings.HasPrefix(p.ImportPath, appPrefix) || p.ImportPath == shellPath {
			continue
		}
		for _, imp := range p.allImports() {
			if strings.HasPrefix(imp, appPrefix) && imp != p.ImportPath {
				add("rule 2: %s imports feature %s", p.ImportPath, imp)
			}
		}
	}
	return out
}

// TestShellLayerRules proves the shell layer's rules catch a break: a base
// package reaching into internal/app, a feature importing the shell, and an
// app package importing cmd all fail; the shell importing features and base
// packages does not.
func TestShellLayerRules(t *testing.T) {
	pkgs := []pkg{
		{ImportPath: "rakko/internal/base"},
		{ImportPath: "rakko/internal/basebad", Imports: []string{"rakko/internal/app/shell"}},
		{ImportPath: "rakko/internal/app/shell", Imports: []string{"rakko/internal/app/board", "rakko/internal/base"}},
		{ImportPath: "rakko/internal/app/board", Imports: []string{"rakko/internal/app/shell"}},
		{ImportPath: "rakko/internal/app/note", TestImports: []string{"rakko/cmd/rakko"}},
		{ImportPath: "rakko/internal/app/note", XTestImports: []string{"rakko/internal/app/note"}},
	}
	want := []string{
		"rule 1: base package rakko/internal/basebad imports rakko/internal/app/shell",
		"rule 3: rakko/internal/app/note imports rakko/cmd/rakko",
		"rule 2: rakko/internal/app/board imports feature rakko/internal/app/shell",
	}
	if got := dependencyViolations(pkgs); !slices.Equal(got, want) {
		t.Fatalf("violations = %q, want %q", got, want)
	}
}

// violationf reports a rule break; every break fails the run.
func violationf(t *testing.T, format string, args ...any) {
	t.Errorf("DEPS: "+format, args...)
}

func isBase(importPath string) bool {
	return strings.HasPrefix(importPath, intPrefix) && !strings.HasPrefix(importPath, appPrefix)
}

// moduleRoot walks up from the test binary's working directory to the
// directory holding go.mod.
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod found in or above the test directory")
		}
		dir = parent
	}
}

// listPackages runs `go list -json` over the module's own package roots on
// both platforms the app ships, and merges the answers by import path. A
// `*_windows.go` import inversion is invisible to a single host run, and so
// is a base package's test importing a feature. go list reads the module's
// package graph, not the raw directories, so stray files outside the
// package roots cannot affect its result.
func listPackages(root string) ([]pkg, error) {
	byPath := map[string]*pkg{}
	for _, target := range []struct{ goos, goarch string }{
		{"darwin", "arm64"},
		{"windows", "amd64"},
	} {
		pkgs, err := listPackagesFor(root, target.goos, target.goarch)
		if err != nil {
			return nil, fmt.Errorf("GOOS=%s: %w", target.goos, err)
		}
		for _, p := range pkgs {
			merged, ok := byPath[p.ImportPath]
			if !ok {
				cp := p
				byPath[p.ImportPath] = &cp
				continue
			}
			merged.Imports = mergeImports(merged.Imports, p.Imports)
			merged.TestImports = mergeImports(merged.TestImports, p.TestImports)
			merged.XTestImports = mergeImports(merged.XTestImports, p.XTestImports)
		}
	}
	if len(byPath) == 0 {
		return nil, errors.New("go list listed no packages under ./cmd/... ./internal/... ./locales/...")
	}
	out := make([]pkg, 0, len(byPath))
	for _, p := range byPath {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b pkg) int { return strings.Compare(a.ImportPath, b.ImportPath) })
	return out, nil
}

// listPackagesFor runs go list for one target platform.
func listPackagesFor(root, goos, goarch string) ([]pkg, error) {
	ctx, cancel := context.WithTimeout(context.Background(), listBudget)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "list", "-json",
		"./cmd/...", "./internal/...", "./locales/...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var pkgs []pkg
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p pkg
		if err := dec.Decode(&p); err != nil {
			if !errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("parsing go list output: %w", err)
			}
			break
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

// mergeImports is the union of two import lists, sorted.
func mergeImports(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	var out []string
	for _, list := range [][]string{a, b} {
		for _, imp := range list {
			if !seen[imp] {
				seen[imp] = true
				out = append(out, imp)
			}
		}
	}
	slices.Sort(out)
	return out
}
