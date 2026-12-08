//go:build integration

package exiftool

import (
	"encoding/binary"
	"fmt"
	"os"
)

// scriptPreamble returns the Perl that evalTestPerl puts before a test script.
// It turns on autoflush for STDOUT and STDERR, restores the default output
// handle and changes to the guest path cwd. ExifTool runs use
// exiftoolEvalWrapper instead.
func scriptPreamble(cwd string) string {
	return "BEGIN { my $old = select(STDOUT); $| = 1; select(STDERR); $| = 1; select($old); chdir " + perlQuote(cwd) + " or die $!; }\n"
}

// evalTestPerl runs script in a new zeroperl module, after scriptPreamble, and
// returns its stdout. args become @ARGV. The guest reaches host paths through
// the root preopen.
func evalTestPerl(script string, args ...string) (stdout []byte, err error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	guestIO := newDirectIO(nil)
	mod, ws, err := newModuleAt(guestIO, cwd, nil, hostVolumes(cwd, args))
	if err != nil {
		return nil, err
	}

	defer func() {
		if r := recover(); r != nil {
			if ep, ok := r.(exitPanic); ok {
				if ep.code == 0 {
					if dio, ok := ws.guestIO.(*directIO); ok {
						stdout = append([]byte(nil), dio.StdoutB.Bytes()...)
					}
					return
				}
				stdout = guestStdoutOnExit(ws.guestIO)
				stderrStr := ""
				if dio, ok := ws.guestIO.(*directIO); ok {
					stderrStr = dio.StderrB.String()
				}
				err = &exitError{
					Code: int(ep.code),
					Msg:  fmt.Sprintf("perl exit %d\nstderr: %s", ep.code, stderrStr),
				}
			} else {
				panic(r)
			}
		}
	}()

	rc := mod.Xzeroperl_init()
	if rc != 0 {
		return nil, fmt.Errorf("zeroperl_init returned %d", rc)
	}

	mem := ws.mem()
	fullScript := scriptPreamble(ws.cwd) + script
	scriptPtr := mod.Xmalloc(int32(len(fullScript) + 1))
	copy(mem[scriptPtr:], fullScript)
	mem[scriptPtr+int32(len(fullScript))] = 0
	defer mod.Xfree(scriptPtr)

	argPtrs := make([]int32, len(args))
	for i, arg := range args {
		b := append([]byte(arg), 0)
		argPtrs[i] = mod.Xmalloc(int32(len(b)))
		copy(mem[argPtrs[i]:], b)
	}
	defer func() {
		for _, p := range argPtrs {
			mod.Xfree(p)
		}
	}()

	var argvPtr int32
	if len(argPtrs) > 0 {
		argvPtr = mod.Xmalloc(int32(len(argPtrs) * 4))
		for i, p := range argPtrs {
			binary.LittleEndian.PutUint32(mem[argvPtr+int32(i*4):], uint32(p))
		}
		defer mod.Xfree(argvPtr)
	}

	mod.Xzeroperl_eval(scriptPtr, 1, int32(len(args)), argvPtr)
	if dio, ok := ws.guestIO.(*directIO); ok {
		stdout = append([]byte(nil), dio.StdoutB.Bytes()...)
	}
	return stdout, nil
}
