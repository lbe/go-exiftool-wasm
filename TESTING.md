# Testing

Build tags add files to the default set. Untagged tests always compile, and `-tags=integration,e2e`
adds the integration and e2e files.

## Tags

| Tag               | Command                               | What runs                                                                       |
| ----------------- | ------------------------------------- | ------------------------------------------------------------------------------- |
| _(none)_          | `go test ./...`                       | Unit tests only, with no Perl or WASM                                           |
| `integration`     | `go test -tags=integration ./...`     | Unit and integration tests, and the conformance suite against this package      |
| `integration,e2e` | `go test -tags=integration,e2e ./...` | Unit, integration and e2e tests, and the conformance suite against this package |
| `ncruces`         | `go test -tags=ncruces .`             | Unit tests, and the conformance suite against github.com/ncruces/go-exiftool    |

## File naming

The file name suffix names the test kind and must match the build tag.

| Kind        | File name                       | Build tag                |
| ----------- | ------------------------------- | ------------------------ |
| Unit        | `<subject>_test.go`             | _(none)_                 |
| Integration | `<subject>_integration_test.go` | `//go:build integration` |
| E2e         | `<subject>_e2e_test.go`         | `//go:build e2e`         |

`<subject>` names the source file or behavior under test. For example, `cmd_integration_test.go`
tests `cmd.go` by running the guest. `cachefs_metrics_test.go` has no build tag and no `Test`
functions. It holds shared test fixtures.

The conformance suite files, `conformance_*_test.go`, follow their own rules; see Conformance suite.

## Local commands

```bash
go test ./... -count=1
go test -tags=integration,e2e ./... -count=1
go test -tags=integration,e2e -race ./... -count=1
```

[Mage](https://magefile.org) runs the same commands on every OS. Go fetches the Mage version that
`go.mod` pins, so there is nothing to install. Run the targets from the repository root:

| Command                           | What it does                                                       |
| --------------------------------- | ------------------------------------------------------------------ |
| `go tool mage -l`                 | Lists the targets                                                  |
| `go tool mage test`               | Runs the unit tests                                                |
| `go tool mage testAll`            | Runs the unit, integration and e2e tests                           |
| `go tool mage testRace`           | Runs what CI runs: `testAll` under `-race`, without the test cache |
| `go tool mage cover`              | Runs the full suite with coverage and writes `coverage.html`       |
| `go tool mage conformanceNcruces` | Runs the conformance suite against github.com/ncruces/go-exiftool  |
| `go tool mage lint`               | Runs golangci-lint with the default tags and with `ncruces`        |
| `go tool mage format`             | Runs gofmt, goimports and Prettier                                 |
| `go tool mage zeroperlUpdate`     | Rebuilds zeroperl from source; see README.md                       |
| `go tool mage clean`              | Removes the coverage files                                         |

Put extra `go test` flags in `GOFLAGS`, such as `GOFLAGS=-v go tool mage test`. `lint` needs
golangci-lint on `PATH`, and `format` needs goimports and Node.js for `npx`.

Tab completion needs a `mage` binary on `PATH`. The shell completes the command you type, which is
`go` in `go tool mage`, and `go tool` runs Mage from the build cache, so the path that
`mage -install` records can disappear. Install the Mage version that `go.mod` pins, and its
completion, once from the repository root:

```bash
go install github.com/magefile/mage
mage -install bash  # or zsh, fish, powershell
```

Then `mage <Tab>` completes the targets, and `mage testRace` runs the same target as
`go tool mage testRace`. Run `go install` again when `go.mod` changes the Mage version.

The benchmarks need the integration tag and take a long time:

```bash
go test -tags=integration -bench=. -run=^$ -timeout 30m
```

## CI

GitHub Actions runs the full suite under `-race` with coverage on every push to `dev` and `main`, on
every pull request to `main`, and on every `v*` tag:

```bash
go test -tags=integration,e2e -race ./... -count=1 -timeout 30m \
  -coverprofile=coverage.out \
  -coverpkg=github.com/lbe/go-exiftool-wasm,github.com/lbe/go-exiftool-wasm/internal/testutil
```

The suite runs on `ubuntu-latest`, `macos-latest` and `windows-latest`, and in a FreeBSD 15.1 VM
under QEMU on `ubuntu-latest`. The FreeBSD job runs it without coverage and with a 60-minute
timeout. A push to `dev` is the development check. A push to `main` runs the same jobs. A `v*` tag,
or a manual run given an existing tag, also publishes a GitHub release once every test job passes.

Windows checks out with `core.autocrlf false`, because `TestConformanceFilesUnchanged` hashes the
files byte for byte.

Coverage leaves out `internal/zeroperl`, the generated wasm2go output. The Linux job runs
`go tool mage conformanceNcruces` and then uploads the report to
[Codecov](https://codecov.io/gh/lbe/go-exiftool-wasm). Only Linux runs the ncruces conformance
suite, because ncruces/go-exiftool runs a native `exiftool`, and on Windows Go cannot run the
extensionless Perl script that `conformanceNcruces` installs.

## Conformance suite

The conformance suite checks this package against github.com/ncruces/go-exiftool v0.4.2. It is the
`conformance_*_test.go` files in package `exiftool_test`, and it uses only the public API. The same
tests run against both implementations:

```bash
go tool mage testAll             # this package (also go tool mage testRace)
go tool mage conformanceNcruces  # github.com/ncruces/go-exiftool and the exiftool on $PATH
```

`conformance_target_inprocess_test.go` (`integration`, not `ncruces`) and
`conformance_target_ncruces_test.go` (`ncruces`) select the implementation under test. ncruces runs
the `exiftool` found on `$PATH`. When there is none, `go tool mage conformanceNcruces` installs
ExifTool 13.55 into `testdata/conformance/dist` first. On Windows ncruces needs an `exiftool.exe` on
`PATH`, because Go cannot run the Perl script that the target installs.

A test that fails against ncruces is wrong. A test that fails only against this package is a
deviation to fix. A test that skips in the default run is a divergence the owner has approved.

The suite is immutable. `testdata/conformance/MANIFEST.sha256` lists its files: the
`conformance_*_test.go` files other than `conformance_guard_test.go`, everything under
`testdata/conformance/` other than `dist`, and the shared `testdata/sample*` files it reads.
`TestConformanceFilesUnchanged` fails if a listed file changes or goes missing, or an unlisted
conformance file appears. A change needs the owner's approval, a regenerated manifest and a new
`conformanceManifestSHA256` in `conformance_guard_test.go`.

## Where to add tests

- Put pure Go logic, with no guest and no subprocess, in an untagged `<subject>_test.go`. Use
  table-driven tests when inputs repeat.
- Put tests that run the guest in `<subject>_integration_test.go` with `//go:build integration`.
  That covers `Command`, WASI, mounts, Server internals and lifecycle, and tests that run the `go`
  toolchain as a subprocess.
- Put tests of public Server and stay_open behavior in `<subject>_e2e_test.go` with
  `//go:build e2e`.

[`internal/testutil`](internal/testutil/) has the shared helpers `Root` and `SampleJPEG`.
[`helpers_integration_test.go`](helpers_integration_test.go) has the integration helpers, and
[`eval_integration_test.go`](eval_integration_test.go) runs arbitrary Perl in the guest.

Do not add meta-tests that check whether strings exist in other test sources. Test behavior instead.
