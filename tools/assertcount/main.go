// Command assertcount compares the test surface of two commits: the number
// of test functions, subtests (t.Run), assertions (t.Fatal, t.Fatalf,
// t.Error, t.Errorf, t.Fail, t.FailNow on a *testing.T/B or testing.TB) and
// skips (t.Skip, t.Skipf, t.SkipNow). A run that lost tests, subtests or
// assertions, or that gained skips, exits 1, so a refactor that drops or
// weakens tests cannot pass as "green". Per-package moves are reported but
// judged by the total, because a test can move between packages intact.
//
// Usage:
//
//	go run ./tools/assertcount <base> [<head>]
//
// The head defaults to HEAD. Both commits are checked out into temporary
// worktrees, so the caller's working tree is untouched; the worktrees are
// removed when the command ends.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type packageCounts struct {
	tests      int
	runs       int
	assertions int
	skips      int
	// testSkips is the skip count of each test function and each shared
	// testing helper, so a new gated test may add skips while an existing
	// test or helper may not.
	testSkips map[string]int
}

func main() {
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: go run ./tools/assertcount <base> [<head>]\n")
	}
	flag.Parse()
	if flag.NArg() < 1 || flag.NArg() > 2 {
		flag.Usage()
		os.Exit(2)
	}
	base := flag.Arg(0)
	head := "HEAD"
	if flag.NArg() == 2 {
		head = flag.Arg(1)
	}
	repo, err := moduleRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "assertcount:", err)
		os.Exit(2)
	}
	baseCounts, err := countCommit(repo, base)
	if err != nil {
		fmt.Fprintln(os.Stderr, "assertcount:", err)
		os.Exit(2)
	}
	headCounts, err := countCommit(repo, head)
	if err != nil {
		fmt.Fprintln(os.Stderr, "assertcount:", err)
		os.Exit(2)
	}
	compare(base, head, baseCounts, headCounts)
}

// moduleRoot finds the checkout this binary runs in.
func moduleRoot() (string, error) {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("find the checkout: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func countCommit(repo, rev string) (map[string]packageCounts, error) {
	tree, cleanup, err := checkout(repo, rev)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	files, err := trackedTestFiles(repo, rev)
	if err != nil {
		return nil, err
	}
	out := map[string]packageCounts{}
	for _, rel := range files {
		c, err := countFile(filepath.Join(tree, rel))
		if err != nil {
			return nil, err
		}
		pkg := filepath.Dir(rel)
		cur := out[pkg]
		mergeCounts(&cur, c)
		out[pkg] = cur
	}
	return out, nil
}

// mergeCounts adds one test file's counts into the package total,
// including every test's skip count so per-test regressions survive.
func mergeCounts(dst *packageCounts, src packageCounts) {
	dst.tests += src.tests
	dst.runs += src.runs
	dst.assertions += src.assertions
	dst.skips += src.skips
	if len(src.testSkips) == 0 {
		return
	}
	if dst.testSkips == nil {
		dst.testSkips = map[string]int{}
	}
	for name, n := range src.testSkips {
		dst.testSkips[name] += n
	}
}

// checkout puts a commit into a temporary worktree.
func checkout(repo, rev string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "rakko-assertcount-")
	if err != nil {
		return "", nil, err
	}
	tree := filepath.Join(dir, "tree")
	cmd := exec.Command("git", "-C", repo, "worktree", "add", "-q", "--detach", tree, rev)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, fmt.Errorf("check out %s: %w: %s", rev, err, out)
	}
	cleanup := func() {
		_ = exec.Command("git", "-C", repo, "worktree", "remove", "--force", tree).Run()
		_ = os.RemoveAll(dir)
	}
	return tree, cleanup, nil
}

// trackedTestFiles lists the commit's tracked _test.go files, relative to
// the checkout root.
func trackedTestFiles(repo, rev string) ([]string, error) {
	cmd := exec.Command("git", "-C", repo, "ls-tree", "-r", "--name-only", rev)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", rev, err)
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasSuffix(line, "_test.go") {
			files = append(files, line)
		}
	}
	sort.Strings(files)
	return files, nil
}

func countFile(path string) (packageCounts, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return packageCounts{}, err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return packageCounts{}, fmt.Errorf("parse %s: %w", path, err)
	}
	var c packageCounts
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		var f packageCounts
		isTest := strings.HasPrefix(fn.Name.Name, "Test") && fn.Name.Name != "TestMain"
		if isTest {
			f.tests++
		}
		receivers := paramReceivers(fn.Type)
		if fn.Body != nil {
			countCalls(fn.Body, receivers, &f)
		}
		c.tests += f.tests
		c.runs += f.runs
		c.assertions += f.assertions
		c.skips += f.skips
		if (isTest || len(receivers) > 0) && fn.Name.Name != "TestMain" {
			if c.testSkips == nil {
				c.testSkips = map[string]int{}
			}
			c.testSkips[fn.Name.Name] = f.skips
		}
	}
	return c, nil
}

// paramReceivers names the parameters whose type is *testing.T, *testing.B
// or testing.TB. Only calls on those names are assertions; err.Error() and
// other methods that happen to be called Error are not.
func paramReceivers(ft *ast.FuncType) map[string]bool {
	out := map[string]bool{}
	if ft.Params == nil {
		return out
	}
	for _, field := range ft.Params.List {
		if !isTestingType(field.Type) {
			continue
		}
		for _, name := range field.Names {
			out[name.Name] = true
		}
	}
	return out
}

func isTestingType(expr ast.Expr) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "testing" {
		return false
	}
	switch sel.Sel.Name {
	case "T", "B", "TB":
		return true
	}
	return false
}

// countCalls walks one function body. A nested func literal sees the outer
// receivers (it captures t) plus its own testing parameters.
func countCalls(body *ast.BlockStmt, receivers map[string]bool, c *packageCounts) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			next := receivers
			if own := paramReceivers(x.Type); len(own) != 0 {
				next = map[string]bool{}
				for name := range receivers {
					next[name] = true
				}
				for name := range own {
					next[name] = true
				}
			}
			countCalls(x.Body, next, c)
			return false
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			recv, ok := sel.X.(*ast.Ident)
			if !ok || !receivers[recv.Name] {
				return true
			}
			switch sel.Sel.Name {
			case "Fatal", "Fatalf", "Fail", "FailNow", "Error", "Errorf":
				c.assertions++
			case "Run":
				c.runs++
			case "Skip", "Skipf", "SkipNow":
				c.skips++
			}
		}
		return true
	})
}

// testSkipsByPackage flattens per-package test skips with the package in
// the key, so two packages' TestBar never share one counter.
func testSkipsByPackage(counts map[string]packageCounts) map[string]int {
	out := map[string]int{}
	for pkg, c := range counts {
		for name, n := range c.testSkips {
			out[pkg+"."+name] += n
		}
	}
	return out
}

// addedSkips lists the tests that existed in the base and now skip more:
// a new gated test may start skipped, but weakening an existing one is the
// regression this tool exists to catch.
func addedSkips(base, head map[string]int) []string {
	var out []string
	for name, was := range base {
		if now := head[name]; now > was {
			out = append(out, fmt.Sprintf("%s: %d -> %d skips", name, was, now))
		}
	}
	sort.Strings(out)
	return out
}

func compare(base, head string, baseCounts, headCounts map[string]packageCounts) {
	pkgs := map[string]bool{}
	for pkg := range baseCounts {
		pkgs[pkg] = true
	}
	for pkg := range headCounts {
		pkgs[pkg] = true
	}
	names := make([]string, 0, len(pkgs))
	for pkg := range pkgs {
		names = append(names, pkg)
	}
	sort.Strings(names)

	var baseTests, headTests, baseRuns, headRuns int
	var baseAsserts, headAsserts, baseSkips, headSkips int
	baseTestSkips, headTestSkips := testSkipsByPackage(baseCounts), testSkipsByPackage(headCounts)
	for _, pkg := range names {
		before, after := baseCounts[pkg], headCounts[pkg]
		baseTests += before.tests
		headTests += after.tests
		baseRuns += before.runs
		headRuns += after.runs
		baseAsserts += before.assertions
		headAsserts += after.assertions
		baseSkips += before.skips
		headSkips += after.skips
	}
	fmt.Printf("%-58s %6s %6s %11s %6s\n", "package", "tests", "runs", "assertions", "skips")
	for _, pkg := range names {
		before, after := baseCounts[pkg], headCounts[pkg]
		mark := ""
		switch {
		case before.tests == 0 && before.runs == 0 && before.assertions == 0:
			mark = "  NEW"
		case before.tests != after.tests || before.runs != after.runs ||
			before.assertions != after.assertions || before.skips != after.skips:
			// Moving a test between packages changes this row but not the
			// total; the totals decide.
			mark = "  CHANGED"
		}
		fmt.Printf("%-58s %6d %6d %11d %6d%s\n",
			pkg, after.tests, after.runs, after.assertions, after.skips, mark)
	}
	fmt.Printf("%-58s %6d %6d %11d %6d\n", "TOTAL", headTests, headRuns, headAsserts, headSkips)
	fmt.Printf("%s -> %s: tests %d -> %d, runs %d -> %d, assertions %d -> %d, skips %d -> %d\n",
		base, head, baseTests, headTests, baseRuns, headRuns,
		baseAsserts, headAsserts, baseSkips, headSkips)
	fail := false
	if headTests < baseTests || headRuns < baseRuns || headAsserts < baseAsserts {
		fmt.Println("the head lost tests, subtests or assertions:")
		fmt.Printf("  tests %d -> %d, runs %d -> %d, assertions %d -> %d\n",
			baseTests, headTests, baseRuns, headRuns, baseAsserts, headAsserts)
		fail = true
	}
	if added := addedSkips(baseTestSkips, headTestSkips); len(added) != 0 {
		fmt.Println("existing tests gained skips:")
		for _, line := range added {
			fmt.Printf("  %s\n", line)
		}
		fail = true
	}
	if fail {
		os.Exit(1)
	}
}
