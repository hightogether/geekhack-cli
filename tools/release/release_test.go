package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestVersionOf(t *testing.T) {
	for tag, want := range map[string]string{
		"v0.1.0": "0.1.0", "v1.20.3-rc.1": "1.20.3-rc.1",
		"": "", "0.1.0": "", "v1.2": "", "v1.2.3 -X main.a=b": "", "v1.2.3\n": "",
	} {
		got, err := versionOf(tag)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("versionOf(%q) = %q, %v; want %q", tag, got, err, want)
		}
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPack(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), "program")
	write(t, filepath.Join(dir, "b"), "text")
	files := []file{
		{name: "ghk", path: filepath.Join(dir, "a"), mode: 0o755},
		{name: "licenses/x/LICENSE", path: filepath.Join(dir, "b"), mode: 0o644},
	}
	modified := time.Unix(1_800_000_000, 0).UTC()
	want := []string{"f/ghk 755 program", "f/licenses/x/LICENSE 644 text"}

	t.Run("tar.gz", func(t *testing.T) {
		data, err := packTarGz("f", files, modified)
		if err != nil {
			t.Fatal(err)
		}
		unzipped, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for r := tar.NewReader(unzipped); ; {
			h, err := r.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if h.Uname != "" || h.Gname != "" || h.Uid != 0 || !h.ModTime.Equal(modified) {
				t.Errorf("unexpected header %+v", h)
			}
			got = append(got, describe(t, h.Name, h.FileInfo().Mode(), r))
		}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("zip", func(t *testing.T) {
		data, err := packZip("f", files, modified)
		if err != nil {
			t.Fatal(err)
		}
		r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range r.File {
			content, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, describe(t, f.Name, f.Mode(), content))
			content.Close()
		}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func describe(t *testing.T, name string, mode os.FileMode, r io.Reader) string {
	t.Helper()
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%s %o %s", name, mode.Perm(), data)
}

func TestModuleLicenses(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"LICENSE", "LICENSE-SQLITE", "PATENTS", "license.go", "README.md",
		"used/COPYING", "used/deep/code.go", "unused/LICENSE",
	} {
		write(t, filepath.Join(root, name), "x")
	}
	files, err := moduleLicenses("example.com/m", root, []string{filepath.Join(root, "used", "deep")})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, f.name)
	}
	slices.Sort(got)
	want := []string{
		"licenses/example.com/m/LICENSE", "licenses/example.com/m/LICENSE-SQLITE",
		"licenses/example.com/m/PATENTS", "licenses/example.com/m/used/COPYING",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	if _, err := moduleLicenses("example.com/none", t.TempDir(), nil); err == nil {
		t.Error("a library without a license was accepted")
	}
}
