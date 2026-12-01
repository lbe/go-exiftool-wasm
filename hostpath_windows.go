//go:build windows

package exiftool

import (
	"errors"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	wasm2go "github.com/lbe/go-exiftool-wasm/internal/zeroperl"
)

// On Windows the embedded Perl tree is mounted at guest paths that contain a
// colon. No Windows path can name them, because Windows file names cannot
// contain ':'.
const (
	guestLibDir = "/:lib"
	guestBinDir = "/:bin"
)

// windowsConfigFile is the guest path of the ExifTool config file that makes
// ExifTool handle file names as native ExifTool does on Windows. Its source is
// perl-wasi/lib/perl5/ExifToolWasm/windows_config, and README.md describes how
// it gets into the embedded tree.
const windowsConfigFile = guestLibDir + "/perl5/ExifToolWasm/windows_config"

// configArgs returns the arguments that load windowsConfigFile. They must be
// the first arguments, because ExifTool reads -config only there.
func configArgs() []string {
	return []string{"-config", windowsConfigFile}
}

// configParamArgs returns the -userParam arguments that windowsConfigFile
// reads: ExifToolWasmCwd is the host working directory cwd, and
// ExifToolWasmDrives lists the current directory of each drive, such as
// "C:=C:/Users/u|D:=D:/". Both use '/' separators. '|' separates the drives
// because no Windows path can contain it.
func configParamArgs(cwd string) []string {
	var drives []string
	mask, _ := windows.GetLogicalDrives()
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		drive := string(rune('A'+i)) + ":"
		dir := drive + `\`
		if strings.EqualFold(drive, filepath.VolumeName(cwd)) {
			dir = cwd
		} else if abs, err := filepath.Abs(drive); err == nil {
			// GetFullPathName on a bare drive returns that drive's current
			// directory without touching the drive.
			dir = abs
		}
		drives = append(drives, drive+"="+filepath.ToSlash(dir))
	}
	return []string{
		"-userParam", "ExifToolWasmCwd=" + filepath.ToSlash(cwd),
		"-userParam", "ExifToolWasmDrives=" + strings.Join(drives, "|"),
	}
}

// WASI errno values that the path translation returns.
const (
	errnoNameTooLong int32 = 37
	errnoNoEnt       int32 = 44
)

// scratchSlot is the size of each of the two guest buffers that hold a
// translated path. Two slots cover path_link and path_rename.
const scratchSlot = 64 * 1024

// pathMap translates the path of each WASI path call so that the guest accepts
// every Windows path spelling that native ExifTool accepts. wasi-libc prefixes
// a relative path with the guest working directory and strips the leading
// slashes of an absolute one before the call reaches the host. pathMap finds
// where the caller's path begins, parses it with the Win32 rules, and sends the
// call to the hidden preopen of the volume it names.
type pathMap struct {
	fds     moduleFDs
	cwd     string // guest working directory, such as "/Users/u"
	cwdVol  string // volumeMount.key of the working directory's volume
	scratch int32  // guest address of two scratchSlot buffers
}

// newPathMap reserves the scratch buffers in guest memory and returns the
// pathMap for a module whose guest working directory is guestCwd and whose host
// working directory is hostCwd.
func newPathMap(mod *wasm2go.Module, fds moduleFDs, guestCwd, hostCwd string) (*pathMap, error) {
	vol, ok := volumeFor(filepath.VolumeName(hostCwd))
	if !ok {
		return nil, errors.New("exiftool: working directory has no volume: " + hostCwd)
	}
	scratch := mod.Xmalloc(2 * scratchSlot)
	if scratch == 0 {
		return nil, errors.New("exiftool: cannot reserve guest memory for path translation")
	}
	return &pathMap{fds: fds, cwd: guestCwd, cwdVol: vol.key, scratch: scratch}, nil
}

// target returns the preopen fd and the path below it that a WASI call on
// (dirfd, p) must use. mapped is false when the call goes to the host
// unchanged. A mapped call with a non-zero errno fails with that errno.
//
// Calls on the "/" preopen are always mapped, so the host never resolves a
// path through its root preopen. Calls on the "/dev" preopen are mapped,
// except for /dev/null, so host directories named dev stay reachable.
func (m *pathMap) target(dirfd int32, p string) (fd int32, rel string, errno int32, mapped bool) {
	var g string
	switch dirfd {
	case m.fds.root:
		g = "/" + strings.TrimPrefix(p, "/")
	case m.fds.dev:
		if p == "null" {
			return 0, "", 0, false
		}
		g = "/dev/" + p
	default:
		return 0, "", 0, false
	}
	mounted := func(key string) bool {
		_, ok := m.fds.vols[key]
		return ok
	}
	vol, rel, ok := resolveGuestPath(g, m.cwd, m.cwdVol, mounted, filepath.Abs)
	if !ok {
		return 0, "", errnoNoEnt, true
	}
	fd, ok = m.fds.vols[vol]
	if !ok {
		return 0, "", errnoNoEnt, true
	}
	return fd, rel, 0, true
}

// resolveGuestPath maps the guest-absolute path g that wasi-libc built to a
// volume key and a slash-separated path below that volume's root. cwd is the
// guest working directory and cwdVol the key of its volume. mounted reports
// whether a UNC share key has a preopen. abs resolves a drive-relative path
// such as `D:x`, as filepath.Abs does.
//
// If g lies under cwd, the caller's path is the rest of g, and it may be any
// Windows spelling. Otherwise g is a root-relative path, which can also be a
// UNC or long path whose leading `\\` wasi-libc collapsed.
func resolveGuestPath(g, cwd, cwdVol string, mounted func(string) bool, abs func(string) (string, error)) (vol, rel string, ok bool) {
	caller := g
	if cwd != "/" && (g == cwd || strings.HasPrefix(g, cwd+"/")) {
		caller = strings.TrimPrefix(g[len(cwd):], "/")
	}
	vol, rel, ok = resolveWinPath(caller, cwd, cwdVol, mounted, abs, 0)
	if ok && rel != "." && (strings.HasSuffix(g, "/") || strings.HasSuffix(g, `\`)) {
		rel += "/"
	}
	return vol, rel, ok
}

// resolveWinPath resolves one Windows path c with the Win32 rules. A relative
// path resolves against the guest working directory cwd on volume cwdVol.
// depth stops the recursion after a drive-relative path has been made absolute.
func resolveWinPath(c, cwd, cwdVol string, mounted func(string) bool, abs func(string) (string, error), depth int) (vol, rel string, ok bool) {
	if rest, found := strings.CutPrefix(c, "/"); found {
		// A guest-absolute path, relative to the volume root. wasi-libc collapses
		// the leading slashes of `\\?\...` and `\\server\share\...` after
		// ExifTool converts '\' to '/', so look for those forms first.
		rs := strings.ReplaceAll(rest, `\`, "/")
		if strings.HasPrefix(rs, "?/") {
			return resolvePrefixed(rs)
		}
		if server, share, tail, ok := splitShare(rs); ok {
			if key := uncKey(server, share); mounted(key) {
				return key, cleanRel(tail), true
			}
		}
		// When the working directory is the root, wasi-libc also builds this form
		// from a relative path, so rest can be any Windows spelling.
		return resolveWinPath(rest, "/", cwdVol, mounted, abs, depth)
	}
	s := strings.ReplaceAll(c, `\`, "/")
	cwdRel := strings.TrimPrefix(cwd, "/")
	switch {
	case strings.HasPrefix(s, "//"):
		return resolvePrefixed(s[2:])
	case isDriveSpec(s):
		drive := strings.ToUpper(s[:2])
		rest := s[2:]
		if rest == "" || rest[0] == '/' {
			return drive, cleanRel(rest), true
		}
		if drive == cwdVol {
			return drive, cleanRel(cwdRel + "/" + rest), true
		}
		if depth > 0 {
			return "", "", false
		}
		full, err := abs(drive + filepath.FromSlash(rest))
		if err != nil {
			return "", "", false
		}
		return resolveWinPath(full, cwd, cwdVol, mounted, abs, depth+1)
	case strings.HasPrefix(s, "/"):
		// A single leading '\' names the root of the working directory's volume.
		return cwdVol, cleanRel(s[1:]), true
	default:
		return cwdVol, cleanRel(cwdRel + "/" + s), true
	}
}

// resolvePrefixed resolves the part of a path after a leading `\\`: a UNC path
// `server\share\...`, or a long path `?\X:\...` or `?\UNC\server\share\...`.
// Device paths such as `.\COM1` are not supported.
func resolvePrefixed(t string) (vol, rel string, ok bool) {
	if strings.HasPrefix(t, "?/") || strings.HasPrefix(t, "./") {
		u := t[2:]
		switch {
		case isDriveSpec(u) && (len(u) == 2 || u[2] == '/'):
			return strings.ToUpper(u[:2]), cleanRel(u[2:]), true
		case len(u) >= 4 && strings.EqualFold(u[:4], "UNC/"):
			t = u[4:]
		default:
			return "", "", false
		}
	}
	server, share, tail, ok := splitShare(t)
	if !ok {
		return "", "", false
	}
	return uncKey(server, share), cleanRel(tail), true
}

// splitShare splits "server/share/tail" into its parts. It reports false if
// the server or share name is empty.
func splitShare(t string) (server, share, tail string, ok bool) {
	server, rest, _ := strings.Cut(t, "/")
	share, tail, _ = strings.Cut(rest, "/")
	return server, share, tail, server != "" && share != ""
}

// isDriveSpec reports whether s starts with a drive letter and a colon.
func isDriveSpec(s string) bool {
	if len(s) < 2 || s[1] != ':' {
		return false
	}
	c := s[0] | 0x20
	return c >= 'a' && c <= 'z'
}

// cleanRel returns p cleaned and relative to a volume root. A path that names
// the root itself becomes ".". Like Windows, it does not let ".." climb above
// the root.
func cleanRel(p string) string {
	r := strings.TrimPrefix(path.Clean("/"+p), "/")
	if r == "" {
		return "."
	}
	return r
}

// uncKey returns the volume key of a UNC share. Windows compares server and
// share names without regard to case.
func uncKey(server, share string) string {
	return `\\` + strings.ToLower(server) + `\` + strings.ToLower(share)
}

// volumeFor returns the mount for a volume name such as `C:`, `\\srv\share` or
// `\\?\UNC\srv\share`, as filepath.VolumeName returns it.
func volumeFor(name string) (volumeMount, bool) {
	s := strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(s, "//?/") || strings.HasPrefix(s, "//./") {
		s = s[4:]
		if len(s) >= 4 && strings.EqualFold(s[:4], "UNC/") {
			s = "//" + s[4:]
		}
	}
	if isDriveSpec(s) && len(s) == 2 {
		drive := strings.ToUpper(s)
		return volumeMount{
			key:       drive,
			guestPath: "/:" + strings.ToLower(drive[:1]),
			hostRoot:  drive + `\`,
		}, true
	}
	if !strings.HasPrefix(s, "//") {
		return volumeMount{}, false
	}
	server, share, tail, ok := splitShare(s[2:])
	if !ok || tail != "" {
		return volumeMount{}, false
	}
	return volumeMount{
		key:       uncKey(server, share),
		guestPath: "/:unc/" + strings.ToLower(server) + "/" + strings.ToLower(share),
		hostRoot:  `\\` + server + `\` + share + `\`,
	}, true
}

// hostVolumes returns the volume mounts for a module: the volume of the
// working directory cwd, every drive letter that exists now, and every UNC
// share that args name. Creating a mount does not touch the volume.
func hostVolumes(cwd string, args []string) []volumeMount {
	seen := make(map[string]bool)
	var vols []volumeMount
	add := func(name string) {
		if v, ok := volumeFor(name); ok && !seen[v.key] {
			seen[v.key] = true
			vols = append(vols, v)
		}
	}
	add(filepath.VolumeName(cwd))
	mask, _ := windows.GetLogicalDrives()
	for i := range 26 {
		if mask&(1<<i) != 0 {
			add(string(rune('A'+i)) + ":")
		}
	}
	for _, name := range argVolumes(args) {
		add(name)
	}
	return vols
}

// newVolumes returns the names of the volumes that args name and that have no
// mount in mounted, a set of volumeMount keys. It leaves out drive letters that
// do not exist, so a command that names a missing drive does not restart a
// server.
func newVolumes(mounted map[string]bool, args []string) []string {
	mask, _ := windows.GetLogicalDrives()
	seen := make(map[string]bool)
	var names []string
	for _, name := range argVolumes(args) {
		v, ok := volumeFor(name)
		if !ok || mounted[v.key] || seen[v.key] {
			continue
		}
		if isDriveSpec(v.key) && mask&(1<<(v.key[0]-'A')) == 0 {
			continue
		}
		seen[v.key] = true
		names = append(names, name)
	}
	return names
}

// argVolumes returns the names of the volumes that args mention, such as "Q:"
// or `\\srv\share`. It does not know which arguments are file names. It looks
// for a drive letter or a UNC prefix at the start of each argument and after
// each '=', '<' or '>', so it also finds the files in values such as
// -csv=D:\x.csv. A false match only adds a mount.
func argVolumes(args []string) []string {
	var names []string
	for _, a := range args {
		s := strings.ReplaceAll(a, `\`, "/")
		for i := range len(s) {
			if i > 0 && !strings.ContainsRune("=<>", rune(s[i-1])) {
				continue
			}
			if name, ok := volumeAt(s[i:]); ok {
				names = append(names, name)
			}
		}
	}
	return names
}

// volumeAt returns the volume name at the start of the slash-separated path s.
func volumeAt(s string) (string, bool) {
	if isDriveSpec(s) {
		return strings.ToUpper(s[:2]), true
	}
	if !strings.HasPrefix(s, "//") {
		return "", false
	}
	t := s[2:]
	if strings.HasPrefix(t, "?/") || strings.HasPrefix(t, "./") {
		u := t[2:]
		if isDriveSpec(u) {
			return strings.ToUpper(u[:2]), true
		}
		if len(u) < 4 || !strings.EqualFold(u[:4], "UNC/") {
			return "", false
		}
		t = u[4:]
	}
	server, share, _, ok := splitShare(t)
	if !ok {
		return "", false
	}
	return `\\` + server + `\` + share, true
}
