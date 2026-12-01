//go:build integration && windows

package exiftool

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// substDrive maps a new temporary directory to a free drive letter with subst,
// which needs no administrator rights, and removes the mapping when the test
// ends. It returns the drive, such as "Q:", and the directory. It skips the
// test if subst fails.
func substDrive(t *testing.T) (drive, dir string) {
	t.Helper()
	dir = t.TempDir()
	drive = missingDrive(t)
	if out, err := exec.Command("subst", drive, dir).CombinedOutput(); err != nil {
		t.Skipf("subst %s %s: %v: %s", drive, dir, err, out)
	}
	t.Cleanup(func() { _ = exec.Command("subst", drive, "/D").Run() })
	return drive, dir
}

// writeSample copies testdata/sample.jpg to path and, if artist is not empty,
// sets its Artist tag.
func writeSample(t *testing.T, path, artist string) {
	t.Helper()
	sample, err := os.ReadFile("testdata/sample.jpg")
	if err != nil {
		t.Fatal(err)
	}
	copySample(t, sample, path)
	if artist != "" {
		if out, err := Command(nil, "-overwrite_original", "-Artist="+artist, path); err != nil {
			t.Fatalf("set Artist on %s: %v: %s", path, err, out)
		}
	}
}

// artist returns the Artist tag of path as s reports it.
func artist(t *testing.T, s *Server, path string) string {
	t.Helper()
	out, err := s.Command("-s3", "-Artist", path)
	if err != nil {
		t.Fatalf("Artist of %s: %v", path, err)
	}
	return strings.TrimSpace(string(out))
}

// TestWindowsPathSpellings reads one file through every Windows path spelling
// that native ExifTool accepts. SourceFile must be the operand with '\'
// converted to '/', as native ExifTool reports it.
func TestWindowsPathSpellings(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(cwd, "testdata", "sample.jpg")
	vol := filepath.VolumeName(abs)
	operands := []string{
		`testdata\sample.jpg`,
		abs,
		strings.ToLower(vol) + filepath.ToSlash(abs[len(vol):]),
		abs[len(vol):],
		`\\?\` + abs,
	}
	if len(vol) == 2 {
		unc := `\\localhost\` + vol[:1] + `$` + abs[len(vol):]
		if _, err := os.Stat(unc); err == nil {
			operands = append(operands, unc, filepath.ToSlash(unc), `\\?\UNC\`+unc[2:])
		} else {
			t.Logf("administrative share not available, skipping UNC spellings: %v", err)
		}
	}
	for _, op := range operands {
		rec := commandRecord(t, "-json", "-n", "-Make", op)
		if rec["SourceFile"] != filepath.ToSlash(op) {
			t.Errorf("operand %q: SourceFile = %v, want %q", op, rec["SourceFile"], filepath.ToSlash(op))
		}
		if rec["Make"] != "TestMaker" {
			t.Errorf("operand %q: Make = %v", op, rec["Make"])
		}
	}
}

// TestWindowsCrossDriveCommand reads and writes files on a drive other than the
// working directory's, through operands and option values.
func TestWindowsCrossDriveCommand(t *testing.T) {
	drive, _ := substDrive(t)
	src := drive + `\in\src.jpg`
	writeSample(t, src, "Cross Drive")

	rec := commandRecord(t, "-json", "-Artist", src)
	if rec["Artist"] != "Cross Drive" {
		t.Errorf("Artist = %v", rec["Artist"])
	}

	out := drive + `\out\copy.jpg`
	if b, err := Command(nil, "-o", out, src); err != nil {
		t.Fatalf("-o %s: %v: %s", out, err, b)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("-o did not write %s: %v", out, err)
	}

	local := filepath.Join(t.TempDir(), "local.jpg")
	writeSample(t, local, "")
	if b, err := Command(nil, "-overwrite_original", "-tagsFromFile", src, "-Artist", local); err != nil {
		t.Fatalf("-tagsFromFile: %v: %s", err, b)
	}
	if rec := commandRecord(t, "-json", "-Artist", local); rec["Artist"] != "Cross Drive" {
		t.Errorf("Artist copied with -tagsFromFile = %v", rec["Artist"])
	}
}

// TestWindowsServerAfterChdirToOtherDrive checks that a server keeps the working
// directory it started in, as a native -stay_open exiftool process does, and
// still reads absolute paths on both drives after the process changes drive.
func TestWindowsServerAfterChdirToOtherDrive(t *testing.T) {
	drive, _ := substDrive(t)
	home := t.TempDir()
	writeSample(t, filepath.Join(home, "same.jpg"), "home drive")
	writeSample(t, drive+`\same.jpg`, "other drive")

	t.Chdir(home)
	s, err := NewServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	first := s.generation
	t.Chdir(drive + `\`)

	if got := artist(t, s, filepath.Join(home, "same.jpg")); got != "home drive" {
		t.Errorf("home drive file: Artist = %q", got)
	}
	if got := artist(t, s, drive+`\same.jpg`); got != "other drive" {
		t.Errorf("other drive file: Artist = %q", got)
	}
	if got := artist(t, s, "same.jpg"); got != "home drive" {
		t.Errorf("relative path after chdir: Artist = %q, want the server's working directory", got)
	}
	if s.generation != first {
		t.Error("server restarted although every volume was mounted")
	}
}

// TestWindowsServerRestartsForNewVolume checks that a server restarts once to
// reach a drive that appeared after it started, and once for a UNC share.
func TestWindowsServerRestartsForNewVolume(t *testing.T) {
	s, err := NewServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	first := s.generation

	drive, _ := substDrive(t)
	writeSample(t, drive+`\new.jpg`, "new drive")
	if got := artist(t, s, drive+`\new.jpg`); got != "new drive" {
		t.Errorf("new drive: Artist = %q", got)
	}
	second := s.generation
	if second == first {
		t.Error("server did not restart for a new drive")
	}
	if got := artist(t, s, drive+`\new.jpg`); got != "new drive" || s.generation != second {
		t.Errorf("second command on the new drive: Artist = %q, restarted = %v", got, s.generation != second)
	}

	local := filepath.Join(t.TempDir(), "share.jpg")
	writeSample(t, local, "via share")
	vol := filepath.VolumeName(local)
	if len(vol) != 2 {
		t.Skipf("temporary directory %s is not on a drive letter", local)
	}
	unc := `\\localhost\` + vol[:1] + `$` + local[len(vol):]
	if _, err := os.Stat(unc); err != nil {
		t.Skipf("administrative share not available: %v", err)
	}
	if got := artist(t, s, unc); got != "via share" {
		t.Errorf("UNC share: Artist = %q", got)
	}
	third := s.generation
	if third == second {
		t.Error("server did not restart for a new UNC share")
	}
	if got := artist(t, s, unc); got != "via share" || s.generation != third {
		t.Errorf("second command on the share: Artist = %q, restarted = %v", got, s.generation != third)
	}
}

// TestWindowsRootDirectoriesReachHost checks that host directories named dev,
// bin and lib at the root of a drive are reachable in every spelling.
func TestWindowsRootDirectoriesReachHost(t *testing.T) {
	drive, _ := substDrive(t)
	for _, rel := range []string{`dev\photos\a.jpg`, `bin\a.jpg`, `lib\a.jpg`} {
		writeSample(t, drive+`\`+rel, "root dir")
	}
	t.Chdir(drive + `\`)
	for _, op := range []string{
		`\dev\photos\a.jpg`, "/dev/photos/a.jpg", `dev\photos\a.jpg`, drive + `\dev\photos\a.jpg`,
		`\bin\a.jpg`, "bin/a.jpg", drive + `\bin\a.jpg`,
		"/lib/a.jpg", `lib\a.jpg`, drive + `/lib/a.jpg`,
	} {
		if rec := commandRecord(t, "-json", "-Artist", op); rec["Artist"] != "root dir" {
			t.Errorf("operand %q: Artist = %v", op, rec["Artist"])
		}
	}
}

// windowsLongPath returns what native ExifTool's WindowsLongPath returns for p,
// with '/' separators: p unchanged if it starts with `\\?\`, otherwise the
// GetFullPathNameW result, with the `\\?\` prefix if it is longer than 247
// bytes.
func windowsLongPath(t *testing.T, p string) string {
	t.Helper()
	if strings.HasPrefix(p, `\\?\`) {
		return filepath.ToSlash(p)
	}
	full, err := syscall.FullPath(p)
	if err != nil {
		t.Fatalf("FullPath(%q): %v", p, err)
	}
	if len(full) > 247 {
		if strings.HasPrefix(full, `\\`) {
			full = `\\?\UNC\` + full[2:]
		} else {
			full = `\\?\` + full
		}
	}
	return filepath.ToSlash(full)
}

// TestWindowsConfigAbsPath checks the abs_path function of windowsConfigFile,
// which gives FilePath, against what native ExifTool's WindowsLongPath gives
// through GetFullPathNameW. The paths need not exist.
func TestWindowsConfigAbsPath(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	vol := filepath.VolumeName(cwd)
	paths := []string{
		".",
		`testdata\sample.jpg`,
		"testdata/../testdata/./sample.jpg",
		`..\x.jpg`,
		filepath.Join(cwd, "testdata", "sample.jpg"),
		strings.ToLower(vol) + `\x\y.jpg`,
		`\x\y.jpg`,
		vol + `x.jpg`,
		vol,
		vol + `\..\..\x.jpg`,
		vol + `\a\b.\c.\d.jpg`,
		vol + `\a\b..\c`,
		vol + `\a\b.jpg. .`,
		vol + `\a\...`,
		vol + `\a\`,
		vol + `\a\b\..`,
		vol + `\a\b\..\`,
		`\\srv\share\..\..\x.jpg`,
		`\\srv\Share\a\b.jpg`,
		`\\?\` + vol + `\a\..\b.jpg`,
		strings.Repeat(`dir\`, 70) + "long.jpg",
		`\\srv\share\` + strings.Repeat(`dir\`, 70) + "long.jpg",
	}
	params := configParamArgs(cwd)
	script := `require '` + windowsConfigFile + `'; ` +
		`print Cwd::abs_path($_), "\n" for @ARGV[` + strconv.Itoa(len(params)) + ` .. $#ARGV];`
	out, err := evalTestPerl(script, append(params, paths...)...)
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(got) != len(paths) {
		t.Fatalf("got %d lines for %d paths:\n%s", len(got), len(paths), out)
	}
	for i, p := range paths {
		if want := windowsLongPath(t, p); got[i] != want {
			t.Errorf("abs_path(%q) = %q, native ExifTool gives %q", p, got[i], want)
		}
	}

	rec := commandRecord(t, "-json", "-FilePath", `testdata\sample.jpg`)
	if want := filepath.ToSlash(filepath.Join(cwd, "testdata", "sample.jpg")); rec["FilePath"] != want {
		t.Errorf("FilePath = %v, want %q", rec["FilePath"], want)
	}
}

// TestWindowsConfigKeepsCallerConfigs checks that passing windowsConfigFile
// first does not change which other config files ExifTool loads: the default
// .ExifTool_config when Config is empty, and only Config when it is set, for
// Command and Server.
func TestWindowsConfigKeepsCallerConfigs(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "a.jpg")
	writeSample(t, sample, "")
	def := "%Image::ExifTool::UserDefined::Shortcuts = (DefaultShortcut => ['Model']);\n1;\n"
	if err := os.WriteFile(filepath.Join(dir, ".ExifTool_config"), []byte(def), 0o600); err != nil {
		t.Fatal(err)
	}
	user := filepath.Join(dir, "user.config")
	if err := os.WriteFile(user, []byte("%Image::ExifTool::UserDefined::Shortcuts = (UserShortcut => ['Make']);\n1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	old := Config
	t.Cleanup(func() { Config = old })

	check := func(name string, rec map[string]any, wantModel, wantMake bool) {
		t.Helper()
		if _, ok := rec["Model"]; ok != wantModel {
			t.Errorf("%s: Model present = %v, want %v: %v", name, ok, wantModel, rec)
		}
		if _, ok := rec["Make"]; ok != wantMake {
			t.Errorf("%s: Make present = %v, want %v: %v", name, ok, wantMake, rec)
		}
		if rec["SourceFile"] != "a.jpg" {
			t.Errorf("%s: SourceFile = %v", name, rec["SourceFile"])
		}
	}
	serverRecord := func(t *testing.T) map[string]any {
		t.Helper()
		s, err := NewServer()
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		out, err := s.Command("-json", "-DefaultShortcut", "-UserShortcut", "a.jpg")
		if err != nil {
			t.Fatal(err)
		}
		var recs []map[string]any
		if err := json.Unmarshal(out, &recs); err != nil || len(recs) != 1 {
			t.Fatalf("records: %v, %s", err, out)
		}
		return recs[0]
	}

	Config = ""
	check("Command, default config", commandRecord(t, "-json", "-DefaultShortcut", "-UserShortcut", "a.jpg"), true, false)
	check("Server, default config", serverRecord(t), true, false)
	Config = user
	check("Command, Config", commandRecord(t, "-json", "-DefaultShortcut", "-UserShortcut", "a.jpg"), false, true)
	check("Server, Config", serverRecord(t), false, true)
}

// TestWindowsConfigParamsNotInOutput checks that the -userParam arguments for
// windowsConfigFile do not show in any output format.
func TestWindowsConfigParamsNotInOutput(t *testing.T) {
	for _, format := range [][]string{
		nil, {"-a", "-G1", "-s"}, {"-json"}, {"-a", "-G1", "-json"}, {"-csv"}, {"-X"}, {"-php"}, {"-args"},
	} {
		args := append(append([]string(nil), format...), "testdata/sample.jpg")
		out, err := Command(nil, args...)
		if err != nil {
			t.Fatalf("%v: %v", format, err)
		}
		if strings.Contains(string(out), "ExifToolWasm") {
			t.Errorf("%v: output names the config parameters:\n%s", format, out)
		}
	}
}
