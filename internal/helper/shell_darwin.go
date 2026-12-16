package helper

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/MaximKabaev/patchin/internal/proto"
)

// runAdmin uses the standard macOS password dialog. PatchIn never sees the
// password. Output and errors arrive together.
func runAdmin(ctx context.Context, j proto.Job, lang string) *proto.Result {
	dir := expand(j.Dir)
	if j.Dir == "" {
		dir, _ = os.UserHomeDir()
	}
	script := "cd " + shQuote(dir) + "; /bin/zsh -c " + shQuote(j.Cmd) + " 2>&1; c=$?; echo; echo " + exitMark + "$c"
	prompt := "PatchIn needs your permission"
	if lang == "ru" {
		prompt = "PatchIn нужно ваше разрешение"
	}
	if j.Why != "" {
		prompt += ": " + j.Why
	} else {
		prompt += "."
	}
	r := run(ctx, "", "/usr/bin/osascript", "-e",
		"do shell script "+asQuote(script)+" with prompt "+asQuote(prompt)+" with administrator privileges without altering line endings")
	if r.Status != proto.OK {
		return r
	}
	if strings.Contains(r.Stderr, "(-128)") {
		return &proto.Result{Status: proto.Denied, Error: "the person closed the password prompt"}
	}
	out, code, ok := splitExit(r.Stdout)
	if !ok {
		r.Status, r.Error = proto.Failed, strings.TrimSpace(r.Stderr)
		return r
	}
	r.Stdout, r.Exit = out, code
	return r
}

func asQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "").Replace(s) + `"`
}

func openBrowser(url string) error { return exec.Command("/usr/bin/open", url).Run() }

func osVersion() string {
	out, _ := exec.Command("/usr/bin/sw_vers", "-productVersion").Output()
	return strings.TrimSpace("macOS " + string(out))
}
