package main

import (
	"archive/tar"
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed docker.pl
var dockerShim []byte

//go:embed guest.sh
var guestScript []byte

// sourceFile is a file tracked in the zeroperl checkout.
type sourceFile struct {
	path       string // slash-separated, relative to the checkout
	executable bool
}

// trackedFiles lists the files git tracks in the checkout at dir, submodules
// included. The modes come from git, so they hold on hosts without execute
// bits.
func trackedFiles(ctx context.Context, dir string) ([]sourceFile, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "ls-files", "-s", "-z", "--recurse-submodules").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	return parseLsFiles(out)
}

// parseLsFiles reads the output of git ls-files -s -z.
func parseLsFiles(out []byte) ([]sourceFile, error) {
	var files []sourceFile
	for entry := range bytes.SplitSeq(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		meta, path, ok := strings.Cut(string(entry), "\t")
		mode, _, _ := strings.Cut(meta, " ")
		if !ok {
			return nil, fmt.Errorf("git ls-files: cannot parse %q", entry)
		}
		switch mode {
		case "100644":
			files = append(files, sourceFile{path: path})
		case "100755":
			files = append(files, sourceFile{path: path, executable: true})
		default:
			return nil, fmt.Errorf("git ls-files: %s has unsupported mode %s", path, mode)
		}
	}
	return files, nil
}

// writeSource writes the sandbox input as a tar stream: the checkout at dir
// under zeroperl/, the docker stand-in and the guest script.
func writeSource(w io.Writer, dir string, files []sourceFile) error {
	tw := tar.NewWriter(w)
	for _, f := range files {
		if err := addFile(tw, dir, f); err != nil {
			return err
		}
	}
	for _, e := range []struct {
		name string
		mode int64
		body []byte
	}{
		{"docker", 0o755, dockerShim},
		{"guest.sh", 0o644, guestScript},
	} {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.body))}); err != nil {
			return err
		}
		if _, err := tw.Write(e.body); err != nil {
			return err
		}
	}
	return tw.Close()
}

func addFile(tw *tar.Writer, dir string, f sourceFile) error {
	file, err := os.Open(filepath.Join(dir, filepath.FromSlash(f.path)))
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", f.path)
	}
	mode := int64(0o644)
	if f.executable {
		mode = 0o755
	}
	hdr := &tar.Header{Name: "zeroperl/" + f.path, Mode: mode, Size: info.Size(), ModTime: info.ModTime()}
	if err = tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.Copy(tw, file)
	return err
}
