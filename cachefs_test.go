package exiftool

import (
	"errors"
	"io"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/klauspost/compress/zstd"
	"github.com/lbe/cfsread"
)

// TestNewCachedFS_PlainFile checks that cachedFS returns an uncompressed file
// unchanged.
func TestNewCachedFS_PlainFile(t *testing.T) {
	mapFS := fstest.MapFS{
		"hello.txt": &fstest.MapFile{
			Data: []byte("hello world"),
		},
	}

	cfs := newCachedFS("test-plain", mapFS, cfsread.Options{MaxEntries: 10})
	defer cfs.Close()

	f, err := cfs.Open("hello.txt")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("ReadAll failed: %v", err)
	}

	expected := "hello world"
	if string(data) != expected {
		t.Errorf("got %q, want %q", string(data), expected)
	}
}

// TestNewCachedFS_ZstdFile checks that cachedFS decompresses a Zstandard file.
// The test compresses its fixture in memory.
func TestNewCachedFS_ZstdFile(t *testing.T) {
	content := []byte("package Carp\n")
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatalf("create encoder: %v", err)
	}
	compressed := encoder.EncodeAll(content, nil)
	if err = encoder.Close(); err != nil {
		t.Fatalf("close encoder: %v", err)
	}

	mapFS := fstest.MapFS{
		"Carp.pm": &fstest.MapFile{Data: compressed},
	}

	cfs := newCachedFS("test-zstd", mapFS, cfsread.Options{MaxEntries: 10})
	defer cfs.Close()

	f, err := cfs.Open("Carp.pm")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("ReadAll failed: %v", err)
	}

	expected := "package Carp"
	if len(data) < len(expected) {
		t.Fatalf("file too short: got %d bytes", len(data))
	}
	if got := string(data[:len(expected)]); got != expected {
		t.Errorf("got %q, want prefix %q", got, expected)
	}
}

// TestNewCachedFS_CacheHit checks, through testMetrics, that the first Open of
// a file is a cache miss, the second is a cache hit, and both return the same
// data.
func TestNewCachedFS_CacheHit(t *testing.T) {
	mapFS := fstest.MapFS{
		"cache.txt": &fstest.MapFile{
			Data: []byte("cached content"),
		},
	}

	tm := &testMetrics{}

	cfs := newCachedFS("test-cache", mapFS, cfsread.Options{
		MaxEntries: 10,
		Metrics:    tm,
	})
	defer cfs.Close()

	f1, err := cfs.Open("cache.txt")
	if err != nil {
		t.Fatalf("First Open failed: %v", err)
	}
	data1, err := io.ReadAll(f1)
	f1.Close()
	if err != nil {
		t.Fatalf("First ReadAll failed: %v", err)
	}

	if tm.misses.Load() != 1 {
		t.Errorf("after first read: misses = %d, want 1", tm.misses.Load())
	}
	if tm.hits.Load() != 0 {
		t.Errorf("after first read: hits = %d, want 0", tm.hits.Load())
	}

	f2, err := cfs.Open("cache.txt")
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
		t.Errorf("data mismatch: first=%q, second=%q", data1, data2)
	}
}

// TestNewCachedFS_DirectoryOpen checks that Open of a directory returns an
// fs.ReadDirFile that lists its entries. cachedFS opens directories in the
// underlying FS, without the cfsread cache.
func TestNewCachedFS_DirectoryOpen(t *testing.T) {
	mapFS := fstest.MapFS{
		"subdir/file.txt": &fstest.MapFile{
			Data: []byte("content"),
		},
	}

	cfs := newCachedFS("test-dir", mapFS, cfsread.Options{MaxEntries: 10})
	defer cfs.Close()

	f, err := cfs.Open("subdir")
	if err != nil {
		t.Fatalf("Open directory failed: %v", err)
	}
	defer f.Close()

	dirFile, ok := f.(fs.ReadDirFile)
	if !ok {
		t.Fatalf("directory file does not implement fs.ReadDirFile")
	}

	entries, err := dirFile.ReadDir(-1)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}

	found := false
	for _, entry := range entries {
		if entry.Name() == "file.txt" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("file.txt not found in directory listing")
	}
}

// TestNewCachedFS_FileNotFound checks that Open of a missing file returns an
// error that matches fs.ErrNotExist.
func TestNewCachedFS_FileNotFound(t *testing.T) {
	mapFS := fstest.MapFS{}

	cfs := newCachedFS("test-notfound", mapFS, cfsread.Options{MaxEntries: 10})
	defer cfs.Close()

	_, err := cfs.Open("nonexistent.txt")
	if err == nil {
		t.Fatal("Open should have failed for nonexistent file")
	}

	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got error %v, want fs.ErrNotExist", err)
	}
}

// TestNewCachedFS_Stat checks the FileInfo of a file opened through cachedFS:
// its base name, size, mode, IsDir and Sys.
func TestNewCachedFS_Stat(t *testing.T) {
	content := "stat test"
	mode := fs.FileMode(0o640)
	mapFS := fstest.MapFS{
		"stat.txt": &fstest.MapFile{
			Data: []byte(content),
			Mode: mode,
		},
	}

	cfs := newCachedFS("test-stat", mapFS, cfsread.Options{MaxEntries: 10})
	defer cfs.Close()

	f, err := cfs.Open("stat.txt")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}

	if info.Name() != "stat.txt" {
		t.Errorf("Name() = %q, want %q", info.Name(), "stat.txt")
	}
	if info.Size() != int64(len(content)) {
		t.Errorf("Size() = %d, want %d", info.Size(), len(content))
	}
	if info.IsDir() {
		t.Error("IsDir() = true, want false")
	}
	if info.Mode() != mode {
		t.Errorf("Mode() = %v, want %v", info.Mode(), mode)
	}
	if info.Sys() != nil {
		t.Errorf("Sys() = %v, want nil", info.Sys())
	}
}

// TestNewCachedFS_ClosePreventsOpen checks that Open of a file or a directory
// fails with fs.ErrClosed after Close.
func TestNewCachedFS_ClosePreventsOpen(t *testing.T) {
	mapFS := fstest.MapFS{
		"file.txt":        &fstest.MapFile{Data: []byte("x")},
		"subdir/file.txt": &fstest.MapFile{Data: []byte("x")},
	}

	cfs := newCachedFS("test-close", mapFS, cfsread.Options{MaxEntries: 10})
	if err := cfs.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	for _, name := range []string{"file.txt", "subdir"} {
		_, err := cfs.Open(name)
		if !errors.Is(err, fs.ErrClosed) {
			t.Errorf("Open(%q) error = %v, want fs.ErrClosed", name, err)
		}
	}
}

// TestCachedFSDoubleClose checks that a second Close returns nil.
func TestCachedFSDoubleClose(t *testing.T) {
	mapFS := fstest.MapFS{
		"x.txt": &fstest.MapFile{Data: []byte("x")},
	}
	cfs := newCachedFS("test-double-close", mapFS, cfsread.Options{MaxEntries: 10})

	if err := cfs.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if err := cfs.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}
