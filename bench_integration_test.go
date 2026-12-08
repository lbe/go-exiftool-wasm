//go:build integration

package exiftool

import (
	"bytes"
	"os"
	"testing"
)

// ---------------------------------------------------------------------------
// Category 1: cold start (full lifecycle inside the b.N loop)
// ---------------------------------------------------------------------------

// BenchmarkCommand_Version measures one Command call from start to finish:
// module setup, Perl start-up, the -ver command and teardown.
func BenchmarkCommand_Version(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Command(nil, "-ver"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkNewServer measures NewServer followed by Shutdown.
func BenchmarkNewServer(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e, err := NewServer()
		if err != nil {
			b.Fatal(err)
		}
		if err := e.Shutdown(); err != nil {
			b.Fatal(err)
		}
	}
}

// ---------------------------------------------------------------------------
// Category 2: warm server (one server for all iterations)
// ---------------------------------------------------------------------------

// BenchmarkServerCommand_Version measures a warm-server version query.
func BenchmarkServerCommand_Version(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-ver"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_ReadTags reads specific tags from a small JPEG.
func BenchmarkServerCommand_ReadTags(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-Artist", "-Copyright", "testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_AllTags dumps all tags from a small JPEG.
func BenchmarkServerCommand_AllTags(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_JSON dumps all tags as JSON from a small JPEG.
func BenchmarkServerCommand_JSON(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-json", "testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_MultipleFiles reads tags from two files in one call.
func BenchmarkServerCommand_MultipleFiles(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-FileName", "-Artist", "testdata/sample.jpg", "testdata/sample_gps.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// ---------------------------------------------------------------------------
// Category 3: one-shot file reads (full lifecycle inside the b.N loop)
// ---------------------------------------------------------------------------

// BenchmarkCommand_ReadTags reads specific tags with a one-shot Command.
func BenchmarkCommand_ReadTags(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Command(nil, "-Artist", "-Copyright", "testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCommand_AllTags dumps all tags with a one-shot Command.
func BenchmarkCommand_AllTags(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Command(nil, "testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCommand_JSON dumps all tags as JSON with a one-shot Command.
func BenchmarkCommand_JSON(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Command(nil, "-json", "testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// ---------------------------------------------------------------------------
// Category 4: image bytes on stdin
// ---------------------------------------------------------------------------

// BenchmarkCommand_StdinImage sends image bytes on stdin and reads them as JSON.
func BenchmarkCommand_StdinImage(b *testing.B) {
	imgBytes, err := os.ReadFile("testdata/sample.jpg")
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Command(bytes.NewReader(imgBytes), "-json", "-"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCommand_StdinImage_Tags sends image bytes on stdin and reads two tags.
func BenchmarkCommand_StdinImage_Tags(b *testing.B) {
	imgBytes, err := os.ReadFile("testdata/sample.jpg")
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Command(bytes.NewReader(imgBytes), "-Artist", "-Copyright", "-"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServer_TempFileImage measures the temp-file workaround for
// in-memory images with a persistent server.
func BenchmarkServer_TempFileImage(b *testing.B) {
	imgBytes, err := os.ReadFile("testdata/sample.jpg")
	if err != nil {
		b.Fatal(err)
	}

	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tmp, err := os.CreateTemp("", "bench-*.jpg")
		if err != nil {
			b.Fatal(err)
		}
		if _, err := tmp.Write(imgBytes); err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			b.Fatal(err)
		}
		tmp.Close()

		if _, err := e.Command("-json", tmp.Name()); err != nil {
			os.Remove(tmp.Name())
			b.Fatal(err)
		}
		os.Remove(tmp.Name())
	}
}

// ---------------------------------------------------------------------------
// Category 5: throughput comparison
// ---------------------------------------------------------------------------

// BenchmarkCommand_SequentialVersion runs N cold-start version queries.
func BenchmarkCommand_SequentialVersion(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Command(nil, "-ver"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServer_SequentialVersion runs N warm-server version queries.
func BenchmarkServer_SequentialVersion(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-ver"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCommand_SequentialRead runs N cold-start tag reads.
func BenchmarkCommand_SequentialRead(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Command(nil, "-Artist", "testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServer_SequentialRead runs N warm-server tag reads.
func BenchmarkServer_SequentialRead(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-Artist", "testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// ---------------------------------------------------------------------------
// Category 6: file size and type (warm server)
// ---------------------------------------------------------------------------

// BenchmarkServerCommand_SmallJPG reads a 203-byte JPEG with a warm server.
func BenchmarkServerCommand_SmallJPG(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-json", "testdata/base.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_MediumJPG reads a 3.6 KB JPEG with a warm server.
func BenchmarkServerCommand_MediumJPG(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-json", "testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_LargeJPG reads a 139 KB JPEG with a warm server.
func BenchmarkServerCommand_LargeJPG(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-json", "testdata/test.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_PNG reads a 285-byte PNG with a warm server.
func BenchmarkServerCommand_PNG(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-json", "testdata/sample.png"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_TIFF reads a 60 KB TIFF with a warm server.
func BenchmarkServerCommand_TIFF(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("-json", "testdata/sample.tiff"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_MediumJPG_AllTags prints all tags of a 3.6 KB JPEG as
// text with a warm server.
func BenchmarkServerCommand_MediumJPG_AllTags(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("testdata/sample.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_LargeJPG_AllTags prints all tags of a 139 KB JPEG as
// text with a warm server.
func BenchmarkServerCommand_LargeJPG_AllTags(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("testdata/test.jpg"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_PNG_AllTags prints all tags of a 285-byte PNG as text
// with a warm server.
func BenchmarkServerCommand_PNG_AllTags(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("testdata/sample.png"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkServerCommand_TIFF_AllTags prints all tags of a 60 KB TIFF as text
// with a warm server.
func BenchmarkServerCommand_TIFF_AllTags(b *testing.B) {
	e, err := NewServer()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Shutdown()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Command("testdata/sample.tiff"); err != nil {
			b.Fatal(err)
		}
	}
}
