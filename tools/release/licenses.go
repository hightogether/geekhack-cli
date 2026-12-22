package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var licenseName = regexp.MustCompile(`(?i)^(licen[sc]e|copying|copyright|notice|patents|authors)([-._].*)?$`)

// licensesOf returns the license files of Go and of the libraries that end up in
// the binary for t, which are not the same on every system.
func licensesOf(t target) ([]file, error) {
	files, err := goLicenses()
	if err != nil {
		return nil, err
	}
	list := exec.Command("go", "list", "-deps", "-f",
		"{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Dir}}\t{{$.Dir}}{{end}}{{end}}", mainPackage)
	list.Env = t.env()
	text, err := output(list)
	if err != nil {
		return nil, err
	}
	packages := map[string][]string{} // by module
	roots := map[string]string{}
	for line := range strings.Lines(text) {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) != 3 {
			continue // blank: the standard library and ghk itself
		}
		roots[fields[0]] = fields[1]
		packages[fields[0]] = append(packages[fields[0]], fields[2])
	}
	if len(roots) == 0 {
		return nil, errors.New("no libraries found")
	}
	for module, root := range roots {
		found, err := moduleLicenses(module, root, packages[module])
		if err != nil {
			return nil, err
		}
		files = append(files, found...)
	}
	slices.SortFunc(files, func(a, b file) int { return strings.Compare(a.name, b.name) })
	return files, nil
}

// moduleLicenses looks in the folders of the packages used and in those above
// them, up to the root of the module: code copied from elsewhere can have its own
// license next to it.
func moduleLicenses(module, root string, packages []string) ([]file, error) {
	var files []file
	seen := map[string]bool{}
	for _, dir := range append(packages, root) {
		for ; !seen[dir]; dir = filepath.Dir(dir) {
			seen[dir] = true
			relative, err := filepath.Rel(root, dir)
			if err != nil {
				return nil, err
			}
			found, err := licensesIn(dir, path.Join(module, filepath.ToSlash(relative)))
			if err != nil {
				return nil, err
			}
			files = append(files, found...)
			if dir == root {
				break
			}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no license found for %s", module)
	}
	return files, nil
}

// goLicenses returns those of Go, whose runtime and standard library are part of
// every binary. Homebrew keeps the license one folder above GOROOT.
func goLicenses() ([]file, error) {
	root, err := output(exec.Command("go", "env", "GOROOT"))
	if err != nil {
		return nil, err
	}
	files, err := licensesIn(root, "go")
	if err != nil {
		return nil, err
	}
	hasLicense := func(f file) bool { return f.name == "licenses/go/LICENSE" }
	if !slices.ContainsFunc(files, hasLicense) {
		above := filepath.Join(filepath.Dir(root), "LICENSE")
		if _, err := os.Stat(above); err != nil {
			return nil, fmt.Errorf("no license found for Go: %w", err)
		}
		files = append(files, file{name: "licenses/go/LICENSE", path: above, mode: 0o644})
	}
	return files, nil
}

func licensesIn(dir, name string) ([]file, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []file
	for _, entry := range entries {
		if entry.Type().IsRegular() && licenseName.MatchString(entry.Name()) && filepath.Ext(entry.Name()) != ".go" {
			files = append(files, file{
				name: path.Join("licenses", name, entry.Name()),
				path: filepath.Join(dir, entry.Name()),
				mode: 0o644,
			})
		}
	}
	return files, nil
}
