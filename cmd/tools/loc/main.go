// Command loc reports implementation and test line counts for Go packages.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"
)

type goPackage struct {
	ImportPath string
	Dir        string
}

type language struct {
	Name  string
	Files []struct {
		Location string
		Filename string
		Lines    int
	}
}

type lineCounts struct {
	Lines        int
	TestLines    int
	FixtureLines int
}

func main() {
	if err := report(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func report(out io.Writer) error {
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("locate repository: %w", err)
	}
	list := exec.Command("go", "list", "-json=ImportPath,Dir", "./...")
	list.Stderr = os.Stderr
	data, err := list.Output()
	if err != nil {
		return fmt.Errorf("list Go packages: %w", err)
	}

	packages := json.NewDecoder(bytes.NewReader(data))
	var entries []goPackage
	dirs := make(map[string]bool)
	for packages.More() {
		var pkg goPackage
		if err := packages.Decode(&pkg); err != nil {
			return fmt.Errorf("decode Go package: %w", err)
		}

		entries = append(entries, pkg)
		dirs[pkg.Dir] = true
	}

	var formatted strings.Builder
	table := tabwriter.NewWriter(&formatted, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "Package\tCode\tTest\tFixture")
	var total lineCounts
	for _, pkg := range entries {
		counts, err := countLines(pkg, root, dirs)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(table, "%s\t%d\t%d\t%d\n", pkg.ImportPath, counts.Lines, counts.TestLines, counts.FixtureLines)
		total.Lines += counts.Lines
		total.TestLines += counts.TestLines
		total.FixtureLines += counts.FixtureLines
	}
	_, _ = fmt.Fprintf(table, "Total\t%d\t%d\t%d\n", total.Lines, total.TestLines, total.FixtureLines)
	_ = table.Flush()
	if _, err := io.WriteString(out, formatted.String()); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

func countLines(pkg goPackage, root string, dirs map[string]bool) (lineCounts, error) {
	cmd := exec.Command("go", "tool", "scc", "--by-file", "--format", "json", pkg.Dir)
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return lineCounts{}, fmt.Errorf("run scc for %s: %w", pkg.ImportPath, err)
	}

	var languages []language
	if err := json.Unmarshal(data, &languages); err != nil {
		return lineCounts{}, fmt.Errorf("decode scc output for %s: %w", pkg.ImportPath, err)
	}

	var counts lineCounts
	for _, lang := range languages {
		if lang.Name == "TOML" {
			for _, file := range lang.Files {
				if fixtureBelongsTo(file.Location, pkg.Dir, root, dirs) {
					counts.FixtureLines += file.Lines
				}
			}
		}
		if lang.Name != "Go" {
			continue
		}
		for _, file := range lang.Files {
			if filepath.Dir(file.Location) != pkg.Dir {
				continue
			}
			if strings.HasSuffix(file.Filename, "_test.go") {
				counts.TestLines += file.Lines
			} else {
				counts.Lines += file.Lines
			}
		}
	}
	return counts, nil
}

func fixtureBelongsTo(location, packageDir, root string, dirs map[string]bool) bool {
	relative, ok := strings.CutPrefix(filepath.ToSlash(location), filepath.ToSlash(root)+"/")
	if !ok || !isFixture(relative) {
		return false
	}
	for dir := filepath.Dir(location); dir != packageDir; dir = filepath.Dir(dir) {
		if dirs[dir] || filepath.Dir(dir) == dir {
			return false
		}
	}
	return true
}

func isFixture(relative string) bool {
	return strings.HasSuffix(relative, ".toml") &&
		(relative == "testing/example.toml" ||
			strings.HasPrefix(relative, "tests/") ||
			strings.HasPrefix(relative, "config/tests/") ||
			strings.HasPrefix(relative, "examples/") ||
			strings.Contains("/"+relative, "/testdata/"))
}
