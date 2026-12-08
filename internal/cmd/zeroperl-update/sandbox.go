package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	gvxVersion = "v0.33.10002026113000"
	// image is the first FROM in zeroperl's Dockerfile. docker.pl checks that
	// they match.
	image = "debian:trixie-slim"
	// volume holds the sandbox root, which otherwise lives in memory.
	volume = "go-exiftool-wasm-zeroperl-build"
)

// installRungvx installs rungvx into dir and returns its path. On macOS it
// signs the binary with the entitlement Hypervisor.framework requires.
func installRungvx(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", "install", "z.gfire.dev/gvx/cmd/rungvx@"+gvxVersion)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOBIN="+dir)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("install rungvx: %w", err)
	}
	bin := filepath.Join(dir, "rungvx")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if runtime.GOOS == "darwin" {
		modcache, err := exec.CommandContext(ctx, "go", "env", "GOMODCACHE").Output()
		if err != nil {
			return "", fmt.Errorf("go env GOMODCACHE: %w", err)
		}
		entitlements := filepath.Join(strings.TrimSpace(string(modcache)), "z.gfire.dev", "gvx@"+gvxVersion, "entitlements.plist")
		if err := command(ctx, "codesign", "--sign", "-", "--force", "--entitlements", entitlements, bin); err != nil {
			return "", err
		}
	}
	return bin, nil
}

// build runs zeroperl's build.sh in a rungvx sandbox and extracts its output
// into out. The sandbox root is a volume that build removes before and after
// the run.
func build(ctx context.Context, rungvx, src string, files []sourceFile, out string) (err error) {
	// A volume left by a killed run, if any. A missing volume is the usual case.
	_ = exec.CommandContext(ctx, rungvx, "volume", "rm", volume).Run()
	defer func() {
		if b, rmErr := exec.Command(rungvx, "volume", "rm", volume).CombinedOutput(); rmErr != nil {
			fmt.Fprintf(os.Stderr, "zeroperl-update: remove volume %s: %v: %s\n", volume, rmErr, b)
		}
	}()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, rungvx, "run", "-rootfs-volume", volume,
		"-e", "GVX_IMAGE="+image, "-e", "PERL_VERSION="+perlVersion, "-e", "ZEROPERL_EMBED_PREFIX=false",
		image, "sh", "-ec", "mkdir /src && tar -C /src -xf - && exec sh /src/guest.sh")
	cmd.Stderr = os.Stderr
	// Let rungvx stop the sandbox before it is killed.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 30 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start rungvx: %w", err)
	}

	sent := make(chan error, 1)
	go func() {
		err := writeSource(stdin, src, files)
		if closeErr := stdin.Close(); err == nil {
			err = closeErr
		}
		sent <- err
	}()

	extractErr := extractOutput(stdout, out)
	if extractErr != nil {
		cancel()
	} else {
		_, extractErr = io.Copy(io.Discard, stdout)
	}
	runErr := cmd.Wait()
	sendErr := <-sent
	if runErr != nil {
		// A failed build sends no output, and a bad output stops the sandbox,
		// so either error may be the cause.
		return errors.Join(fmt.Errorf("sandbox build: %w", runErr), extractErr)
	}
	if sendErr != nil {
		return fmt.Errorf("send the zeroperl source: %w", sendErr)
	}
	return extractErr
}
