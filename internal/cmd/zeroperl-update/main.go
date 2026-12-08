// Command zeroperl-update builds zeroperl from source and refreshes
// internal/zeroperl and embed/perl-core: the zeroperl module (Perl 5.16.3, no
// Perl library inside, full shrink), Perl's core modules, and zeroperl's
// license and third-party notices. It translates the module to Go with the
// latest wasm2go and compresses the core modules with Zstandard.
//
// zeroperl's build.sh and Dockerfile run unchanged in a rungvx (gVisor)
// sandbox, with docker.pl standing in for docker. The host needs Go and git,
// and no container runtime. The source goes into the sandbox and the build
// output comes out as tar streams, so the sandbox mounts no host directory.
//
// Run it from the repository:
//
//	go run ./internal/cmd/zeroperl-update [-repo URL|PATH] [-ref TAG|BRANCH]
package main

import (
	"context"
	"flag"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

const perlVersion = "5.16.3"

// moduleFiles are the build outputs copied into internal/zeroperl.
var moduleFiles = []string{"zeroperl.wasm", "LICENSE", "THIRD_PARTY_NOTICES.md"}

func main() {
	repo := flag.String("repo", "https://github.com/lbe/zeroperl.git", "zeroperl repository `URL or path`")
	ref := flag.String("ref", "v0.3.0", "zeroperl `tag or branch` to build")
	flag.Parse()
	if err := run(*repo, *ref); err != nil {
		fmt.Fprintln(os.Stderr, "zeroperl-update:", err)
		os.Exit(1)
	}
}

func run(repo, ref string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	top, err := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return fmt.Errorf("find the repository root: %w", err)
	}
	if err = os.Chdir(strings.TrimSpace(string(top))); err != nil {
		return err
	}

	stage, err := os.MkdirTemp("", "zeroperl-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	rungvx, err := installRungvx(ctx, stage)
	if err != nil {
		return err
	}
	src := filepath.Join(stage, "zeroperl")
	if err = command(ctx, "git", "clone", "--quiet", "--depth", "1", "--branch", ref,
		"--recurse-submodules", "--shallow-submodules", repo, src); err != nil {
		return err
	}
	files, err := trackedFiles(ctx, src)
	if err != nil {
		return err
	}
	out := filepath.Join(stage, "out")
	if err = os.Mkdir(out, 0o755); err != nil {
		return err
	}
	if err = build(ctx, rungvx, src, files, out); err != nil {
		return err
	}
	return install(ctx, out)
}

// install puts the build output in place, translates the module to Go and
// compresses the core modules.
func install(ctx context.Context, out string) error {
	for _, name := range moduleFiles {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join("internal", "zeroperl", name), b, 0o644); err != nil {
			return err
		}
	}
	goFile := filepath.Join("internal", "zeroperl", "zeroperl.go")
	if err := command(ctx, "go", "run", "github.com/ncruces/wasm2go@latest", "-embed", "-unsafe",
		"-pkg", "wasm2go", "-o", goFile, filepath.Join("internal", "zeroperl", "zeroperl.wasm")); err != nil {
		return err
	}
	if err := formatFile(goFile); err != nil {
		return err
	}

	core := filepath.Join("embed", "perl-core", perlVersion)
	if err := os.RemoveAll(core); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(core), 0o755); err != nil {
		return err
	}
	if err := os.CopyFS(core, os.DirFS(filepath.Join(out, coreDir))); err != nil {
		return err
	}
	return command(ctx, "go", "run", "github.com/lbe/cfsread/cmd/cfsread-compress",
		"-codec=zstd", "-level=best", core)
}

func formatFile(name string) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	b, err = format.Source(b)
	if err != nil {
		return fmt.Errorf("format %s: %w", name, err)
	}
	return os.WriteFile(name, b, 0o644)
}

// command runs name with args, its output going to stderr.
func command(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}
