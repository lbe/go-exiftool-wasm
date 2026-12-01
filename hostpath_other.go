//go:build !windows

package exiftool

import wasm2go "github.com/lbe/go-exiftool-wasm/internal/zeroperl"

// guestLibDir and guestBinDir are the guest paths of the embedded Perl library
// and script directories. They hide the host directories with the same names.
const (
	guestLibDir = "/lib"
	guestBinDir = "/bin"
)

// pathMap translates Windows path spellings at the WASI boundary. Outside
// Windows a guest path is the host path, so there is nothing to translate.
type pathMap struct{}

// configArgs returns no arguments outside Windows, where ExifTool needs no
// config file to handle file names as native ExifTool does.
func configArgs() []string { return nil }

// configParamArgs returns no arguments outside Windows.
func configParamArgs(string) []string { return nil }

// hostVolumes returns no volume mounts outside Windows, because the root
// preopen covers every host path.
func hostVolumes(string, []string) []volumeMount { return nil }

// newVolumes returns nil outside Windows, because every host path is always
// reachable.
func newVolumes(map[string]bool, []string) []string { return nil }

// newPathMap returns nil outside Windows.
func newPathMap(*wasm2go.Module, moduleFDs, string, string) (*pathMap, error) { return nil, nil }
