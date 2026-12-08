package main

import (
	"archive/tar"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type tarEntry struct {
	name     string
	typeflag byte
	body     string
}

func tarStream(t *testing.T, entries ...tarEntry) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typeflag, Mode: 0o644, Size: int64(len(e.body))}
		switch e.typeflag {
		case tar.TypeDir:
			hdr.Mode, hdr.Size = 0o755, 0
		case tar.TypeSymlink:
			hdr.Linkname, hdr.Size = e.body, 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if hdr.Size > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func moduleEntries() []tarEntry {
	return []tarEntry{
		{name: "zeroperl.wasm", typeflag: tar.TypeReg, body: "wasm"},
		{name: "LICENSE", typeflag: tar.TypeReg, body: "license"},
		{name: "THIRD_PARTY_NOTICES.md", typeflag: tar.TypeReg, body: "notices"},
	}
}

func treeFiles(t *testing.T, dir string) []string {
	t.Helper()
	var got []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			rel += "/"
		}
		got = append(got, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestExtractOutputKeepsModuleFilesAndFiltersCoreModules(t *testing.T) {
	core := "perl-wasi-prefix/lib/" + perlVersion + "/"
	entries := append(moduleEntries(),
		tarEntry{name: "perl-wasi-prefix/", typeflag: tar.TypeDir},
		tarEntry{name: core, typeflag: tar.TypeDir},
		tarEntry{name: core + "strict.pm", typeflag: tar.TypeReg, body: "strict"},
		tarEntry{name: core + "t/", typeflag: tar.TypeDir},
		tarEntry{name: core + "t/basic.t", typeflag: tar.TypeReg, body: "test"},
		tarEntry{name: core + "perl5db/t/taint", typeflag: tar.TypeReg, body: "fixture"},
		tarEntry{name: core + "version/t/coretests.pm", typeflag: tar.TypeReg, body: "helper"},
		tarEntry{name: core + "Test/More.pm", typeflag: tar.TypeReg, body: "more"},
		tarEntry{name: core + "unicore/lib/Nt/De.pl", typeflag: tar.TypeReg, body: "table"},
		tarEntry{name: core + "wasm32-wasi/Config.pm", typeflag: tar.TypeReg, body: "config"},
		tarEntry{name: core + "wasm32-wasi/Image/ExifTool.pm", typeflag: tar.TypeReg, body: "exiftool"},
		tarEntry{name: core + "wasm32-wasi/File/RandomAccess.pm", typeflag: tar.TypeReg, body: "ra"},
	)
	dir := t.TempDir()
	if err := extractOutput(tarStream(t, entries...), dir); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"LICENSE", "THIRD_PARTY_NOTICES.md", "core/", "core/Test/", "core/Test/More.pm",
		"core/strict.pm", "core/unicore/", "core/unicore/lib/", "core/unicore/lib/Nt/",
		"core/unicore/lib/Nt/De.pl", "core/wasm32-wasi/", "core/wasm32-wasi/Config.pm",
		"zeroperl.wasm",
	}
	if got := treeFiles(t, dir); !slices.Equal(got, want) {
		t.Errorf("extracted tree = %q, want %q", got, want)
	}
	b, err := os.ReadFile(filepath.Join(dir, "core", "strict.pm"))
	if err != nil || string(b) != "strict" {
		t.Errorf("core/strict.pm = %q, %v; want %q", b, err, "strict")
	}
}

func TestExtractOutputRejectsUnexpectedEntries(t *testing.T) {
	core := "perl-wasi-prefix/lib/" + perlVersion + "/"
	for name, entry := range map[string]tarEntry{
		"unknown file":    {name: "config.h", typeflag: tar.TypeReg, body: "x"},
		"other version":   {name: "perl-wasi-prefix/lib/5.42.2/strict.pm", typeflag: tar.TypeReg, body: "x"},
		"escaping path":   {name: core + "../../../../escape.pm", typeflag: tar.TypeReg, body: "x"},
		"symbolic link":   {name: core + "link.pm", typeflag: tar.TypeSymlink, body: "strict.pm"},
		"duplicate entry": {name: "LICENSE", typeflag: tar.TypeReg, body: "again"},
	} {
		t.Run(name, func(t *testing.T) {
			entries := append(moduleEntries(),
				tarEntry{name: core + "strict.pm", typeflag: tar.TypeReg, body: "strict"}, entry)
			if err := extractOutput(tarStream(t, entries...), t.TempDir()); err == nil {
				t.Errorf("extractOutput accepted %s", entry.name)
			}
		})
	}
}

func TestExtractOutputRequiresModuleFilesAndCoreModules(t *testing.T) {
	core := tarEntry{name: "perl-wasi-prefix/lib/" + perlVersion + "/strict.pm", typeflag: tar.TypeReg, body: "s"}
	all := append(moduleEntries(), core)
	for i, missing := range all {
		t.Run(missing.name, func(t *testing.T) {
			entries := slices.Delete(slices.Clone(all), i, i+1)
			if err := extractOutput(tarStream(t, entries...), t.TempDir()); err == nil {
				t.Errorf("extractOutput succeeded without %s", missing.name)
			}
		})
	}
}
