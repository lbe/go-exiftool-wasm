//go:build !windows

package exiftool

import "errors"

// systemTimeZone fails outside Windows, where the guest reads the host's zone
// files instead.
func systemTimeZone() (string, error) {
	return "", errors.New("exiftool: no Windows system time zone on this OS")
}
