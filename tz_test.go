package exiftool

import (
	"errors"
	"slices"
	"testing"
)

func TestTimeZoneEnv(t *testing.T) {
	zone := func() (string, error) { return "zone", nil }
	noZone := func() (string, error) { return "", errors.New("no zone") }
	tests := []struct {
		name       string
		goos       string
		hostEnv    map[string]string
		systemZone func() (string, error)
		want       []envVar
	}{
		{
			name: "linux passes TZ and TZDIR",
			goos: "linux",
			hostEnv: map[string]string{
				"TZ": "America/Chicago", "TZDIR": "/opt/zoneinfo",
			},
			want: []envVar{
				{"ZEROPERL_TZ_RULES", "linux"},
				{"TZ", "America/Chicago"},
				{"TZDIR", "/opt/zoneinfo"},
			},
		},
		{
			name:    "linux without TZ",
			goos:    "linux",
			hostEnv: map[string]string{},
			want:    []envVar{{"ZEROPERL_TZ_RULES", "linux"}},
		},
		{
			name:    "empty TZ is passed",
			goos:    "linux",
			hostEnv: map[string]string{"TZ": ""},
			want:    []envVar{{"ZEROPERL_TZ_RULES", "linux"}, {"TZ", ""}},
		},
		{
			name:    "darwin leaves out TZDIR",
			goos:    "darwin",
			hostEnv: map[string]string{"TZ": "UTC", "TZDIR": "/opt/zoneinfo"},
			want:    []envVar{{"ZEROPERL_TZ_RULES", "darwin"}, {"TZ", "UTC"}},
		},
		{
			name:    "freebsd leaves out TZDIR",
			goos:    "freebsd",
			hostEnv: map[string]string{"TZDIR": "/opt/zoneinfo"},
			want:    []envVar{{"ZEROPERL_TZ_RULES", "freebsd"}},
		},
		{
			name:       "windows passes the system zone",
			goos:       "windows",
			hostEnv:    map[string]string{"TZ": "EST5EDT"},
			systemZone: zone,
			want: []envVar{
				{"ZEROPERL_TZ_RULES", "windows"},
				{"TZ", "EST5EDT"},
				{"ZEROPERL_TZ_WINDOWS", "zone"},
			},
		},
		{
			name:       "windows without a system zone",
			goos:       "windows",
			hostEnv:    map[string]string{},
			systemZone: noZone,
			want:       []envVar{{"ZEROPERL_TZ_RULES", "windows"}},
		},
		{
			name:    "other systems stay on UTC",
			goos:    "openbsd",
			hostEnv: map[string]string{"TZ": "America/Chicago"},
			want:    nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lookupEnv := func(key string) (string, bool) {
				v, ok := tt.hostEnv[key]
				return v, ok
			}
			systemZone := tt.systemZone
			if systemZone == nil {
				systemZone = func() (string, error) {
					t.Fatal("systemZone called outside Windows")
					return "", nil
				}
			}
			got := timeZoneEnv(tt.goos, lookupEnv, systemZone)
			if !slices.Equal(got, tt.want) {
				t.Errorf("timeZoneEnv(%q) = %v, want %v", tt.goos, got, tt.want)
			}
		})
	}
}

func TestWindowsTimeZoneZeroperlValue(t *testing.T) {
	tests := []struct {
		name string
		zone windowsTimeZone
		want string
	}{
		{
			name: "US Central with DST",
			zone: windowsTimeZone{
				Bias:         360,
				StandardName: "Central Standard Time",
				StandardDate: windowsSystemTime{Month: 11, DayOfWeek: 0, Day: 1, Hour: 2},
				StandardBias: 0,
				DaylightName: "Central Daylight Time",
				DaylightDate: windowsSystemTime{Month: 3, DayOfWeek: 0, Day: 2, Hour: 2},
				DaylightBias: -60,
			},
			want: "360;Central Standard Time;0;0,11,0,1,2,0,0;Central Daylight Time;-60;0,3,0,2,2,0,0",
		},
		{
			name: "China without DST",
			zone: windowsTimeZone{
				Bias:         -480,
				StandardName: "China Standard Time",
				DaylightName: "China Daylight Time",
			},
			want: "-480;China Standard Time;0;0,0,0,0,0,0,0;China Daylight Time;0;0,0,0,0,0,0,0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.zone.zeroperlValue(); got != tt.want {
				t.Errorf("zeroperlValue() = %q, want %q", got, tt.want)
			}
		})
	}
}
