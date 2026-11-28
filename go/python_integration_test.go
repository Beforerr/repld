package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Beforerr/repld/go/python"
	"github.com/stretchr/testify/require"
)

func pythonTestDaemon(t *testing.T) (socketPath, pythonExe string) {
	t.Helper()
	pythonExe, err := exec.LookPath(python.Adapter{}.DefaultExe())
	if err != nil {
		t.Skipf("%s not installed", python.Adapter{}.DefaultExe())
	}
	return sharedDaemon(t), pythonExe
}

func TestPythonAdapter(t *testing.T) {
	socketPath, _ := pythonTestDaemon(t)

	cwd, err := os.Getwd()
	require.NoError(t, err)

	res := repldOK(t, socketPath, cwd, "python3", "-c", `print(21 * 2)`)
	require.Equal(t, "42\n", res.stdout)
	require.Empty(t, res.stderr)

	repldOK(t, socketPath, cwd, "python3", "-c", `z = 7`)
	res = repldOK(t, socketPath, cwd, "python3", "-c", `print(z * 3)`)
	require.Equal(t, "21\n", res.stdout)

	res = repldErr(t, socketPath, cwd, "python3", "-c", `raise ValueError("boom")`)
	require.Contains(t, res.stderr, "boom")
}

func TestPythonSessionsAreKeyedByInterpreter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinked executable test is unix-only")
	}
	socketPath, pythonExe := pythonTestDaemon(t)

	tmp := t.TempDir()
	pyA := filepath.Join(tmp, "python-a")
	pyB := filepath.Join(tmp, "python-b")
	wrapper := []byte(fmt.Sprintf("#!/bin/sh\nexec %q \"$@\"\n", pythonExe))
	require.NoError(t, os.WriteFile(pyA, wrapper, 0755))
	require.NoError(t, os.WriteFile(pyB, wrapper, 0755))
	cwd := sessionCwd(t)

	send := func(exe, code string) cliResult {
		return repldOK(t, socketPath, cwd, exe, "-c", code)
	}
	send(pyA, `x = "a"`)
	send(pyB, `x = "b"`)
	require.Equal(t, "a\n", send(pyA, `print(x)`).stdout)
	require.Equal(t, "b\n", send(pyB, `print(x)`).stdout)
}

// The daemon outlives the shell that started it; sessions must still see the
// calling client's PATH and env, as a directly launched interpreter would.
func TestSessionUsesClientEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script interpreter wrapper is unix-only")
	}
	socketPath, pythonExe := pythonTestDaemon(t)

	bin := t.TempDir()
	wrapper := fmt.Sprintf("#!/bin/sh\nREPLD_VIA_WRAPPER=1 exec %q \"$@\"\n", pythonExe)
	require.NoError(t, os.WriteFile(filepath.Join(bin, "python3"), []byte(wrapper), 0755))
	env := append(os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"REPLD_CLIENT_MARK=client",
	)

	res := repldCLIEnv(t, socketPath, sessionCwd(t), env, "python3", "-c",
		`import os; print(os.environ.get("REPLD_VIA_WRAPPER"), os.environ.get("REPLD_CLIENT_MARK"))`)
	require.NoErrorf(t, res.err, "stderr:\n%s", res.stderr)
	require.Equal(t, "1 client\n", res.stdout)
}

func TestPythonFileEvalArgsAndState(t *testing.T) {
	socketPath, _ := pythonTestDaemon(t)

	cwd := sessionCwd(t)
	script := filepath.Join(cwd, "script.py")
	require.NoError(t, os.WriteFile(script, []byte(`import sys
print(",".join(sys.argv[1:]))
marker = "v1"
`), 0644))

	res := repldOK(t, socketPath, cwd, python.Adapter{}.DefaultExe(), script, "a", "b")
	require.Equal(t, "a,b\n", res.stdout)
	check := repldOK(t, socketPath, cwd, python.Adapter{}.DefaultExe(), "-c", "print(marker)")
	require.Equal(t, "v1\n", check.stdout)
	argvCheck := repldOK(t, socketPath, cwd, python.Adapter{}.DefaultExe(), "-c", "import sys; print(sys.argv)")
	require.NotContains(t, argvCheck.stdout, "script.py")
}

func TestPythonEvalStdinIsEOF(t *testing.T) {
	socketPath, pythonExe := pythonTestDaemon(t)
	cwd := sessionCwd(t)

	// A read of stdin (own or a child's) must not consume the protocol stream.
	res := repldOK(t, socketPath, cwd, pythonExe, "-c", `import subprocess, sys
print(repr(sys.stdin.read()))
child = subprocess.run([sys.executable, "-c", "import sys; print(repr(sys.stdin.read()))"], capture_output=True, text=True)
print(child.stdout.strip())
try:
    input()
except EOFError:
    print("EOF")`)
	require.Equal(t, "''\n''\nEOF\n", res.stdout)
	res = repldOK(t, socketPath, cwd, pythonExe, "-c", "print(2)")
	require.Equal(t, "2\n", res.stdout)
}

func TestCLIPythonEvalDoesNotLeakInteractivePrompts(t *testing.T) {
	socketPath, _ := pythonTestDaemon(t)

	res := repldOK(t, socketPath, "", "python3", "-c", "x=1")
	require.Empty(t, res.stdout)
	require.Empty(t, res.stderr)
}

func TestCLIPythonMissingScriptBehavesLikeInteractiveInterpreter(t *testing.T) {
	socketPath, _ := pythonTestDaemon(t)
	cwd := sessionCwd(t)

	repldOK(t, socketPath, cwd, "python3", "-c", "pass")
	res := repldErr(t, socketPath, cwd, "python3", "x=1")
	require.Contains(t, res.stderr, "FileNotFoundError")
	require.Contains(t, res.stderr, "No such file")
}

func TestPythonTracebackLineNumbers(t *testing.T) {
	socketPath, _ := pythonTestDaemon(t)

	cwd, err := os.Getwd()
	require.NoError(t, err)

	// Error on line 3; traceback must say line 3.
	resp := sendRequest(t, socketPath, protocolRequest{
		Action: "eval",
		Lang:   "python",
		Code:   "x = 1\ny = 2\nraise ValueError('line3error')",
		Cwd:    cwd,
	})
	require.Contains(t, resp.Error, "line3error")
	require.Contains(t, resp.Error, "line 3")
}
