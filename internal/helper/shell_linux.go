package helper

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/MaximKabaev/patchin/internal/proto"
)

// Linux is used for development; there is no packaged app for it.

func runAdmin(ctx context.Context, j proto.Job, _ string) *proto.Result {
	return run(ctx, j.Dir, "pkexec", "/bin/bash", "-c", j.Cmd)
}

func openBrowser(url string) error { return exec.Command("xdg-open", url).Run() }

func osVersion() string {
	b, _ := os.ReadFile("/etc/os-release")
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return "Linux"
}
