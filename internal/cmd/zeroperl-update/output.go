package main

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
)

// coreDir is where extractOutput puts the core modules.
const coreDir = "core"

// extractOutput reads the build output tar stream into dir: the module files
// at the top and Perl's core modules under core/. The .t files and t/
// directories are Perl's own tests and their fixtures. Nothing loads them at
// run time. dist.pl installs ExifTool, so its files in the zeroperl build are
// left out. Directories are made only for the files kept, so none is left
// empty.
func extractOutput(r io.Reader, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	corePrefix := "perl-wasi-prefix/lib/" + perlVersion + "/"
	seen := map[string]bool{}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read build output: %w", err)
		}
		name := strings.TrimPrefix(hdr.Name, "./")
		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return fmt.Errorf("build output: %s is not a regular file or directory", name)
		}

		var target string
		switch {
		case slices.Contains(moduleFiles, name):
			target = name
			seen[name] = true
		case strings.HasPrefix(name, corePrefix):
			rel := strings.TrimPrefix(name, corePrefix)
			if !keepCoreFile(rel) {
				continue
			}
			target = path.Join(coreDir, rel)
			seen[coreDir] = true
		default:
			return fmt.Errorf("build output: unexpected file %s", name)
		}
		if err := writeEntry(root, target, hdr.FileInfo().Mode().Perm(), tr); err != nil {
			return err
		}
	}
	for _, name := range slices.Concat(moduleFiles, []string{coreDir}) {
		if !seen[name] {
			return fmt.Errorf("build output: missing %s", name)
		}
	}
	return nil
}

// keepCoreFile reports whether the core module file at rel, relative to the
// versioned library directory, goes into embed/perl-core.
func keepCoreFile(rel string) bool {
	return !strings.HasSuffix(rel, ".t") &&
		!strings.HasPrefix(rel, "t/") && !strings.Contains(rel, "/t/") &&
		!strings.HasPrefix(rel, "wasm32-wasi/Image/") &&
		rel != "wasm32-wasi/File/RandomAccess.pm"
}

func writeEntry(root *os.Root, name string, perm os.FileMode, r io.Reader) error {
	if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
