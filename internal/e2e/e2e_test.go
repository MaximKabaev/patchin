// Package e2e runs the relay, the helper and the operator's tool together.
package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximKabaev/patchin/internal/helper"
	"github.com/MaximKabaev/patchin/internal/relay"
)

const master = "test-master-token-0123456789-0123456789"

var (
	cli     string
	windows = runtime.GOOS == "windows"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "patchin-e2e-*")
	if err != nil {
		panic(err)
	}
	cli = filepath.Join(dir, "patchin.exe")
	if out, err := exec.Command("go", "build", "-o", cli, "../../cmd/patchin").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// wire is a TCP proxy whose connection can be cut, like a broken VPN.
type wire struct {
	ln    net.Listener
	mu    sync.Mutex
	cut   bool
	conns []net.Conn
}

func newWire(t *testing.T, to string) *wire {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	w := &wire{ln: ln}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			w.mu.Lock()
			if w.cut {
				c.Close()
				w.mu.Unlock()
				continue
			}
			up, err := net.Dial("tcp", to)
			if err != nil {
				c.Close()
				w.mu.Unlock()
				continue
			}
			w.conns = append(w.conns, c, up)
			w.mu.Unlock()
			go func() { io.Copy(up, c); up.Close() }()
			go func() { io.Copy(c, up); c.Close() }()
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return w
}

func (w *wire) set(cut bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cut = cut
	if cut {
		for _, c := range w.conns {
			c.Close()
		}
		w.conns = nil
	}
}

type world struct {
	t      *testing.T
	admin  string
	public string
	wire   *wire
	h      *helper.Helper
	ui     string // http://127.0.0.1:port
	uiTok  string
	code   string
}

type result struct {
	Status, Stdout, Stderr, Error string
	Exit                          int
}

func setup(t *testing.T) *world {
	t.Helper()
	r, err := relay.New(relay.Config{PublicURL: "https://example.test", Operator: "Alex", DataDir: t.TempDir(), Token: master})
	if err != nil {
		t.Fatal(err)
	}
	pub, adm := httptest.NewServer(r.Public()), httptest.NewServer(r.Admin())
	t.Cleanup(func() { pub.CloseClientConnections(); pub.Close(); adm.CloseClientConnections(); adm.Close() })
	w := &world{t: t, admin: adm.URL, public: pub.URL}
	w.wire = newWire(t, strings.TrimPrefix(pub.URL, "http://"))
	out, _ := w.run(0, "new", "test")
	w.code = strings.TrimPrefix(strings.Fields(out)[0], "https://example.test/")
	w.h, w.ui, w.uiTok = w.device(w.code)
	return w
}

// device starts a helper the way the app does, minus opening a browser.
func (w *world) device(code string) (*helper.Helper, string, string) {
	h := helper.New("http://"+w.wire.ln.Addr().String(), code, "test")
	ui, err := helper.NewUI(h)
	if err != nil {
		w.t.Fatal(err)
	}
	go ui.Serve()
	u, _ := url.Parse(ui.URL())
	// Keep the page open, as a person does.
	page, err := http.Get("http://" + u.Host + "/api/events?t=" + u.Query().Get("t"))
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { h.Stop("test over"); <-h.Finished(); page.Body.Close(); ui.Close() })
	return h, "http://" + u.Host, u.Query().Get("t")
}

func (w *world) click(path string, body any) (int, string) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", w.ui+path, bytes.NewReader(b))
	req.Header.Set("X-Patchin-Token", w.uiTok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

// screen returns what the page would show right now.
func (w *world) screen() helper.State {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", w.ui+"/api/events?t="+w.uiTok, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	var s helper.State
	if err := json.NewDecoder(skip(resp.Body, "data: ")).Decode(&s); err != nil {
		w.t.Fatal(err)
	}
	return s
}

func skip(r io.Reader, prefix string) io.Reader {
	io.ReadFull(r, make([]byte, len(prefix)))
	return r
}

func (w *world) until(what string, f func(helper.State) bool) helper.State {
	w.t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if s := w.screen(); f(s) {
			return s
		}
	}
	w.t.Fatalf("never happened: %s; screen: %+v", what, w.screen())
	return helper.State{}
}

func (w *world) allow() {
	w.t.Helper()
	if st, msg := w.click("/api/allow", map[string]any{"code": w.code, "minutes": 60, "lang": "ru"}); st != 204 {
		w.t.Fatalf("allow: %d %s", st, msg)
	}
	if out, _ := w.run(0, "wait", w.code); !strings.Contains(out, `"lang": "ru"`) {
		w.t.Error("the person's language did not arrive: " + out)
	}
}

func (w *world) cmd(args ...string) *exec.Cmd {
	c := exec.Command(cli, args...)
	c.Env = append(os.Environ(), "PATCHIN_TOKEN="+master, "PATCHIN_ADMIN="+w.admin)
	return c
}

func (w *world) run(want int, args ...string) (string, string) {
	w.t.Helper()
	var out, errOut bytes.Buffer
	c := w.cmd(args...)
	c.Stdout, c.Stderr = &out, &errOut
	c.Run()
	if got := c.ProcessState.ExitCode(); got != want {
		w.t.Fatalf("patchin %v: exit %d, want %d\n%s\n%s", args, got, want, out.String(), errOut.String())
	}
	return out.String(), errOut.String()
}

func (w *world) exec(args ...string) result {
	w.t.Helper()
	out, _ := w.cmd(append([]string{"exec", w.code, "--json"}, args...)...).Output()
	var r result
	if err := json.Unmarshal(out, &r); err != nil {
		w.t.Fatalf("exec %v: %v %q", args, err, out)
	}
	return r
}

// pick chooses the command for this system.
func pick(unix, win string) string {
	if windows {
		return win
	}
	return unix
}

func sleepCmd(n string) string { return pick("sleep "+n, "Start-Sleep "+n) }

func TestNothingRunsBeforeAllow(t *testing.T) {
	w := setup(t)
	c := w.cmd("exec", w.code, "--", "echo hi")
	c.Start()
	defer c.Process.Kill()
	time.Sleep(time.Second)
	if s := w.screen(); s.Phase != helper.Start || len(s.Items) != 0 {
		t.Fatalf("%+v", s)
	}
	w.allow() // the waiting command now runs
	w.until("command ran", func(s helper.State) bool { return len(s.Items) == 1 && s.Items[0].Status == "ok" })
}

func TestCommands(t *testing.T) {
	w := setup(t)
	w.allow()
	if s := w.screen(); s.Phase != helper.Connected || s.Until.Before(time.Now().Add(59*time.Minute)) {
		t.Fatalf("%+v", s)
	}
	if r := w.exec("--", "echo Привет"); r.Status != "ok" || r.Exit != 0 || strings.TrimSpace(r.Stdout) != "Привет" || r.Stderr != "" {
		t.Errorf("echo: %+v", r)
	}
	if r := w.exec("--", pick("sh -c 'exit 7'", "cmd /c exit 7")); r.Status != "ok" || r.Exit != 7 {
		t.Errorf("exit code: %+v", r)
	}
	w.run(7, "exec", w.code, "--", pick("sh -c 'exit 7'", "cmd /c exit 7"))
	if r := w.exec("--", pick("ls /does-not-exist", `Get-Item C:\does-not-exist`)); r.Exit == 0 || !strings.Contains(r.Stderr, "does-not-exist") || strings.Contains(r.Stderr, "CLIXML") {
		t.Errorf("error output: %+v", r)
	}
	if r := w.exec("--", pick("x='a b'\necho \"$x\" | tr a-z A-Z", "$x = 'a b'\n$x.ToUpper() # done")); strings.TrimSpace(r.Stdout) != "A B" {
		t.Errorf("script: %+v", r)
	}
	long := strings.Repeat("# padding padding padding\n", 800) + "echo end"
	if r := w.exec("--", long); strings.TrimSpace(r.Stdout) != "end" {
		t.Errorf("long script: %+v", r)
	}
	if r := w.exec("--", pick("ipconfig getifaddr en0 || hostname", "ipconfig /all | Select-Object -First 5")); r.Status != "ok" || r.Stdout == "" {
		t.Errorf("system tool: %+v", r)
	}
	start := time.Now()
	if r := w.exec("--timeout", "2", "--", sleepCmd("30")); r.Status != "timeout" || time.Since(start) > 20*time.Second {
		t.Errorf("timeout: %+v after %s", r, time.Since(start))
	}
	big := pick("head -c 3000000 /dev/zero | tr '\\0' x; echo THE-END", "[Console]::Out.Write('x' * 3000000); 'THE-END'")
	if r := w.exec("--", big); !strings.Contains(r.Stdout, "shortened") || !strings.Contains(r.Stdout, "THE-END") || len(r.Stdout) > 600_000 {
		t.Errorf("big output: %d bytes", len(r.Stdout))
	}
}

func TestApproval(t *testing.T) {
	w := setup(t)
	w.allow()
	answer := func(allow bool, args ...string) result {
		t.Helper()
		ch := make(chan result)
		go func() { ch <- w.exec(args...) }()
		s := w.until("asking", func(s helper.State) bool { return len(s.Items) > 0 && s.Items[len(s.Items)-1].State == "asking" })
		w.click("/api/decide", map[string]any{"id": s.Items[len(s.Items)-1].ID, "allow": allow})
		return <-ch
	}
	if r := answer(false, "--ask", "--", "echo no"); r.Status != "denied" || r.Stdout != "" {
		t.Errorf("%+v", r)
	}
	if r := answer(true, "--ask", "--", "echo yes"); strings.TrimSpace(r.Stdout) != "yes" {
		t.Errorf("%+v", r)
	}
	w.click("/api/ask-each", map[string]any{"askEach": true})
	if r := answer(false, "--", "echo no"); r.Status != "denied" {
		t.Errorf("ask-each: %+v", r)
	}
}

func TestFiles(t *testing.T) {
	w := setup(t)
	w.allow()
	dir := t.TempDir()
	for _, size := range []int{0, 5, 9 << 20} {
		data := make([]byte, size)
		rand.Read(data)
		src, dst, back := filepath.Join(dir, "src"), filepath.Join(dir, "на месте.bin"), filepath.Join(dir, "back")
		os.Remove(back)
		os.WriteFile(src, data, 0o600)
		w.run(0, "push", w.code, src, dst)
		w.run(0, "pull", w.code, dst, back)
		if got, _ := os.ReadFile(back); !bytes.Equal(got, data) {
			t.Errorf("%d bytes came back as %d", size, len(got))
		}
	}
	w.run(125, "pull", w.code, filepath.Join(dir, "missing"), filepath.Join(dir, "x"))
	if _, err := os.Stat(filepath.Join(dir, "x")); err == nil {
		t.Error("a failed pull left a file")
	}
}

func TestReconnectKeepsTheResult(t *testing.T) {
	w := setup(t)
	w.allow()
	ch := make(chan result)
	go func() { ch <- w.exec("--", sleepCmd("3")+"; echo survived") }()
	w.until("running", func(s helper.State) bool { return len(s.Items) == 1 })
	w.wire.set(true)
	w.until("finished while offline", func(s helper.State) bool {
		return s.Phase == helper.Reconnecting && s.Items[0].State == "done"
	})
	w.wire.set(false)
	if r := <-ch; strings.TrimSpace(r.Stdout) != "survived" {
		t.Errorf("%+v", r)
	}
}

func TestRollback(t *testing.T) {
	w := setup(t)
	w.allow()
	mark := filepath.Join(t.TempDir(), "undone")
	undo := pick("touch '"+mark+"'", "New-Item '"+mark+"' | Out-Null")
	if r := w.exec("--rollback", undo, "--rollback-after", "8", "--", "echo fine"); r.Status != "ok" {
		t.Errorf("%+v", r)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("rolled back although the connection was fine")
	}
	ch := make(chan result)
	go func() { ch <- w.exec("--rollback", undo, "--rollback-after", "8", "--", sleepCmd("2")) }()
	w.until("running", func(s helper.State) bool { return len(s.Items) == 2 })
	w.wire.set(true) // the command breaks the network; undoing it restores it
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(mark); err == nil {
			w.wire.set(false)
			break
		}
	}
	w.wire.set(false)
	if r := <-ch; r.Status != "rolled_back" {
		t.Errorf("%+v", r)
	}
}

func TestStopKillsEverything(t *testing.T) {
	w := setup(t)
	w.allow()
	mark := filepath.Join(t.TempDir(), "late")
	child := pick("(sleep 4; touch '"+mark+"') & wait",
		"powershell -NoProfile -Command \"Start-Sleep 6; New-Item '"+mark+"'\"")
	ch := make(chan result)
	go func() { ch <- w.exec("--", child) }()
	w.until("running", func(s helper.State) bool { return len(s.Items) == 1 })
	time.Sleep(time.Second)
	w.click("/api/stop", map[string]any{})
	if r := <-ch; r.Status != "cancelled" {
		t.Errorf("%+v", r)
	}
	select {
	case <-w.h.Finished():
	case <-time.After(15 * time.Second):
		t.Fatal("the app did not finish")
	}
	if s := w.screen(); s.Phase != helper.Ended || s.EndReason != "stopped" {
		t.Errorf("%+v", s)
	}
	time.Sleep(7 * time.Second)
	if _, err := os.Stat(mark); err == nil {
		t.Error("a child process outlived Stop")
	}
	w.run(125, "exec", w.code, "--", "echo no")
	if out, _ := w.run(0, "ls"); !strings.Contains(out, "stopped on the device") {
		t.Error(out)
	}
}

func TestStopWhileOffline(t *testing.T) {
	w := setup(t)
	w.allow()
	ch := make(chan result)
	go func() { ch <- w.exec("--", sleepCmd("60")) }()
	w.until("running", func(s helper.State) bool { return len(s.Items) == 1 })
	w.wire.set(true)
	w.until("offline", func(s helper.State) bool { return s.Phase == helper.Reconnecting })
	w.click("/api/stop", map[string]any{})
	time.Sleep(time.Second)
	w.wire.set(false)
	select {
	case r := <-ch:
		if r.Status != "cancelled" {
			t.Errorf("%+v", r)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the operator never learned that access ended")
	}
}

func TestOperatorEnds(t *testing.T) {
	w := setup(t)
	w.allow()
	w.run(0, "end", w.code)
	w.until("ended", func(s helper.State) bool { return s.Phase == helper.Ended && s.EndReason == "operator" })
}

func TestLinkWorksOnce(t *testing.T) {
	w := setup(t)
	w.allow()
	other := *w
	other.h, other.ui, other.uiTok = w.device(w.code)
	other.click("/api/allow", map[string]any{"code": w.code, "minutes": 60})
	s := other.until("refused", func(s helper.State) bool { return s.Phase == helper.Start && s.Error != "" })
	if !(s.Error == "link_used") {
		t.Error(s.Error)
	}
	if w.screen().Phase != helper.Connected {
		t.Error("the first device lost its session")
	}
}

func TestSessionTokenIsLimited(t *testing.T) {
	w := setup(t)
	call := func(method, path, tok, body string) (int, []byte) {
		req, _ := http.NewRequest(method, w.admin+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	_, b := call("POST", "/v1/sessions", master, `{"label":"other"}`)
	var v relay.View
	json.Unmarshal(b, &v)
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/v1/sessions/" + v.Code, 200},
		{"GET", "/v1/sessions/" + w.code, 401},
		{"POST", "/v1/sessions/" + w.code + "/jobs", 401},
		{"GET", "/v1/sessions", 401},
		{"POST", "/v1/sessions", 401},
		{"POST", "/v1/sessions/" + v.Code + "/token", 401},
	} {
		if got, _ := call(c.method, c.path, v.Token, "{}"); got != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, got, c.want)
		}
	}
	if got, _ := call("GET", "/v1/sessions", "", ""); got != 401 {
		t.Errorf("no token: %d", got)
	}
	resp, err := http.Get(w.public + "/v1/sessions")
	if err != nil || resp.StatusCode != 404 {
		t.Errorf("the operator API is reachable from the website: %v %v", resp, err)
	}
}

func TestLocalPageIsProtected(t *testing.T) {
	w := setup(t)
	body := `{"code":"` + w.code + `","minutes":60}`
	for name, change := range map[string]func(*http.Request){
		"no token":     func(r *http.Request) { r.Header.Del("X-Patchin-Token") },
		"other host":   func(r *http.Request) { r.Host = "evil.example" },
		"other origin": func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
	} {
		req, _ := http.NewRequest("POST", w.ui+"/api/allow", strings.NewReader(body))
		req.Header.Set("X-Patchin-Token", w.uiTok)
		change(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 403 {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
	if s := w.screen(); s.Phase != helper.Start {
		t.Error("access was allowed without a click")
	}
}

func TestMCP(t *testing.T) {
	w := setup(t)
	w.allow()
	c := w.cmd("mcp", w.code)
	c.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"echo over-mcp","why":"Say hello"}}}
`)
	out, err := c.Output()
	if err != nil || !strings.Contains(string(out), "over-mcp") || !strings.Contains(string(out), `"run_command"`) || strings.Count(string(out), "\n") != 3 {
		t.Fatalf("%v\n%s", err, out)
	}
	if i := w.screen().Items[0]; i.Why != "Say hello" {
		t.Errorf("%+v", i)
	}
}

// On CI runners the Windows prompt is switched off, so the elevated path runs.
func TestAdminOnWindows(t *testing.T) {
	if !windows || os.Getenv("CI") == "" {
		t.Skip("needs a Windows CI runner")
	}
	w := setup(t)
	w.allow()
	r := w.exec("--admin", "--", "([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole('Administrators'); 'Привет'; cmd /c exit 5")
	if r.Status != "ok" || r.Exit != 5 || !strings.Contains(r.Stdout, "True") || !strings.Contains(r.Stdout, "Привет") {
		t.Errorf("%+v", r)
	}
}
