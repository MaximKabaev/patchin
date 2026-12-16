package relay

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MaximKabaev/patchin/internal/proto"
)

func testRelay(t *testing.T) *Relay {
	r, err := New(Config{PublicURL: "https://x.test", Operator: "Alex", DataDir: t.TempDir(), Token: strings.Repeat("t", 40)})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestExpiry(t *testing.T) {
	r := testRelay(t)
	unused, live := r.create("a").Code, r.create("b").Code
	hello := proto.Msg{Code: live, Secret: strings.Repeat("s", 40), Until: time.Now().Add(100 * time.Hour), Device: &proto.Device{}}
	s, refusal := r.claim(hello, nil)
	if refusal != "" || time.Until(s.Until) > proto.MaxSession {
		t.Fatalf("%q %s", refusal, s.Until)
	}
	r.sweep(time.Now().Add(9 * time.Hour))
	if _, st := r.linkState(live); st != "ended" {
		t.Error(st)
	}
	if _, st := r.linkState(unused); st != "ready" {
		t.Error(st)
	}
	r.sweep(time.Now().Add(25 * time.Hour))
	if _, st := r.linkState(unused); st != "ended" {
		t.Error(st)
	}
	if _, refusal := r.claim(hello, nil); refusal == "" {
		t.Error("an ended session was reopened")
	}
}

func TestRestartKeepsSessions(t *testing.T) {
	r := testRelay(t)
	code := r.create("a").Code
	again, err := New(r.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, st := again.linkState(code); st != "ready" {
		t.Error(st)
	}
}

func TestGuessingIsLimited(t *testing.T) {
	h := testRelay(t).Public()
	last := 0
	for range 40 {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/link/222222", nil))
		last = rec.Code
	}
	if last != 429 {
		t.Error(last)
	}
}

func TestDownloads(t *testing.T) {
	r := testRelay(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	hd := &zip.FileHeader{Name: "PatchIn.app/Contents/MacOS/patchin", Method: zip.Deflate}
	hd.SetMode(0o755)
	f, _ := zw.CreateHeader(hd)
	io.WriteString(f, "binary")
	zw.Close()
	os.WriteFile(r.dl(macFile), buf.Bytes(), 0o600)
	os.WriteFile(r.dl(windowsFile), []byte("MZ"), 0o600)
	code := r.create("a").Code
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.Public().ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	rec := get("/dl/" + code + "/windows")
	if rec.Body.String() != "MZ" || !strings.Contains(rec.Header().Get("Content-Disposition"), "PatchIn-"+code+".exe") {
		t.Error(rec.Header())
	}
	rec = get("/dl/" + code + "/mac")
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	e := zr.File[0]
	if e.Name != "PatchIn "+code+".app/Contents/MacOS/patchin" || e.Mode() != 0o755 {
		t.Error(e.Name, e.Mode())
	}
	o, _ := e.Open()
	if b, err := io.ReadAll(o); string(b) != "binary" || err != nil {
		t.Error(string(b), err)
	}
	for path, want := range map[string]int{"/": 200, "/" + strings.ToLower(code): 200, "/nope": 404, "/agents.md": 200, "/assets/app.js": 200, "/assets/": 404, "/dl/222222/mac": 303} {
		if got := get(path).Code; got != want {
			t.Errorf("%s: %d, want %d", path, got, want)
		}
	}
}

func TestAgentGuide(t *testing.T) {
	rec := httptest.NewRecorder()
	testRelay(t).Public().ServeHTTP(rec, httptest.NewRequest("GET", "/agents.md", nil))
	if b := rec.Body.String(); !strings.Contains(b, "https://x.test/CODE") || strings.Contains(b, "{{") || rec.Header().Get("X-Robots-Tag") == "" {
		t.Error(rec.Header(), b[:200])
	}
}
