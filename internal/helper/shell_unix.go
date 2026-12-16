//go:build !windows

package helper

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

func shellCommand(script string) (string, []string, func(), error) {
	sh := "/bin/bash"
	if runtime.GOOS == "darwin" {
		sh = "/bin/zsh"
	}
	return sh, []string{"-l", "-c", script}, func() {}, nil
}

func prepare(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killTree(cmd *exec.Cmd) { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

const exitMark = "__patchin_exit:"

// splitExit takes the exit code from the last line written by the admin wrapper.
func splitExit(out string) (string, int, bool) {
	i := strings.LastIndex(out, exitMark)
	if i < 0 {
		return out, 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(out[i+len(exitMark):]))
	return strings.TrimSuffix(out[:i], "\n"), n, err == nil
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
