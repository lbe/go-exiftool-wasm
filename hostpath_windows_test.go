package exiftool

import (
	"errors"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	wasihost "github.com/lbe/wasm2go-wasi-host"
	"golang.org/x/sys/windows"
)

// fakeAbs resolves a drive-relative path as if each drive's working directory
// were \cwd.
func fakeAbs(p string) (string, error) {
	if len(p) < 2 || p[1] != ':' {
		return "", errors.New("not a drive path")
	}
	return p[:2] + `\cwd\` + p[2:], nil
}

func TestResolveGuestPath(t *testing.T) {
	mounted := func(key string) bool { return key == `\\srv\share` }
	tests := []struct {
		name, cwd, g string
		vol, rel     string
		ok           bool
	}{
		{"relative", "/Users/u", "/Users/u/a.jpg", "C:", "Users/u/a.jpg", true},
		{"cwd itself", "/Users/u", "/Users/u", "C:", "Users/u", true},
		{"relative with backslash", "/Users/u", `/Users/u/sub\a.jpg`, "C:", "Users/u/sub/a.jpg", true},
		{"relative parent", "/Users/u", `/Users/u/..\v\a.jpg`, "C:", "Users/v/a.jpg", true},
		{"drive slash", "/Users/u", "/Users/u/C:/x/a.jpg", "C:", "x/a.jpg", true},
		{"drive backslash lower case", "/Users/u", `/Users/u/d:\x\a.jpg`, "D:", "x/a.jpg", true},
		{"drive root", "/Users/u", "/Users/u/D:/", "D:", ".", true},
		{"bare drive", "/Users/u", "/Users/u/D:", "D:", ".", true},
		{"drive relative on cwd volume", "/Users/u", "/Users/u/C:a.jpg", "C:", "Users/u/a.jpg", true},
		{"drive relative on other volume", "/Users/u", "/Users/u/D:a.jpg", "D:", "cwd/a.jpg", true},
		{"root relative backslash", "/Users/u", `/Users/u/\x\a.jpg`, "C:", "x/a.jpg", true},
		{"root relative", "/Users/u", "/x/a.jpg", "C:", "x/a.jpg", true},
		{"root relative under dev", "/Users/u", "/dev/photos/a.jpg", "C:", "dev/photos/a.jpg", true},
		{"UNC backslash", "/Users/u", `/Users/u/\\srv\share\a.jpg`, `\\srv\share`, "a.jpg", true},
		{"UNC case", "/Users/u", `/Users/u/\\SRV\Share\a.jpg`, `\\srv\share`, "a.jpg", true},
		{"UNC share root", "/Users/u", `/Users/u/\\srv\share`, `\\srv\share`, ".", true},
		{"UNC collapsed and mounted", "/Users/u", "/srv/share/a.jpg", `\\srv\share`, "a.jpg", true},
		{"UNC collapsed but not mounted", "/Users/u", "/other/share/a.jpg", "C:", "other/share/a.jpg", true},
		{"long path", "/Users/u", `/Users/u/\\?\D:\x\a.jpg`, "D:", "x/a.jpg", true},
		{"long path collapsed", "/Users/u", "/?/D:/x/a.jpg", "D:", "x/a.jpg", true},
		{"long UNC path", "/Users/u", `/Users/u/\\?\UNC\srv\share\a.jpg`, `\\srv\share`, "a.jpg", true},
		{"long UNC path collapsed", "/Users/u", "/?/UNC/srv/share/a.jpg", `\\srv\share`, "a.jpg", true},
		{"parent above cwd volume root", "/Users/u", "/Users/u/../../../x", "C:", "x", true},
		{"parent above drive root", "/Users/u", "/Users/u/D:/../x", "D:", "x", true},
		{"trailing slash", "/Users/u", "/Users/u/sub/", "C:", "Users/u/sub/", true},
		{"cwd at root, relative", "/", "/a.jpg", "C:", "a.jpg", true},
		{"cwd at root, drive", "/", "/D:/x/a.jpg", "D:", "x/a.jpg", true},
		{"cwd at root, backslash", "/", `/sub\a.jpg`, "C:", "sub/a.jpg", true},
		{"cwd at root, UNC", "/", `/\\srv\share\a.jpg`, `\\srv\share`, "a.jpg", true},
		{"device path", "/Users/u", `/Users/u/\\.\COM1`, "", "", false},
		{"UNC without share", "/Users/u", `/Users/u/\\srv`, "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vol, rel, ok := resolveGuestPath(tt.g, tt.cwd, "C:", mounted, fakeAbs)
			if vol != tt.vol || rel != tt.rel || ok != tt.ok {
				t.Errorf("resolveGuestPath(%q, %q) = %q, %q, %v, want %q, %q, %v",
					tt.g, tt.cwd, vol, rel, ok, tt.vol, tt.rel, tt.ok)
			}
		})
	}
}

func TestResolveGuestPathUNCWorkingDirectory(t *testing.T) {
	never := func(string) bool { return false }
	vol, rel, ok := resolveGuestPath(`/dir/\x\a.jpg`, "/dir", `\\srv\share`, never, fakeAbs)
	if vol != `\\srv\share` || rel != "x/a.jpg" || !ok {
		t.Errorf("got %q, %q, %v, want the root of the working directory's share", vol, rel, ok)
	}
}

func TestVolumeFor(t *testing.T) {
	tests := []struct {
		name string
		want volumeMount
		ok   bool
	}{
		{"C:", volumeMount{key: "C:", guestPath: "/:c", hostRoot: `C:\`}, true},
		{"d:", volumeMount{key: "D:", guestPath: "/:d", hostRoot: `D:\`}, true},
		{`\\?\E:`, volumeMount{key: "E:", guestPath: "/:e", hostRoot: `E:\`}, true},
		{`\\Srv\Share`, volumeMount{key: `\\srv\share`, guestPath: "/:unc/srv/share", hostRoot: `\\Srv\Share\`}, true},
		{`\\?\UNC\srv\share`, volumeMount{key: `\\srv\share`, guestPath: "/:unc/srv/share", hostRoot: `\\srv\share\`}, true},
		{"", volumeMount{}, false},
		{`\\srv`, volumeMount{}, false},
		{`\\srv\share\dir`, volumeMount{}, false},
		{"relative", volumeMount{}, false},
	}
	for _, tt := range tests {
		got, ok := volumeFor(tt.name)
		if got != tt.want || ok != tt.ok {
			t.Errorf("volumeFor(%q) = %+v, %v, want %+v, %v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}

func TestArgVolumes(t *testing.T) {
	args := []string{
		"-json",
		`C:\x\a.jpg`,
		`-csv=d:\out.csv`,
		`\\nas\photos\a.jpg`,
		"//nas2/p/a.jpg",
		`\\?\UNC\nas3\p\x.jpg`,
		`\\?\E:\x.jpg`,
		"relative/a.jpg",
		"-Comment=hello",
		"http://host/x",
		`\\noshare`,
	}
	want := []string{"C:", "D:", `\\nas\photos`, `\\nas2\p`, `\\nas3\p`, "E:"}
	if got := argVolumes(args); !slices.Equal(got, want) {
		t.Errorf("argVolumes = %q, want %q", got, want)
	}
}

// missingDrive returns a drive letter that does not exist.
func missingDrive(t *testing.T) string {
	t.Helper()
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		t.Fatal(err)
	}
	for i := 25; i >= 0; i-- {
		if mask&(1<<i) == 0 {
			return string(rune('A'+i)) + ":"
		}
	}
	t.Skip("every drive letter is in use")
	return ""
}

func TestNewVolumes(t *testing.T) {
	mounted := map[string]bool{`\\nas\photos`: true}
	for _, v := range hostVolumes(`C:\`, nil) {
		mounted[v.key] = true
	}
	missing := missingDrive(t)
	args := []string{
		`\\nas\photos\a.jpg`,
		`\\other\s\a.jpg`,
		`\\OTHER\S\b.jpg`,
		`C:\x.jpg`,
		missing + `\x.jpg`,
	}
	if got, want := newVolumes(mounted, args), []string{`\\other\s`}; !slices.Equal(got, want) {
		t.Errorf("newVolumes = %q, want %q", got, want)
	}
	if mounted[`\\other\s`] {
		t.Error("newVolumes changed the mounted set")
	}
}

func TestHostVolumes(t *testing.T) {
	vols := hostVolumes(`\\srv\share\dir`, []string{`\\nas\p\a.jpg`, `C:\x.jpg`})
	keys := make([]string, 0, len(vols))
	for _, v := range vols {
		keys = append(keys, v.key)
	}
	if len(keys) == 0 || keys[0] != `\\srv\share` {
		t.Fatalf("keys = %q, want the working directory's volume first", keys)
	}
	if !slices.Contains(keys, `\\nas\p`) {
		t.Errorf("keys = %q, want the share that args name", keys)
	}
	if !slices.Contains(keys, "C:") {
		t.Errorf("keys = %q, want drive C:", keys)
	}
	slices.Sort(keys)
	if len(slices.Compact(keys)) != len(vols) {
		t.Errorf("keys = %q contain duplicates", keys)
	}
}

// TestInterceptedPathCalls fails when wasihost.State has a method that takes a
// guest path and wasiState does not translate it. Such a call would bypass the
// Windows path translation without any error.
func TestInterceptedPathCalls(t *testing.T) {
	var hostCalls []string
	stateType := reflect.TypeFor[*wasihost.State]()
	for m := range stateType.Methods() {
		if strings.HasPrefix(m.Name, "Xpath_") {
			hostCalls = append(hostCalls, m.Name)
		}
	}
	if !slices.Equal(hostCalls, interceptedPathCalls) {
		t.Errorf("wasihost.State path calls = %q, interceptedPathCalls = %q", hostCalls, interceptedPathCalls)
	}
	wsType := reflect.TypeFor[*wasiState]()
	for _, name := range interceptedPathCalls {
		m, ok := wsType.MethodByName(name)
		if !ok {
			t.Errorf("wasiState has no method %s", name)
			continue
		}
		// A method that wasiState only promotes from the embedded State is
		// compiler-generated.
		file, _ := runtime.FuncForPC(m.Func.Pointer()).FileLine(m.Func.Pointer())
		if !strings.HasSuffix(file, "wasi_windows.go") {
			t.Errorf("wasiState.%s comes from %s, want an override in wasi_windows.go", name, file)
		}
	}
}
