//go:build integration

package exiftool

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// winterUnix and summerUnix are 2024-01-15 and 2024-07-15, 12:00:00 UTC. They
// fall outside and inside US daylight saving time.
const (
	winterUnix = 1705320000
	summerUnix = 1721044800
)

// guestLocalTimes returns the guest's POSIX::strftime of localtime for each of
// times, formatted with format.
func guestLocalTimes(t *testing.T, format string, times ...int64) []string {
	t.Helper()
	var script strings.Builder
	script.WriteString("use POSIX ();\n")
	for _, u := range times {
		script.WriteString(`print POSIX::strftime(` + perlQuote(format) + `, localtime(` + strconv.FormatInt(u, 10) + `)), "\n";` + "\n")
	}
	out, err := evalTestPerl(script.String())
	if err != nil {
		t.Fatalf("eval perl: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
}

// localTime is the expected guest local time of one instant: the date and
// time, the numeric UTC offset and the zone name.
type localTime struct {
	when, offset, zone string
}

// strftime returns what the guest's strftime "%Y-%m-%d %H:%M:%S %z %Z" prints
// for l on goos. Native Perl 5.16.3 on Windows links msvcrt, whose %z prints
// the zone name instead of the offset, and zeroperl's Windows rules do the
// same.
func (l localTime) strftime(goos string) string {
	z := l.offset
	if goos == "windows" {
		z = l.zone
	}
	return l.when + " " + z + " " + l.zone
}

// TestGuestLocalTimeFollowsTZ checks that localtime, strftime's %z and %Z, and
// POSIX in the guest follow the host's TZ. CST6CDT and UTC mean the same on every
// OS. A zone name such as America/Chicago reads the host's zone files, which
// the Windows C runtime does not have.
func TestGuestLocalTimeFollowsTZ(t *testing.T) {
	tests := []struct {
		tz             string
		unixOnly       bool
		winter, summer localTime
	}{
		{
			tz:     "CST6CDT",
			winter: localTime{"2024-01-15 06:00:00", "-0600", "CST"},
			summer: localTime{"2024-07-15 07:00:00", "-0500", "CDT"},
		},
		{
			tz:     "UTC",
			winter: localTime{"2024-01-15 12:00:00", "+0000", "UTC"},
			summer: localTime{"2024-07-15 12:00:00", "+0000", "UTC"},
		},
		{
			tz:       "America/Chicago",
			unixOnly: true,
			winter:   localTime{"2024-01-15 06:00:00", "-0600", "CST"},
			summer:   localTime{"2024-07-15 07:00:00", "-0500", "CDT"},
		},
		{
			tz:       "Asia/Kolkata",
			unixOnly: true,
			winter:   localTime{"2024-01-15 17:30:00", "+0530", "IST"},
			summer:   localTime{"2024-07-15 17:30:00", "+0530", "IST"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.tz, func(t *testing.T) {
			if tt.unixOnly && runtime.GOOS == "windows" {
				t.Skip("the Windows C runtime reads no zone files")
			}
			t.Setenv("TZ", tt.tz)
			got := guestLocalTimes(t, "%Y-%m-%d %H:%M:%S %z %Z", winterUnix, summerUnix)
			want := []string{tt.winter.strftime(runtime.GOOS), tt.summer.strftime(runtime.GOOS)}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("TZ=%s: got %q, want %q", tt.tz, got, want)
			}
		})
	}
}

// TestGuestLocalTimeFollowsHostZoneWithoutTZ checks that with TZ unset the guest
// uses the host's system zone: /etc/localtime on Linux, macOS and FreeBSD, and
// GetTimeZoneInformation on Windows. Go's time.Local reads the same source. On
// Windows %z prints the zone name, as msvcrt does, so the test compares the
// local time without it.
func TestGuestLocalTimeFollowsHostZoneWithoutTZ(t *testing.T) {
	if tz, ok := os.LookupEnv("TZ"); ok {
		t.Skipf("TZ=%q is set; time.Local does not show the system zone", tz)
	}
	format, goFormat := "%Y-%m-%d %H:%M:%S %z", "2006-01-02 15:04:05 -0700"
	if runtime.GOOS == "windows" {
		format, goFormat = "%Y-%m-%d %H:%M:%S", "2006-01-02 15:04:05"
	}
	got := guestLocalTimes(t, format, winterUnix, summerUnix)
	want := []string{
		time.Unix(winterUnix, 0).In(time.Local).Format(goFormat),
		time.Unix(summerUnix, 0).In(time.Local).Format(goFormat),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q, want %q (time.Local is %s)", got, want, time.Local)
	}
}

// tzTestFile copies testdata/test.jpg into a temporary directory under the
// working directory and sets its modification time to mtime.
func tzTestFile(t *testing.T, mtime int64) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", "tz_test_*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	data, err := os.ReadFile("testdata/test.jpg")
	if err != nil {
		t.Fatalf("read test.jpg: %v", err)
	}
	path := filepath.Join(dir, "test.jpg")
	if err = os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	ts := time.Unix(mtime, 0)
	if err = os.Chtimes(path, ts, ts); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	return path
}

// TestCommandFileModifyDateFollowsTZ checks that ExifTool reads FileModifyDate
// in the host's TZ, and in the zone of the TimeZone API option when it is set.
func TestCommandFileModifyDateFollowsTZ(t *testing.T) {
	t.Setenv("TZ", "CST6CDT")
	path := tzTestFile(t, summerUnix)

	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "TZ", args: []string{"-s3", "-FileModifyDate", path}, want: "2024:07:15 07:00:00-05:00"},
		{name: "TimeZone option", args: []string{"-api", "TimeZone=EST5EDT", "-s3", "-FileModifyDate", path}, want: "2024:07:15 08:00:00-04:00"},
		{name: "date format", args: []string{"-d", "%H:%M %z %Z", "-s3", "-FileModifyDate", path}, want: "07:00 -0500 CDT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := Command(nil, tt.args...)
			if err != nil {
				t.Fatalf("Command: %v\noutput: %s", err, out)
			}
			if got := strings.TrimSpace(string(out)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// TestCommandWritesFileModifyDateInTZ checks that ExifTool reads a written
// FileModifyDate without an offset as local time in the host's TZ.
func TestCommandWritesFileModifyDateInTZ(t *testing.T) {
	t.Setenv("TZ", "CST6CDT")
	path := tzTestFile(t, summerUnix)

	out, err := Command(nil, "-FileModifyDate=2024:01:15 06:00:00", path)
	if err != nil {
		t.Fatalf("Command: %v\noutput: %s", err, out)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if got := fi.ModTime().Unix(); got != winterUnix {
		t.Errorf("mtime = %s, want %s", fi.ModTime().UTC(), time.Unix(winterUnix, 0).UTC())
	}
}
