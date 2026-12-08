//go:build mage

// Package main defines the development tasks that Mage runs. Run them from the
// repository root with go tool mage, or with a mage binary from
// go install github.com/magefile/mage, which supports tab completion. List them
// with -l. Extra go test flags go in GOFLAGS, for example GOFLAGS=-v.
package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/magefile/mage/mg"
	"github.com/magefile/mage/sh"
)

const (
	// fullTags adds the integration and e2e tests, and with them the
	// conformance suite against this package.
	fullTags = "-tags=integration,e2e"
	// timeout covers the full suite under the race detector, which takes
	// several minutes.
	timeout = "-timeout=30m"
	// coverPkg is the code that the coverage report measures. It leaves out
	// internal/zeroperl, the generated wasm2go output.
	coverPkg = "-coverpkg=github.com/lbe/go-exiftool-wasm,github.com/lbe/go-exiftool-wasm/internal/testutil"

	// conformanceExiftool is the ExifTool version that ConformanceNcruces
	// installs when there is no exiftool on PATH, and conformanceDist is
	// where it goes.
	conformanceExiftool = "13.55"
	conformanceDist     = "testdata/conformance/dist"
)

// Test runs the unit tests. They need no Perl or WebAssembly.
func Test() error {
	return sh.RunV(mg.GoCmd(), "test", "./...")
}

// TestAll runs the unit, integration and e2e tests, and the conformance suite
// against this package.
func TestAll() error {
	return sh.RunV(mg.GoCmd(), "test", fullTags, timeout, "./...")
}

// TestRace runs what CI runs: TestAll under the race detector, without the
// test cache.
func TestRace() error {
	return sh.RunV(mg.GoCmd(), "test", fullTags, "-race", "-count=1", timeout, "./...")
}

// Cover runs the full suite with coverage and writes coverage.out and
// coverage.html.
func Cover() error {
	if err := sh.RunV(mg.GoCmd(), "test", fullTags, "-count=1", timeout,
		"-coverprofile=coverage.out", coverPkg, "./..."); err != nil {
		return err
	}
	if err := sh.RunV(mg.GoCmd(), "tool", "cover", "-html=coverage.out", "-o", "coverage.html"); err != nil {
		return err
	}
	out, err := sh.Output(mg.GoCmd(), "tool", "cover", "-func=coverage.out")
	if err != nil {
		return err
	}
	lines := strings.Split(out, "\n")
	fmt.Println(lines[len(lines)-1])
	fmt.Println("Coverage report: coverage.html")
	return nil
}

// ConformanceNcruces runs the conformance suite against
// github.com/ncruces/go-exiftool, which runs the exiftool on PATH. When there
// is none, it first installs ExifTool 13.55 into testdata/conformance/dist.
// On Windows ncruces needs an exiftool.exe on PATH, because Go cannot run the
// extensionless Perl script that it would install.
func ConformanceNcruces() error {
	dist, err := filepath.Abs(filepath.FromSlash(conformanceDist))
	if err != nil {
		return err
	}
	// The tests run with this PATH, so the exiftool that LookPath finds here
	// is the one ncruces runs.
	if err = os.Setenv("PATH", dist+string(os.PathListSeparator)+os.Getenv("PATH")); err != nil {
		return err
	}
	if _, err = exec.LookPath("exiftool"); err != nil {
		if err = installExiftool(dist); err != nil {
			return fmt.Errorf("install ExifTool %s: %w", conformanceExiftool, err)
		}
	}
	return sh.RunV(mg.GoCmd(), "test", "-tags=ncruces", ".")
}

// installExiftool replaces dist with the ExifTool source release and checks
// that its exiftool script reports conformanceExiftool.
func installExiftool(dist string) error {
	if err := os.RemoveAll(dist); err != nil {
		return err
	}
	if err := os.Mkdir(dist, 0o755); err != nil {
		return err
	}
	url := "https://github.com/exiftool/exiftool/archive/refs/tags/" + conformanceExiftool + ".tar.gz"
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	if err = extractTarGz(resp.Body, dist); err != nil {
		return err
	}
	script := filepath.Join(dist, "exiftool")
	out, err := exec.Command(script, "-ver").Output()
	if err != nil {
		return fmt.Errorf("run %s -ver: %w", script, err)
	}
	if got := strings.TrimSpace(string(out)); got != conformanceExiftool {
		return fmt.Errorf("%s -ver reports %s, want %s", script, got, conformanceExiftool)
	}
	return nil
}

// extractTarGz extracts the gzip-compressed tar stream r into dir, without the
// first path component of each entry, as tar --strip-components=1 does.
func extractTarGz(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		_, name, _ := strings.Cut(strings.TrimPrefix(hdr.Name, "./"), "/")
		name = strings.TrimSuffix(name, "/")
		if name == "" {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(name, 0o755)
		case tar.TypeReg:
			err = writeFile(root, name, hdr.FileInfo().Mode().Perm(), tr)
		default:
			// The release holds only directories and regular files, apart
			// from the pax headers that tar.Reader consumes.
			continue
		}
		if err != nil {
			return err
		}
	}
}

// writeFile writes the contents of r to name in root with permissions perm.
func writeFile(root *os.Root, name string, perm os.FileMode, r io.Reader) error {
	if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err = io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ZeroperlUpdate builds zeroperl from source in a rungvx sandbox and refreshes
// internal/zeroperl and embed/perl-core. It takes about an hour. Run
// go run ./internal/cmd/zeroperl-update directly to pass -repo or -ref.
func ZeroperlUpdate() error {
	return sh.RunV(mg.GoCmd(), "run", "./internal/cmd/zeroperl-update")
}

// Lint runs golangci-lint, once with the default build tags and once with the
// ncruces tag.
func Lint() error {
	if err := sh.RunV("golangci-lint", "run", "--max-same-issues", "0", "./..."); err != nil {
		return err
	}
	return sh.RunV("golangci-lint", "run", "--build-tags", "ncruces", "--max-same-issues", "0", "./...")
}

// Format runs gofmt and goimports on the Go files that git tracks, and
// Prettier, through npx, on the rest. .prettierignore lists what Prettier
// skips.
func Format() error {
	out, err := sh.Output("git", "ls-files", "*.go")
	if err != nil {
		return err
	}
	files := strings.Fields(out)
	if err = sh.RunV("gofmt", append([]string{"-w"}, files...)...); err != nil {
		return err
	}
	if err = sh.RunV("goimports", append([]string{"-w"}, files...)...); err != nil {
		return err
	}
	return sh.RunV("npx", "--yes", "prettier", "--write", ".")
}

// Clean removes the coverage files.
func Clean() error {
	for _, name := range []string{"coverage.out", "coverage.html"} {
		if err := sh.Rm(name); err != nil {
			return err
		}
	}
	return nil
}
