//go:build windows

package exiftool

import "golang.org/x/sys/windows"

// systemTimeZone returns the Windows system time zone in the format of
// ZEROPERL_TZ_WINDOWS.
func systemTimeZone() (string, error) {
	var tzi windows.Timezoneinformation
	if _, err := windows.GetTimeZoneInformation(&tzi); err != nil {
		return "", err
	}
	date := func(s windows.Systemtime) windowsSystemTime {
		return windowsSystemTime{
			Year: s.Year, Month: s.Month, DayOfWeek: s.DayOfWeek, Day: s.Day,
			Hour: s.Hour, Minute: s.Minute, Second: s.Second,
		}
	}
	return windowsTimeZone{
		Bias:         tzi.Bias,
		StandardName: windows.UTF16ToString(tzi.StandardName[:]),
		StandardDate: date(tzi.StandardDate),
		StandardBias: tzi.StandardBias,
		DaylightName: windows.UTF16ToString(tzi.DaylightName[:]),
		DaylightDate: date(tzi.DaylightDate),
		DaylightBias: tzi.DaylightBias,
	}.zeroperlValue(), nil
}
