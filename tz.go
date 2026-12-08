package exiftool

import (
	"fmt"
	"strconv"
	"strings"
)

// tzRules maps a GOOS to the zeroperl time zone rules that reproduce the C
// library of native Perl on that system. zeroperl keeps the guest on UTC for a
// GOOS that is not listed.
var tzRules = map[string]string{
	"linux":   "linux",
	"darwin":  "darwin",
	"freebsd": "freebsd",
	"windows": "windows",
}

// envVar is one variable of the guest environment.
type envVar struct {
	key, value string
}

// timeZoneEnv returns the guest environment that makes local time in the guest
// follow the rules of native Perl on goos:
//   - ZEROPERL_TZ_RULES selects the rules of goos
//   - TZ, if lookupEnv finds it, even when empty
//   - TZDIR on Linux, if lookupEnv finds it, because only glibc reads it
//   - ZEROPERL_TZ_WINDOWS on Windows, from systemZone; the guest uses it when TZ
//     is unset or empty
//
// It returns nil for a goos without rules. Without ZEROPERL_TZ_WINDOWS, which
// is left out if systemZone fails, the guest falls back to the C runtime's
// default, Pacific time, as native Perl does when GetTimeZoneInformation fails.
func timeZoneEnv(goos string, lookupEnv func(string) (string, bool), systemZone func() (string, error)) []envVar {
	rules, ok := tzRules[goos]
	if !ok {
		return nil
	}
	env := []envVar{{"ZEROPERL_TZ_RULES", rules}}
	if tz, ok := lookupEnv("TZ"); ok {
		env = append(env, envVar{"TZ", tz})
	}
	if goos == "linux" {
		if dir, ok := lookupEnv("TZDIR"); ok {
			env = append(env, envVar{"TZDIR", dir})
		}
	}
	if goos == "windows" {
		if zone, err := systemZone(); err == nil {
			env = append(env, envVar{"ZEROPERL_TZ_WINDOWS", zone})
		}
	}
	return env
}

// windowsSystemTime holds the fields of a Windows SYSTEMTIME that a time zone
// transition date uses.
type windowsSystemTime struct {
	Year, Month, DayOfWeek, Day, Hour, Minute, Second uint16
}

// windowsTimeZone holds the fields of a Windows TIME_ZONE_INFORMATION, with the
// names as Go strings.
type windowsTimeZone struct {
	Bias         int32
	StandardName string
	StandardDate windowsSystemTime
	StandardBias int32
	DaylightName string
	DaylightDate windowsSystemTime
	DaylightBias int32
}

// zeroperlValue returns z in the format of ZEROPERL_TZ_WINDOWS:
//
//	Bias;StandardName;StandardBias;StandardDate;DaylightName;DaylightBias;DaylightDate
//
// with each date as Year,Month,DayOfWeek,Day,Hour,Minute,Second.
func (z windowsTimeZone) zeroperlValue() string {
	return strings.Join([]string{
		strconv.Itoa(int(z.Bias)),
		z.StandardName,
		strconv.Itoa(int(z.StandardBias)),
		z.StandardDate.zeroperlValue(),
		z.DaylightName,
		strconv.Itoa(int(z.DaylightBias)),
		z.DaylightDate.zeroperlValue(),
	}, ";")
}

// zeroperlValue returns t as Year,Month,DayOfWeek,Day,Hour,Minute,Second.
func (t windowsSystemTime) zeroperlValue() string {
	return fmt.Sprintf("%d,%d,%d,%d,%d,%d,%d", t.Year, t.Month, t.DayOfWeek, t.Day, t.Hour, t.Minute, t.Second)
}
