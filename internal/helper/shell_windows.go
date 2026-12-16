package helper

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf16"

	"github.com/MaximKabaev/patchin/internal/proto"
	"golang.org/x/sys/windows"
)

const (
	prefix = "$ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=New-Object Text.UTF8Encoding $false; $OutputEncoding=[Console]::OutputEncoding; $LASTEXITCODE=0\n"
	// Pass on the exit code of the last program, as a shell would.
	suffix = "\n$patchinOk=$?; if($patchinOk){exit 0}; if($LASTEXITCODE){exit $LASTEXITCODE}; exit 1"
)

var flags = []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-OutputFormat", "Text"}

func powershell() string {
	return filepath.Join(systemDir(), `WindowsPowerShell\v1.0\powershell.exe`)
}

func systemDir() string {
	if d, err := windows.GetSystemDirectory(); err == nil {
		return d
	}
	return `C:\Windows\System32`
}

func encode(script string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(script)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func shellCommand(script string) (string, []string, func(), error) {
	full := prefix + script + suffix
	if len(full) < 10000 {
		return powershell(), append(append([]string{}, flags...), "-EncodedCommand", encode(full)), func() {}, nil
	}
	// The command line has a length limit, so long scripts go through a file.
	f, err := os.CreateTemp("", "patchin-*.ps1")
	if err != nil {
		return "", nil, nil, err
	}
	_, err = f.WriteString("\uFEFF" + full)
	f.Close()
	return powershell(), append(append([]string{}, flags...), "-File", f.Name()), func() { os.Remove(f.Name()) }, err
}

func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

func killTree(cmd *exec.Cmd) {
	k := exec.Command(filepath.Join(systemDir(), "taskkill.exe"), "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	prepare(k)
	k.Run()
	cmd.Process.Kill()
}

const uacDeclined = 1223 // ERROR_CANCELLED

// runAdmin shows the standard Windows approval prompt. The script travels on
// the command line, not through a file another program could change.
func runAdmin(ctx context.Context, j proto.Job) *proto.Result {
	dir, err := os.MkdirTemp("", "patchin-*")
	if err != nil {
		return failed(ctx, err)
	}
	defer os.RemoveAll(dir)
	work := expand(j.Dir)
	if j.Dir == "" {
		work, _ = os.UserHomeDir()
	}
	out, errOut := filepath.Join(dir, "out.txt"), filepath.Join(dir, "err.txt")
	inner := encode(prefix + "Set-Location -LiteralPath " + psQuote(work) + "\n" + j.Cmd + suffix)
	line := fmt.Sprintf(`/d /s /c ""%s" %s -EncodedCommand %s > "%s" 2> "%s""`, powershell(), strings.Join(flags, " "), inner, out, errOut)
	if len(line) > 8000 {
		return failed(ctx, errors.New("the admin command is too long; send it as a .ps1 file and run that"))
	}
	outer := "try { $p = Start-Process -FilePath " + psQuote(filepath.Join(systemDir(), "cmd.exe")) +
		" -ArgumentList " + psQuote(line) + " -Verb RunAs -WindowStyle Hidden -Wait -PassThru -ErrorAction Stop; exit $p.ExitCode }" +
		" catch { [Console]::Error.WriteLine($_.Exception.Message); $e=$_.Exception; while($e){ if($e.NativeErrorCode -eq " +
		strconv.Itoa(uacDeclined) + "){exit " + strconv.Itoa(uacDeclined) + "}; $e=$e.InnerException }; exit 1 }"
	r := run(ctx, "", powershell(), append(append([]string{}, flags...), "-EncodedCommand", encode(outer))...)
	if r.Status != proto.OK {
		return r
	}
	var started bool
	r.Stdout, started = readCapped(out)
	errText, _ := readCapped(errOut)
	if !started {
		if r.Exit == uacDeclined {
			return &proto.Result{Status: proto.Denied, Error: "the person declined the Windows prompt"}
		}
		r.Status, r.Error = proto.Failed, strings.TrimSpace(r.Stderr)
		return r
	}
	r.Stderr = errText
	return r
}

func readCapped(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var c capture
	c.Write(b)
	return c.String(), true
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func openBrowser(url string) error {
	return exec.Command(filepath.Join(systemDir(), "rundll32.exe"), "url.dll,FileProtocolHandler", url).Run()
}

func osVersion() string {
	v := windows.RtlGetVersion()
	name := "Windows 10"
	if v.BuildNumber >= 22000 {
		name = "Windows 11"
	}
	if v.ProductType != 1 { // not a workstation
		name = "Windows Server"
	}
	return fmt.Sprintf("%s (build %d)", name, v.BuildNumber)
}
