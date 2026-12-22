// Command release builds ghk for every supported system and packs each binary
// with its documents and licenses, plus a file with the SHA-256 sums. It
// publishes nothing. Run it from the root of the repository:
//
//	go run ./tools/release -tag v1.2.3
package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	mainPackage = "./cmd/ghk"
	versionVar  = "github.com/hightogether/geekhack-cli/internal/cli.version"
)

type target struct{ goos, goarch string }

var targets = []target{
	{"darwin", "amd64"}, {"darwin", "arm64"},
	{"linux", "amd64"}, {"linux", "arm64"},
	{"windows", "amd64"}, {"windows", "arm64"},
}

func (t target) env() []string {
	return append(os.Environ(), "CGO_ENABLED=0", "GOOS="+t.goos, "GOARCH="+t.goarch)
}

func (t target) binary() string {
	if t.goos == "windows" {
		return "ghk.exe"
	}
	return "ghk"
}

// name of the folder inside the archive and, with an extension, of the archive.
func (t target) name(version string) string {
	system := t.goos
	if system == "darwin" {
		system = "macos"
	}
	return "ghk_" + version + "_" + system + "_" + t.goarch
}

func main() {
	tag := flag.String("tag", "", "tag to build, such as v1.2.3")
	out := flag.String("out", "dist", "folder for the archives; it must be empty or not exist")
	flag.Parse()
	if err := release(*tag, *out); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

var tagPattern = regexp.MustCompile(`^v([0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?)$`)

func versionOf(tag string) (string, error) {
	m := tagPattern.FindStringSubmatch(tag)
	if m == nil {
		return "", fmt.Errorf("tag %q is not like v1.2.3", tag)
	}
	return m[1], nil
}

func release(tag, out string) error {
	version, err := versionOf(tag)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if old, err := os.ReadDir(out); err != nil {
		return err
	} else if len(old) > 0 {
		return fmt.Errorf("%s is not empty", out)
	}
	modified, err := commitTime()
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "ghk-release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	var sums strings.Builder
	for _, t := range targets {
		files, err := contents(t, version, work)
		if err != nil {
			return fmt.Errorf("%s/%s: %w", t.goos, t.goarch, err)
		}
		pack, extension := packTarGz, ".tar.gz"
		if t.goos == "windows" {
			pack, extension = packZip, ".zip"
		}
		data, err := pack(t.name(version), files, modified)
		if err != nil {
			return err
		}
		name := t.name(version) + extension
		if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), name)
		fmt.Println(name)
	}
	return os.WriteFile(filepath.Join(out, "SHA256SUMS"), []byte(sums.String()), 0o644)
}

// contents builds ghk for t and returns everything that goes in its archive.
func contents(t target, version, work string) ([]file, error) {
	path := filepath.Join(work, t.name(version), t.binary())
	// -trimpath keeps the folders of this computer out of the binary.
	build := exec.Command("go", "build", "-trimpath", "-ldflags", "-X "+versionVar+"="+version, "-o", path, mainPackage)
	build.Env = t.env()
	if _, err := output(build); err != nil {
		return nil, err
	}
	if t.goos == runtime.GOOS && t.goarch == runtime.GOARCH {
		if err := checkVersion(path, version); err != nil {
			return nil, err
		}
	}
	files := []file{{name: t.binary(), path: path, mode: 0o755}}
	for _, name := range []string{"LICENSE", "README.md"} {
		files = append(files, file{name: name, path: name, mode: 0o644})
	}
	licenses, err := licensesOf(t)
	return append(files, licenses...), err
}

func checkVersion(binary, version string) error {
	got, err := output(exec.Command(binary, "version"))
	if err != nil {
		return err
	}
	if got != "ghk "+version {
		return fmt.Errorf("the binary says %q, want version %s", got, version)
	}
	return nil
}

// commitTime is the date of the files in the archives, so that building a
// commit twice gives the same archives.
func commitTime() (time.Time, error) {
	text, err := output(exec.Command("git", "log", "-1", "--format=%ct"))
	if err != nil {
		return time.Time{}, err
	}
	seconds, err := strconv.ParseInt(text, 10, 64)
	return time.Unix(seconds, 0).UTC(), err
}

func output(cmd *exec.Cmd) (string, error) {
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w", strings.Join(cmd.Args, " "), err)
	}
	return strings.TrimSpace(string(data)), nil
}
