package cli

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func shellBin(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skip(name + " not installed")
	}
	return path
}

func evalInit(t *testing.T, shell, bin string, args []string) (string, error) {
	t.Helper()
	script := captureInitScript(t, shell)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "IRIS_INIT="+script)
	out, err := cmd.CombinedOutput()
	text := string(out)
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("%s init script timed out:\n%s", shell, text)
	}
	return text, err
}

func assertNoBadFD(t *testing.T, text string) {
	t.Helper()
	if strings.Contains(text, "Bad file descriptor") || strings.Contains(text, "bad file number") {
		t.Fatalf("IRIS_FD produced a bad file descriptor error:\n%s", text)
	}
}

func assertLine(t *testing.T, text, want string) {
	t.Helper()
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) == want {
			return
		}
	}
	t.Fatalf("output missing %q:\n%s", want, text)
}

// A nested shell on the same tty inherits IRIS_FD without the descriptor.
// The prompt hook then writes to it and the shell reports a bad fd.
func TestStaleIrisFDDoesNotInstallHook(t *testing.T) {
	const body = `
unset PROMPT_COMMAND
export IRIS_PID=99999
export IRIS_FD=99
export IRIS_TTY=$(tty 2>/dev/null)
eval "$IRIS_INIT"
`

	t.Run("bash", func(t *testing.T) {
		bin := shellBin(t, "bash")
		text, err := evalInit(t, "bash", bin, []string{"--noprofile", "--norc", "-c", body + `
if declare -F _iris_precmd >/dev/null; then echo HOOK_INSTALLED; else echo HOOK_SKIPPED; fi
$PROMPT_COMMAND
echo OK
`})
		assertNoBadFD(t, text)
		assertLine(t, text, "HOOK_SKIPPED")
		assertLine(t, text, "OK")
		if err != nil {
			t.Fatalf("bash init script failed: %v\n%s", err, text)
		}
	})

	t.Run("zsh", func(t *testing.T) {
		bin := shellBin(t, "zsh")
		text, err := evalInit(t, "zsh", bin, []string{"-f", "-c", body + `
if whence -w _iris_precmd >/dev/null 2>&1; then echo HOOK_INSTALLED; _iris_precmd; else echo HOOK_SKIPPED; fi
echo OK
`})
		assertNoBadFD(t, text)
		assertLine(t, text, "HOOK_SKIPPED")
		assertLine(t, text, "OK")
		if err != nil {
			t.Fatalf("zsh init script failed: %v\n%s", err, text)
		}
	})

	t.Run("fish", func(t *testing.T) {
		bin := shellBin(t, "fish")
		text, err := evalInit(t, "fish", bin, []string{"--no-config", "-c", `
set -gx IRIS_PID 99999
set -gx IRIS_FD 99
set -gx IRIS_TTY (tty 2>/dev/null)
eval "$IRIS_INIT"
if functions -q _iris_fish_precmd
    echo HOOK_INSTALLED
else
    echo HOOK_SKIPPED
end
emit fish_prompt
echo OK
`})
		assertNoBadFD(t, text)
		assertLine(t, text, "HOOK_SKIPPED")
		assertLine(t, text, "OK")
		if err != nil {
			t.Fatalf("fish init script failed: %v\n%s", err, text)
		}
	})
}

func TestOpenIrisFDKeepsAutocompleteHook(t *testing.T) {
	const prelude = `
exec 9>/dev/null
unset PROMPT_COMMAND
export IRIS_PID=99999
export IRIS_FD=9
export IRIS_TTY=$(tty 2>/dev/null)
eval "$IRIS_INIT"
`

	t.Run("bash", func(t *testing.T) {
		bin := shellBin(t, "bash")
		text, err := evalInit(t, "bash", bin, []string{"--noprofile", "--norc", "-c", prelude + `
if declare -F _iris_precmd >/dev/null; then echo HOOK_INSTALLED; else echo HOOK_MISSING; fi
$PROMPT_COMMAND
echo OK
`})
		assertNoBadFD(t, text)
		assertLine(t, text, "HOOK_INSTALLED")
		assertLine(t, text, "OK")
		if err != nil {
			t.Fatalf("bash init script failed: %v\n%s", err, text)
		}
	})

	t.Run("zsh", func(t *testing.T) {
		bin := shellBin(t, "zsh")
		text, err := evalInit(t, "zsh", bin, []string{"-f", "-c", prelude + `
if whence -w _iris_precmd >/dev/null 2>&1; then echo HOOK_INSTALLED; else echo HOOK_MISSING; fi
_iris_precmd
echo OK
`})
		assertNoBadFD(t, text)
		assertLine(t, text, "HOOK_INSTALLED")
		assertLine(t, text, "OK")
		if err != nil {
			t.Fatalf("zsh init script failed: %v\n%s", err, text)
		}
	})

	t.Run("fish", func(t *testing.T) {
		bash := shellBin(t, "bash")
		fish := shellBin(t, "fish")
		// fish has no `exec 9>/dev/null`; bash opens the fd and execs fish so it is inherited
		text, err := evalInit(t, "fish", bash, []string{"--noprofile", "--norc", "-c", `
exec 9>/dev/null
export IRIS_PID=99999
export IRIS_FD=9
export IRIS_TTY=$(tty 2>/dev/null)
exec ` + fish + ` --no-config -c 'eval "$IRIS_INIT"
if functions -q _iris_fish_precmd
    echo HOOK_INSTALLED
else
    echo HOOK_MISSING
end
emit fish_prompt
echo OK'
`})
		assertNoBadFD(t, text)
		assertLine(t, text, "HOOK_INSTALLED")
		assertLine(t, text, "OK")
		if err != nil {
			t.Fatalf("fish init script failed: %v\n%s", err, text)
		}
	})
}
