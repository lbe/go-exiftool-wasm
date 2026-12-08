# go-exiftool: ExifTool in Go (zeroperl + wasm2go)

[![Go Reference](https://pkg.go.dev/badge/github.com/lbe/go-exiftool-wasm.svg)](https://pkg.go.dev/github.com/lbe/go-exiftool-wasm)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Go Version](https://img.shields.io/badge/Go-1.27+-blue.svg)](https://go.dev/dl/)
[![Go Report Card](https://goreportcard.com/badge/github.com/lbe/go-exiftool-wasm)](https://goreportcard.com/report/github.com/lbe/go-exiftool-wasm)
[![Release](https://img.shields.io/github/v/release/lbe/go-exiftool-wasm)](https://github.com/lbe/go-exiftool-wasm/releases)
[![CI](https://github.com/lbe/go-exiftool-wasm/actions/workflows/go.yml/badge.svg)](https://github.com/lbe/go-exiftool-wasm/actions/workflows/go.yml)
[![codecov](https://codecov.io/gh/lbe/go-exiftool-wasm/branch/main/graph/badge.svg)](https://codecov.io/gh/lbe/go-exiftool-wasm)

This Go library runs [ExifTool](https://exiftool.org/) in-process.
[zeroperl](https://github.com/lbe/zeroperl) compiles the Perl interpreter to WebAssembly, wasm2go
translates that module to native Go, and
[wasm2go-wasi-host](https://github.com/lbe/wasm2go-wasi-host) provides its WASI system calls. You do
not need a system `exiftool` binary or a Perl install.

ExifTool is written by Phil Harvey. See [exiftool.org](https://exiftool.org/) and
[exiftool/exiftool](https://github.com/exiftool/exiftool).

## Design

**Everything ships in the module.** The interpreter is in `internal/zeroperl/`. ExifTool is in
`embed/perl-wasi-prefix/`, and Perl's core modules are in `embed/perl-core/`. Both trees are stored
Zstandard-compressed, and [`perlFS()`](exiftool.go) decompresses each file on its first read into a
2000-entry LRU cache ([`lbe/cfsread`](https://pkg.go.dev/github.com/lbe/cfsread)).

**The guest sees the host filesystem.** `buildModuleConfig` configures
[`wasm2go-wasi-host`](https://github.com/lbe/wasm2go-wasi-host) with one writable preopen of host
`/`, so a guest path is the same as the host path. Read-only mounts hold the embedded files: `/lib`
and `/bin` hold ExifTool, `/zeroperl/lib/5.16.3` holds Perl's core modules, and `/dev` holds
`/dev/null`. Before ExifTool runs, the guest changes to the caller's working directory. On Windows
the package translates every Windows path spelling at the WASI boundary instead; see
[Supported platforms](#supported-platforms).

**One implementation on Linux, macOS, Windows and FreeBSD.** CI runs the full suite on each of them.
See [Supported platforms](#supported-platforms).

**Start-up takes about 0.3 s.** That is the time to start the interpreter and load ExifTool on a
24-core x86-64 Linux host. For many files, use `NewServer` and `Server.Command`. They keep one
ExifTool running with `-stay_open` and pay the start-up cost once.

## Requirements

- Go 1.27 or later.
- The dependencies in `go.mod`.

## Usage

```go
// One-shot: paths are relative to the process working directory.
out, err := exiftool.Command(nil, "-json", "photo.jpg")

// Batch: one Perl startup, many commands.
e, err := exiftool.NewServer("-fast")
if err != nil { /* ... */ }
defer e.Shutdown() // waits for the interpreter to exit; use Close to stop during start-up
out, err = e.Command("-Artist", "photo.jpg")
```

Run `go doc -all` or open [pkg.go.dev](https://pkg.go.dev/github.com/lbe/go-exiftool-wasm) for the
API, the mount layout, and `Arg1` and `Config`.

ExifTool receives file operands exactly as you pass them. A relative path resolves against the
process working directory. For a Server, that is the directory in effect when `NewServer` ran.
Absolute paths and symlinks work anywhere on the host.

`Shutdown` waits for the interpreter to exit. `Close` returns at once, and the interpreter stops at
its next host I/O call. Neither method can interrupt guest code while it computes. Do not call
either one while a command is running.

Each command reads and clears its own stderr. If the diagnostics exceed 64 KiB, the command returns
an overflow error, and later commands still work.

## Development

### Tests

See [TESTING.md](TESTING.md) and [ARCHITECTURE.md](ARCHITECTURE.md). The file name says what kind of
test it holds: `*_test.go` is a unit test with no build tag, `*_integration_test.go` needs the
`integration` tag, and `*_e2e_test.go` needs the `e2e` tag.

The `conformance_*_test.go` files hold immutable tests that check this package against
github.com/ncruces/go-exiftool. The full suite runs them against this package, and
`go tool mage conformanceNcruces` runs them against ncruces; see [TESTING.md](TESTING.md).

Run the unit tests:

```bash
go test ./... -count=1
```

Run the full suite, as CI does:

```bash
go test -tags=integration,e2e -race ./... -count=1
```

The development tasks run with [Mage](https://magefile.org), which works the same on Linux, macOS,
Windows and FreeBSD and needs no install: `go tool mage testRace` runs the same suite, and
`go tool mage lint` runs golangci-lint. `go tool mage -l` lists every target, and
[TESTING.md](TESTING.md) describes them.

### Refreshing zeroperl

`go tool mage zeroperlUpdate` runs
[`internal/cmd/zeroperl-update`](internal/cmd/zeroperl-update/main.go), which builds zeroperl from
source and refreshes `internal/zeroperl/` and `embed/perl-core/`. By default it builds tag `v0.3.0`
of `github.com/lbe/zeroperl`. `-repo` takes another repository URL or path, and `-ref` another tag
or branch:

```bash
go run ./internal/cmd/zeroperl-update [-repo URL|PATH] [-ref TAG|BRANCH]
```

The host needs Go and git, and no container runtime. A build takes about an hour. The command:

1. Clones the zeroperl source and its submodules.
2. Runs zeroperl's `build.sh` for Perl 5.16.3 with no Perl library inside the module
   (`ZEROPERL_EMBED_PREFIX=false`). The build runs in a rungvx (gVisor) sandbox, where `docker.pl`
   stands in for docker.
3. Copies `zeroperl.wasm`, `LICENSE` and `THIRD_PARTY_NOTICES.md` into `internal/zeroperl/`.
4. Translates `zeroperl.wasm` with the latest wasm2go (`-embed -unsafe`) into `zeroperl.go` and
   `zeroperl.dat`, and runs gofmt on `zeroperl.go`.
5. Copies Perl's core modules into `embed/perl-core/5.16.3/` and compresses them with
   `cfsread-compress -codec=zstd -level=best`. It leaves out Perl's tests, which are the `.t` files
   and the `t/` directories, and the build's ExifTool files, because `dist.pl` installs ExifTool.

The guest finds the core modules at `/zeroperl/lib/5.16.3`, a directory in Perl's compiled-in
`@INC`. Do not edit `internal/zeroperl/` or `embed/perl-core/` by hand.

### Building the ExifTool prefix with `dist.pl`

`dist.pl` downloads, builds, minifies, tests and installs ExifTool into `embed/perl-wasi-prefix/`.

```bash
perl dist.pl --exiftool-version 13.56
```

It picks the version from the first of these that is set:

1. `--exiftool-version`
2. The `EXIFTOOL_VERSION` environment variable
3. The latest version listed on `https://exiftool.org/history.html`

`dist.pl` replaces the whole tree. Then copy the Perl files of this repository into it:

```bash
cp -r perl-wasi/lib/perl5/. embed/perl-wasi-prefix/lib/perl5/
```

`perl-wasi/lib/perl5/ExifToolWasm/windows_config` is the config file that makes ExifTool on Windows
spell file names and `FilePath` as native ExifTool does. Check a changed Perl file with `perltidy`
and with `perlcritic --severity 3`.

Then compress the tree in place with Zstandard:

```bash
go run github.com/lbe/cfsread/cmd/cfsread-compress -codec=zstd -level=best embed/perl-wasi-prefix
```

The command keeps file names. It skips files that are already compressed or that do not shrink, so
you can run it again safely. `exiftoolEvalWrapper` adds `lib/perl5` and `lib/perl5/wasm32-wasi` of
this tree to `@INC` when it runs ExifTool, and the package loads the ExifTool script from
`embed/perl-wasi-prefix/bin/exiftool`.

## Supported platforms

| OS      | Tested in CI                                      |
| ------- | ------------------------------------------------- |
| Linux   | amd64, on `ubuntu-latest`                         |
| macOS   | arm64, on `macos-latest`                          |
| Windows | amd64, on `windows-latest`                        |
| FreeBSD | 15.1 on amd64, in a QEMU virtual machine on Linux |

On Windows, ExifTool accepts the same paths as native ExifTool: relative paths with `\` or `/`,
absolute paths on any drive such as `D:\photos\a.jpg`, root-relative paths such as `\photos\a.jpg`,
UNC paths such as `\\nas\photos\a.jpg`, and long paths such as `\\?\C:\photos\a.jpg`. As on native
ExifTool for Windows, `SourceFile`, `Directory` and `FileName` spell an operand with `/` in place of
`\`, and `FilePath` is the full Windows path, such as `C:/photos/a.jpg`. The package passes a config
file, `ExifToolWasm/windows_config`, ahead of any `Config`, and the default `.ExifTool_config` still
loads when `Config` is empty. The guest reaches every drive that exists when the interpreter starts,
and every UNC share that the arguments name. A `Server` restarts its interpreter once when a command
names a drive or share that it cannot reach yet. [Known limitations](#known-limitations) lists the
remaining differences.

## Writing files

`Command` and `CommandContext` accept paths relative to the process working directory and absolute
host paths. ExifTool can write or overwrite any file the process can, with flags such as
`-overwrite_original` or `-o <outfile>`.

## Time zones

ExifTool reads and writes dates in the host's local time, as native ExifTool does. The guest follows
the rules of the C library that native Perl uses on Linux, macOS, FreeBSD and Windows:

- `TZ` means what it means to native Perl on the host. On Linux, `TZDIR` is read too.
- With `TZ` unset, Linux, macOS and FreeBSD use `/etc/localtime`, and Windows uses the system time
  zone.
- On Windows, as with native Perl, `TZ` takes the C runtime's form, such as `CST6CDT`. Zone names
  such as `America/Chicago` need zone files, which Windows does not have.
- `-api TimeZone=...` works as it does in native ExifTool.
- A `Server` reads `TZ` when it starts.

On other systems the guest uses UTC. zeroperl's
[LIMITATIONS.md](https://github.com/lbe/zeroperl/blob/main/LIMITATIONS.md) lists the remaining
differences from native Perl.

## Known limitations

- The guest resolves `..` after a symlink lexically, but native ExifTool follows the symlink first.
  Pass clean paths.
- On Linux, macOS and FreeBSD the embedded mounts hide host files under `/lib`, `/bin`, `/dev` and
  `/zeroperl/lib/5.16.3`. On Windows `\dev\null` and `\zeroperl\lib\5.16.3` on the working
  directory's drive are hidden.
- On Windows, the guest's Perl does not report `MSWin32` as its platform, so ExifTool does not
  extract Windows-only tags such as `FileCreateDate` and `FileAttributes`, and reports Unix-style
  tags such as `FileInodeChangeDate` instead.
- On Windows, a `-p` template that names `$ExifToolWasmCwd` or `$ExifToolWasmDrives` prints the
  parameters that the package passes to its config file.
- On Windows, NTFS alternate data streams such as `a.jpg:stream` are not supported. A relative path
  that starts with `.\` followed by a one-letter name and a colon, such as `.\c:stream`, is read as
  a path relative to the working directory of drive C.
- On Windows, the guest finds UNC shares only in the arguments themselves, not inside `-@` argument
  files. If a command names both `\\srv\share\x` and the root-relative path `\srv\share\x`, both
  resolve to the share.
- wasm2go-wasi-host lists its own limitations on each OS in its
  [Supported platforms](https://github.com/lbe/wasm2go-wasi-host#supported-platforms) section.
- A failed command returns a plain error, not an `*exec.ExitError`, so there is no `ExitCode()` or
  `Stderr` field. The error text includes stderr.
- The package keeps `Exec` for compatibility but ignores it. ExifTool always runs in-process.

## License

This package is under the MIT license; see [LICENSE](LICENSE). ExifTool and Perl are free software
under the same terms as Perl. zeroperl's license and its third-party notices, which cover Perl and
the libraries in the interpreter, are in [`internal/zeroperl/LICENSE`](internal/zeroperl/LICENSE)
and [`internal/zeroperl/THIRD_PARTY_NOTICES.md`](internal/zeroperl/THIRD_PARTY_NOTICES.md).
