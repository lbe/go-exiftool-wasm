# Architecture: go-exiftool-wasm

Package `exiftool` runs [ExifTool](https://exiftool.org/) in-process.
[zeroperl](https://github.com/lbe/zeroperl) compiles the Perl interpreter to WebAssembly, wasm2go
translates the module to native Go, and
[wasm2go-wasi-host](https://github.com/lbe/wasm2go-wasi-host) implements its WASI system calls.
ExifTool and Perl's core modules are embedded files that the guest reads through read-only mounts.
At run time there is no WASM interpreter, no host Perl and no `exiftool` binary.

## Goals and constraints

- No `os/exec` and no host `exiftool`. Everything ships inside the Go module.
- The public API matches `ncruces/go-exiftool`: `Command`, `CommandContext`, `NewServer`,
  `Server.Command`, `Server.Close`, `Server.Shutdown`, `Unmarshal`, and the package variables
  `Exec`, `Arg1` and `Config`. The package keeps `Exec` but ignores it.
- For the same arguments, stdout, `SourceFile` spellings and exit status should match native
  ExifTool. [Known limitations](#known-limitations) lists the exceptions.

## Layers

```mermaid
flowchart TB
  subgraph caller [Caller]
    API["Command / CommandContext<br/>NewServer / Server.Command"]
  end
  subgraph pkg [package exiftool]
    CMD["cmd.go<br/>one-shot eval"]
    SRV["server.go<br/>stay_open generations"]
    MODCFG["exiftool.go<br/>mount layout, module setup, eval"]
    WASI["wasi.go<br/>wasiState, proc_exit, stdio adapters"]
    IO["io.go / serverIO<br/>guestIO backends"]
    CFS["cachefs.go<br/>Zstandard + LRU over embed.FS"]
  end
  subgraph deps [Dependencies]
    ZP["internal/zeroperl<br/>wasm2go output + zeroperl.dat"]
    HOST["wasm2go-wasi-host<br/>WASI preview1 syscalls, preopens"]
    CFSR["lbe/cfsread"]
    EMB["embed/perl-wasi-prefix<br/>ExifTool (Zstandard)"]
    CORE["embed/perl-core<br/>Perl core modules (Zstandard)"]
  end

  API --> CMD
  API --> SRV
  CMD --> MODCFG
  SRV --> MODCFG
  MODCFG --> WASI
  MODCFG --> CFS
  WASI --> IO
  WASI --> HOST
  MODCFG --> ZP
  CFS --> CFSR
  CFS --> EMB
  CFS --> CORE
  ZP -. "WASI imports" .-> WASI
```

## Source files

| File                           | Responsibility                                                                                                                                 |
| ------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `init.go`                      | Package documentation; `Exec`, `Arg1`, `Config`                                                                                                |
| `cmd.go`                       | `Command`, `CommandContext`, `exitError`; one-shot eval and `-json` per-file error detection                                                   |
| `server.go`                    | `Server`, interpreter generations, `serverIO` (pipes, bounded stderr, framing), stay_open protocol, restart after I/O failure                  |
| `exiftool.go`                  | `go:embed` of the Perl trees, `perlFS`, argv prefix (`Arg1`/`Config`/charset), mount layout (`buildModuleConfig`), `newModuleAt`, `evalModule` |
| `wasi.go`                      | `wasiState` (embeds `wasihost.State`, holds the guest cwd), `exitPanic`, `cancelPanic`, stdin/stdout/stderr adapters                           |
| `hostpath*.go`                 | Per-OS mount names and wrapper setup; on Windows, volume mounts, the argument scan for volumes, and the Win32 path resolver (`pathMap`)        |
| `wasi_windows.go`              | Windows overrides of the ten `path_*` system calls, which translate each guest path through `pathMap`                                          |
| `tz*.go`                       | Guest time zone environment (`timeZoneEnv`); on Windows, the system zone from `GetTimeZoneInformation`                                         |
| `io.go`                        | `guestIO` interface and the in-memory `directIO` backend                                                                                       |
| `cachefs.go`                   | `cachedFS`: `fs.FS` wrapper that decompresses Zstandard files and caches them in an LRU, with `cfsread`                                        |
| `decode.go`                    | `Unmarshal` for line-oriented `Key: value` output                                                                                              |
| `internal/zeroperl`            | Generated wasm2go module (`zeroperl.go`, `zeroperl.dat`); never edited by hand                                                                 |
| `internal/cmd/zeroperl-update` | `go tool mage zeroperlUpdate`: builds zeroperl in a rungvx sandbox and refreshes `internal/zeroperl` and `embed/perl-core`                     |
| `dist.pl`                      | Builds and minifies ExifTool into `embed/perl-wasi-prefix`                                                                                     |
| `perl-wasi/lib/perl5`          | Perl files of this repository, copied into `embed/perl-wasi-prefix` after `dist.pl`; holds `ExifToolWasm/windows_config`                       |
| `magefiles/magefile.go`        | Mage targets for tests, lint, format, coverage, conformance and the zeroperl refresh                                                           |
| `internal/testutil`            | Test helpers (`Root`, `SampleJPEG`)                                                                                                            |

## Guest module

`newModuleAt` creates one guest instance in three steps:

1. `wasm2go.New(ws, ws)`. One `*wasiState` implements both the `env` and the
   `wasi_snapshot_preview1` imports.
2. `initWASIState` attaches the stdio adapters for the chosen `guestIO` and calls
   `wasihost.New(memFn, cfg)`. `memFn` reads `mod.Xmemory()` again on every system call, so guest
   memory can grow.
3. `mod.X_initialize()`.

To run ExifTool, the package calls `Xzeroperl_init` and then `Xzeroperl_eval` with
`exiftoolEvalWrapper`. That short Perl preamble turns on autoflush, changes to the host cwd, adds
`/lib/perl5` and `/lib/perl5/wasm32-wasi` to `@INC`, sets `$0`, and runs `/bin/exiftool` with `do`.
On Windows the two directories are `/:lib` and `/:bin` (see [Windows paths](#windows-paths)). The
package copies strings and the argv array into guest memory with `Xmalloc` and frees them with
`Xfree`.

**Time zone.** zeroperl keeps the guest on UTC unless `ZEROPERL_TZ_RULES` is set. `timeZoneEnv`
gives the guest an environment that makes its local time follow the host, as for native Perl:

- `ZEROPERL_TZ_RULES` names the rules of the host OS: `linux`, `darwin`, `freebsd` or `windows`
- `TZ` from the host, if it is set
- `TZDIR` from the host, on Linux only
- `ZEROPERL_TZ_WINDOWS`, on Windows only: the system zone from `GetTimeZoneInformation`

On Linux, macOS and FreeBSD the guest reads the host's zone files, such as `/etc/localtime`, through
the root preopen. The Windows rules read no files. `buildModuleConfig` reads the host environment
each time it builds a module, so a `Server` keeps the `TZ` of its generation's start.

**Exit model.** `wasiState.Xproc_exit` panics with `exitPanic{code}`. Each place that runs the guest
recovers that panic: `evalModule`, `initModule` and the Server evaluator goroutine. Any other panic
propagates. A `wasihost.State` is not safe for concurrent use, so one goroutine drives each module.

## Filesystem and mounts

```mermaid
flowchart LR
  subgraph guest [Guest paths]
    G_ROOT["/ (host paths)"]
    G_LIB["/lib (/:lib on Windows)"]
    G_BIN["/bin (/:bin on Windows)"]
    G_DEV["/dev"]
    G_CORE["/zeroperl/lib/5.16.3"]
  end
  subgraph hostside [Backing]
    HOST_ROOT["host / (writable)"]
    PERL["perlFS: embedded trees (read-only)"]
    NULL["devNullFS (read-only)"]
  end
  G_ROOT --> HOST_ROOT
  G_LIB --> PERL
  G_BIN --> PERL
  G_DEV --> NULL
  G_CORE --> PERL
```

`buildModuleConfig` in `exiftool.go` sets up these mounts, in this order. wasm2go-wasi-host numbers
preopens from fd 3 in the order they are added.

| Guest path                   | Kind                         | Backing                                                                   |
| ---------------------------- | ---------------------------- | ------------------------------------------------------------------------- |
| `guestLibDir`, `guestBinDir` | read-only `fs.FS`            | `perlFS()` subtrees; `/lib` and `/bin`, or `/:lib` and `/:bin` on Windows |
| `/`                          | writable host dir preopen    | host `/`, so a guest path is the same as the host path; on Windows, below |
| `/dev`                       | read-only `fs.FS`            | `devNullFS` (`/dev/null`)                                                 |
| `guestCoreLibDir`            | read-only `fs.FS`            | `perlFS()` subtree `perl-core/5.16.3`; `/zeroperl/lib/5.16.3` on every OS |
| `/work`                      | read-only `fs.FS` (optional) | `workFS` parameter; every current caller passes `nil`                     |
| `/:c`, `/:unc/server/share`  | writable host dir preopen    | Windows only: one per volume, such as `C:\` or `\\server\share\`          |

Perl's compiled-in `@INC` fixes `guestCoreLibDir`: Perl finds its core modules in
`/zeroperl/lib/5.16.3` and `/zeroperl/lib/5.16.3/wasm32-wasi` before `exiftoolEvalWrapper` runs. So
unlike `guestLibDir` and `guestBinDir`, it has no Windows-only name.

wasm2go-wasi-host resolves each guest path through the longest matching preopen, so the embedded
mounts take precedence over the root preopen for their prefixes. A writable host preopen confines
symlinks to its host root with `EvalSymlinks`. When the host root is `/`, every resolved path is
inside it, so the check never fails. Operands need no extra preopens.

**Embedded trees.** `perlFS()` is one `cachedFS` per process over `embed/`, with a 2000-entry LRU.
It serves `embed/perl-wasi-prefix` (ExifTool, from `dist.pl`) and `embed/perl-core` (Perl's core
modules, from `go tool mage zeroperlUpdate`). The binary stores the files Zstandard-compressed, and
`cachedFS` decompresses each one on its first read. `cachedFS` owns the Zstandard decoder and closes
it in `Close`; the process-wide `perlFS()` instance is never closed. README.md describes both
refresh procedures.

### Windows paths

On Linux, macOS and FreeBSD `guestRoot` returns `/` and the cwd unchanged, and nothing else is
needed. On Windows the guest must accept every path spelling that native ExifTool accepts, and
`SourceFile`, `Directory`, `FileName` and `FilePath` must match native ExifTool. Three parts do
this:

1. **Config file.** `configArgs` in `hostpath_windows.go` passes `-config` with
   `ExifToolWasm/windows_config` as the first arguments of every command and server, ahead of `Arg1`
   and `Config`, because ExifTool reads `-config` only there. `configParamArgs` adds two
   `-userParam` arguments after `Config`: `ExifToolWasmCwd`, the host working directory, and
   `ExifToolWasmDrives`, each drive's current directory. The file, an ordinary ExifTool config file
   whose source is `perl-wasi/lib/perl5/ExifToolWasm/windows_config`, reads them from `@ARGV` when
   ExifTool loads it. It makes `Image::ExifTool::IsPC` return 1, so ExifTool converts `\` to `/` in
   file names as it does on Windows. It points `Cwd::abs_path`, the source of `FilePath`, at a
   function that gives what native ExifTool's `WindowsLongPath` gives through `GetFullPathNameW`.
   When the caller gave no `Config`, it adds the default `.ExifTool_config` back to
   `@Image::ExifTool::configFiles`, because ExifTool skips the default whenever `-config` is given.
   The file depends on these three ExifTool names, and the Windows tests fail if one changes.
2. **Volume mounts.** `hostVolumes` mounts the working directory's volume, every drive letter that
   exists, and every UNC share that the arguments name, each at a guest path with a colon. No
   Windows path can produce such a name. The embedded Perl tree also uses colon names, `/:lib` and
   `/:bin`, so host directories named `lib` and `bin` stay reachable.
3. **Path translation.** wasi-libc puts the guest cwd in front of a relative path and strips the
   leading slashes of an absolute one before a call reaches the host. `C:\x\a.jpg` arrives as
   `<cwd>/C:\x\a.jpg`, and `\\srv\share\a.jpg`, after ExifTool's conversion, as `srv/share/a.jpg`.
   The `path_*` overrides in `wasi_windows.go` pass every call on the `/` preopen, and every call on
   `/dev` except `/dev/null`, to `pathMap`. `resolveGuestPath` finds where the caller's path begins,
   parses it with the Win32 rules, and the override calls `wasihost.State` with the volume's fd and
   the path below its root, written into a guest scratch buffer that `newPathMap` reserves. A
   collapsed UNC path maps to a share only when that share has a mount. The host never resolves a
   path through its root preopen on Windows.

`guestRoot` still maps the working directory to the guest cwd. The root preopen is the volume of the
working directory, and the guest cwd is the rest of the path with `/` separators. A `Server` keeps
that cwd for its lifetime, as a native `-stay_open` exiftool process keeps its own. Its generation
records the volumes it mounts, and `Server.Command` restarts the generation once when its arguments
name a drive or share that has no mount. `TestInterceptedPathCalls` fails if `wasihost.State` gains
a `path_*` method that `wasiState` does not override.

### Known limitations

- The guest resolves `..` after a symlink lexically, but native ExifTool follows the symlink first.
  Pass clean paths.
- On Linux, macOS and FreeBSD the embedded mounts hide host files under `/lib`, `/bin`, `/dev` and
  `/zeroperl/lib/5.16.3`. On Windows `\dev\null` and `\zeroperl\lib\5.16.3` on the working
  directory's drive are hidden.
- On Windows, the guest's `$^O` is not `MSWin32`, so ExifTool skips Windows-only tags such as
  `FileCreateDate` and `FileAttributes`.
- On Windows, NTFS alternate data streams are not supported. wasi-libc strips a leading `./`, so
  `.\c:stream` is read as the drive-relative path `C:stream`.
- On Windows, the argument scan does not see paths inside `-@` argument files. A UNC share named
  only there has no mount unless an earlier argument named it.
- A failed command returns a plain error, not an `*exec.ExitError`, so there is no `ExitCode()` or
  `Stderr` field. The error text includes stderr.
- The package keeps `Exec` for compatibility but ignores it. ExifTool always runs in-process.

## I/O

```mermaid
classDiagram
  class guestIO {
    <<interface>>
    ReadStdin(buf) (int, error)
    WriteStdout(buf) (int, error)
    WriteStderr(buf) (int, error)
    CloseStdin()
    CloseAll()
  }
  class directIO {
    StdinR io.Reader
    StdoutB *bytes.Buffer
    StderrB *bytes.Buffer
  }
  class serverIO {
    stdin/stdout os.Pipe pairs
    stderrB bounded to 64 KiB
    stderrPending framing matcher
    stderrReady chan
    stopped atomic.Bool
  }
  guestIO <|.. directIO
  guestIO <|.. serverIO
```

- `directIO` serves one-shot commands. It reads stdin from the caller's reader and keeps stdout and
  stderr in memory.
- `serverIO` serves stay_open. Stdin and stdout are `os.Pipe` pairs. A fixed-size prefix buffer
  matches stderr bytes against the ready token, so it finds a token split across writes, even after
  the payload has passed its 64 KiB cap. A complete token signals `stderrReady`.
- The stdio adapters in `wasi.go` turn EOF, a closed pipe or a stopped `serverIO` into
  `exitPanic{0}`. A stay_open evaluator therefore exits at its next host I/O call instead of looping
  in ExifTool's poll loop. One-shot stdin behaves like any `io.Reader`.

## One-shot flow

```mermaid
sequenceDiagram
  participant C as Caller
  participant Cmd as commandEvalModule
  participant M as newModuleAt / evalModule
  participant G as zeroperl guest
  C->>Cmd: Command(stdin, args...)
  Cmd->>M: newModuleAt(directIO, cwd, nil)
  Cmd->>M: evalModule(commandArgs(args))
  M->>G: zeroperl_init, zeroperl_eval(wrapper, argv)
  G-->>M: proc_exit(code) as exitPanic
  M-->>Cmd: stdout, or exitError{code, stderr}
  Cmd-->>C: stdout / error
```

`cmd.go` turns the guest's result into a return value by these rules:

- Exit 0 returns stdout and a nil error, even if ExifTool wrote warnings to stderr. If `-json`
  output has a per-file `Error` field, it returns `exitError{Code: 1}`, as native ExifTool's exit
  status would.
- A non-zero exit returns the captured stdout and `exitError{Code, Msg}`, where `Msg` includes
  stderr.

`CommandContext` returns `ctx.Err()` without starting the guest if `ctx` is already done. During a
run, `wasiState` checks `ctx` in `nanosleep`, `fd_read` and `fd_write`. Once `ctx` is done, the next
such call panics with `cancelPanic`, and `CommandContext` returns the stdout written so far and
`ctx.Err()`. Guest code that makes none of those calls runs until it makes one. A `Server` uses
`context.Background()`. Each call pays the full interpreter start-up cost, about 0.3 s. `Server`
exists to pay it once.

## Server (stay_open)

`NewServer` builds this argv:

```text
[configArgs] [Arg1] [-config Config] [configParamArgs] -stay_open true -@ - -common_args -echo4 {ready<boundary>} -charset filename=utf8 <commonArg...>
```

It then starts a generation. A generation is a module, its `wasiState`, a `serverIO`, a stdout
scanner, and an evaluator goroutine that runs `zeroperl_eval`. The goroutine recovers `exitPanic`,
closes its pipe ends, drops its module references and closes `evalDone`. It never touches `Server`.

```mermaid
sequenceDiagram
  participant C as Caller
  participant S as Server.Command
  participant P as pipes (serverIO)
  participant E as evaluator goroutine
  C->>S: Command(args...)
  S->>P: write argv lines + "-execute<boundary>"
  P->>E: ExifTool reads -@ - from stdin
  E->>P: stdout payload + "{ready<boundary>}"
  E->>P: stderr diagnostics + "{ready<boundary>}" (-echo4)
  S->>P: scan stdout frame (splitReadyToken)
  S->>P: wait stderrReady, takeStderr
  S-->>C: stdout, or error (stderr text / overflow)
```

```mermaid
stateDiagram-v2
  [*] --> Running: NewServer / start()
  Running --> Running: Command OK
  Running --> Restarting: I/O failure or evaluator exit
  Restarting --> Running: forceStop, join evalDone, start()
  Restarting --> Failed: start() error (restartErr)
  Failed --> Failed: Command returns restartErr
  Running --> Done: Shutdown (-stay_open false, join)
  Running --> Done: Close (forceStop, no join)
  Failed --> Done: Shutdown / Close
  Done --> [*]
```

Concurrency and lifecycle rules:

- `cmdMtx` serializes `Command` and `Shutdown`. `srvMtx` guards `done`, `generation` and restart.
- A restart force-stops the old generation and waits for its `evalDone` before it starts the
  replacement, so two evaluators never run at once.
- `Shutdown` sends `-stay_open false`, closes stdin and waits for the evaluator. `Close` marks the
  server done and closes the pipes without waiting. The evaluator exits at its next host I/O call.
- Callers must not call `Close` or `Shutdown` while a `Command` is running. A second `Close`
  succeeds. A second `Shutdown` fails, and so does any command after either one.

## Tests and tooling

See [TESTING.md](TESTING.md). The file suffix and build tag mark each test kind: `*_test.go` for
unit tests, `*_integration_test.go` with `integration`, and `*_e2e_test.go` with `e2e`. CI runs all
of them under `-race` on Linux, macOS, Windows and FreeBSD, and golangci-lint runs with both tags
and again with `ncruces`. README.md describes how to rebuild the embedded tree with `dist.pl` and
`cfsread-compress`. The immutable conformance suite, `conformance_*_test.go`, runs the same
public-API tests against this package (`integration` tag) and against ncruces/go-exiftool (`ncruces`
tag).
