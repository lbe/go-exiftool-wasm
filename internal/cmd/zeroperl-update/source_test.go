package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestParseLsFilesReadsPathsAndExecutableBits(t *testing.T) {
	out := []byte("100644 1111111111111111111111111111111111111111 0\tDockerfile\x00" +
		"100755 2222222222222222222222222222222222222222 0\tbuild.sh\x00" +
		"100644 3333333333333333333333333333333333333333 0\tzeroperl-ts/name with space.ts\x00")
	got, err := parseLsFiles(out)
	if err != nil {
		t.Fatal(err)
	}
	want := []sourceFile{
		{path: "Dockerfile"},
		{path: "build.sh", executable: true},
		{path: "zeroperl-ts/name with space.ts"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("parseLsFiles = %+v, want %+v", got, want)
	}
}

func TestParseLsFilesRejectsSymlinksAndSubmoduleLinks(t *testing.T) {
	for _, mode := range []string{"120000", "160000"} {
		out := []byte(mode + " 1111111111111111111111111111111111111111 0\tentry\x00")
		if _, err := parseLsFiles(out); err == nil {
			t.Errorf("parseLsFiles accepted mode %s", mode)
		}
	}
}

func TestWriteSourcePutsCheckoutUnderZeroperlAndAddsGuestFiles(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"build.sh": "#!/bin/sh\n", "pipeline/a.sh": "a"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		// The checkout's own mode bits must not matter.
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := []sourceFile{{path: "build.sh", executable: true}, {path: "pipeline/a.sh"}}

	var buf bytes.Buffer
	if err := writeSource(&buf, dir, files); err != nil {
		t.Fatal(err)
	}

	type entry struct {
		name string
		mode int64
		body string
	}
	var got []entry
	tr := tar.NewReader(&buf)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, entry{hdr.Name, hdr.Mode, string(b)})
	}
	want := []entry{
		{"zeroperl/build.sh", 0o755, "#!/bin/sh\n"},
		{"zeroperl/pipeline/a.sh", 0o644, "a"},
		{"docker", 0o755, string(dockerShim)},
		{"guest.sh", 0o644, string(guestScript)},
	}
	if !slices.Equal(got, want) {
		t.Errorf("source stream = %+v, want %+v", got, want)
	}
}

func TestWriteSourceFailsForMissingFile(t *testing.T) {
	err := writeSource(io.Discard, t.TempDir(), []sourceFile{{path: "missing.sh"}})
	if err == nil {
		t.Error("writeSource succeeded for a file that does not exist")
	}
}
