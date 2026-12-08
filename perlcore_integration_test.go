//go:build integration

package exiftool

import (
	"strings"
	"testing"
)

// TestGuestLoadsCoreModulesFromCompiledInINC checks that the guest loads Perl's
// core modules from guestCoreLibDir through Perl's compiled-in @INC, without
// the @INC entries that exiftoolEvalWrapper adds. constant needs the Unicode
// tables, and POSIX is zeroperl's shim.
func TestGuestLoadsCoreModulesFromCompiledInINC(t *testing.T) {
	script := `
use strict;
use constant ANSWER => 42;
use POSIX ();
use Time::Local ();
for my $m (qw(constant.pm POSIX.pm Time/Local.pm)) {
	print "$m:$INC{$m}\n";
}
print "strftime:" . POSIX::strftime("%Y-%m-%d", 0, 0, 0, 2, 0, 100) . "\n";
print "timegm:" . Time::Local::timegm(0, 0, 0, 2, 0, 2000) . "\n";
`
	out, err := evalTestPerl(script)
	if err != nil {
		t.Fatalf("eval perl: %v", err)
	}

	got := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			t.Fatalf("unexpected output line %q", line)
		}
		got[key] = val
	}

	want := map[string]string{
		"constant.pm":   guestCoreLibDir + "/constant.pm",
		"POSIX.pm":      guestCoreLibDir + "/POSIX.pm",
		"Time/Local.pm": guestCoreLibDir + "/Time/Local.pm",
		"strftime":      "2000-01-02",
		"timegm":        "946771200",
	}
	for key, wantVal := range want {
		if got[key] != wantVal {
			t.Errorf("%s: got %q, want %q", key, got[key], wantVal)
		}
	}
}
