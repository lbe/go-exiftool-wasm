//go:build integration

package exiftool

import (
	"bytes"
	"io"
	"io/fs"
	"strings"
	"testing"

	"github.com/lbe/cfsread"
)

// zstdMagic and lz4Magic start a Zstandard frame and an LZ4 frame.
var (
	zstdMagic = []byte{0x28, 0xB5, 0x2F, 0xFD}
	lz4Magic  = []byte{0x04, 0x22, 0x4D, 0x18}
)

// TestCachedFSIntegration reads the embedded core Carp.pm through a cachedFS
// over perlFSRoot. It checks that the file is stored Zstandard-compressed, that
// it decompresses to Perl source with a "package Carp" line, and that a second
// read is a cache hit.
func TestCachedFSIntegration(t *testing.T) {
	subFS, err := fs.Sub(perlFSRoot, "embed")
	if err != nil {
		t.Fatalf("fs.Sub failed: %v", err)
	}

	carpPath := "perl-core/" + perlVersion + "/Carp.pm"

	raw, err := fs.ReadFile(subFS, carpPath)
	if err != nil {
		t.Fatalf("read %s: %v", carpPath, err)
	}
	if !bytes.HasPrefix(raw, zstdMagic) {
		t.Fatalf("embedded %s is not Zstandard-compressed", carpPath)
	}

	tm := &testMetrics{}
	cfs := newCachedFS("test-integration", subFS, cfsread.Options{
		MaxEntries: 100,
		Metrics:    tm,
	})
	defer cfs.Close()

	f1, err := cfs.Open(carpPath)
	if err != nil {
		t.Fatalf("First Open failed: %v", err)
	}

	data1, err := io.ReadAll(f1)
	f1.Close()
	if err != nil {
		t.Fatalf("First ReadAll failed: %v", err)
	}

	// The file starts with zeroperl's notice header, so the package line is
	// not first.
	if !strings.Contains(string(data1), "\npackage Carp;") {
		t.Errorf("decompressed %s has no package Carp line", carpPath)
	}

	if tm.misses.Load() != 1 {
		t.Errorf("after first read: misses = %d, want 1", tm.misses.Load())
	}
	if tm.hits.Load() != 0 {
		t.Errorf("after first read: hits = %d, want 0", tm.hits.Load())
	}

	f2, err := cfs.Open(carpPath)
	if err != nil {
		t.Fatalf("Second Open failed: %v", err)
	}

	data2, err := io.ReadAll(f2)
	f2.Close()
	if err != nil {
		t.Fatalf("Second ReadAll failed: %v", err)
	}

	if tm.misses.Load() != 1 {
		t.Errorf("after second read: misses = %d, want 1", tm.misses.Load())
	}
	if tm.hits.Load() != 1 {
		t.Errorf("after second read: hits = %d, want 1", tm.hits.Load())
	}

	if string(data1) != string(data2) {
		t.Errorf("data mismatch between first and second read")
	}
}

// TestEmbeddedFilesReadAsPlainContent reads every embedded file through perlFS
// and checks that none still starts with a Zstandard or LZ4 frame. A file
// compressed with a codec that perlFS does not decode, or compressed twice,
// would reach Perl as compressed bytes.
func TestEmbeddedFilesReadAsPlainContent(t *testing.T) {
	fsys := perlFS()
	var n int
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		if bytes.HasPrefix(data, zstdMagic) || bytes.HasPrefix(data, lz4Magic) {
			t.Errorf("%s reads as compressed data", name)
		}
		n++
		return nil
	})
	if err != nil {
		t.Fatalf("walk perlFS: %v", err)
	}
	if n == 0 {
		t.Fatal("perlFS has no files")
	}
}
