//go:build e2e

package exiftool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestServerReportsDatesInHostTZ checks that a Server started under a TZ
// reports FileModifyDate in that zone through stay_open.
func TestServerReportsDatesInHostTZ(t *testing.T) {
	t.Setenv("TZ", "CST6CDT")

	data, err := os.ReadFile("testdata/test.jpg")
	if err != nil {
		t.Fatalf("read test.jpg: %v", err)
	}
	dir, err := os.MkdirTemp(".", "tz_e2e_*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "test.jpg")
	if err = os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	// 2024-01-15 12:00:00 UTC, standard time in US Central.
	mtime := time.Unix(1705320000, 0)
	if err = os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	e, err := NewServer()
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { e.Close() })

	out, err := e.Command("-s3", "-FileModifyDate", path)
	if err != nil {
		t.Fatalf("Command: %v\noutput: %s", err, out)
	}
	if got, want := strings.TrimSpace(string(out)), "2024:01:15 06:00:00-06:00"; got != want {
		t.Errorf("FileModifyDate = %q, want %q", got, want)
	}
}
