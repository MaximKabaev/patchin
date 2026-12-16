package helper

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/user"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/MaximKabaev/patchin/internal/proto"
)

//go:embed all:ui
var uiFiles embed.FS

const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

var errBadRequest = errors.New(proto.BadRequest)

// UI serves the local page. Access lives only as long as the page is open.
type UI struct {
	h     *Helper
	token string
	ln    net.Listener
	srv   *http.Server

	mu      sync.Mutex
	viewers int
	gone    *time.Timer
	grace   time.Duration
}

// NewUI listens on a random loopback port.
func NewUI(h *Helper) (*UI, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := make([]byte, 24)
	rand.Read(b)
	u := &UI{h: h, token: hex.EncodeToString(b), ln: ln, grace: 15 * time.Second}
	u.srv = &http.Server{Handler: u.handler(), ReadHeaderTimeout: 10 * time.Second}
	// The browser gets longer to open the page the first time.
	u.gone = time.AfterFunc(5*time.Minute, u.closed)
	return u, nil
}

func (u *UI) URL() string  { return "http://" + u.ln.Addr().String() + "/?t=" + u.token }
func (u *UI) Serve() error { return u.srv.Serve(u.ln) }
func (u *UI) Close()       { u.srv.Close() }

func (u *UI) closed() { u.h.Stop(proto.PageClosed) }

func (u *UI) handler() http.Handler {
	files, _ := fs.Sub(uiFiles, "ui")
	static := http.FileServerFS(files)
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { static.ServeHTTP(w, r) })
	m.HandleFunc("GET /assets/{file...}", func(w http.ResponseWriter, r *http.Request) { static.ServeHTTP(w, r) })
	m.HandleFunc("GET /api/events", u.events)
	post := func(path string, f func(*json.Decoder) error) {
		m.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			if !u.authorized(r.Header.Get("X-Patchin-Token")) {
				http.Error(w, "wrong token", http.StatusForbidden)
				return
			}
			if err := f(json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))); err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
	post("/api/allow", func(d *json.Decoder) error {
		var in struct {
			Code    string
			Minutes int
			AskEach bool
			Lang    string
		}
		if d.Decode(&in) != nil {
			return errBadRequest
		}
		return u.h.Allow(in.Code, time.Duration(in.Minutes)*time.Minute, in.AskEach, in.Lang)
	})
	post("/api/ask-each", func(d *json.Decoder) error {
		var in struct{ AskEach bool }
		if d.Decode(&in) != nil {
			return errBadRequest
		}
		u.h.SetAskEach(in.AskEach)
		return nil
	})
	post("/api/decide", func(d *json.Decoder) error {
		var in struct {
			ID    string
			Allow bool
		}
		if d.Decode(&in) != nil {
			return errBadRequest
		}
		return u.h.Decide(in.ID, in.Allow)
	})
	post("/api/stop", func(*json.Decoder) error { u.h.Stop(proto.Stopped); return nil })

	host := u.ln.Addr().String()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Refuse other websites that try to reach this server.
		if r.Host != host {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+host {
			http.Error(w, "wrong origin", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		m.ServeHTTP(w, r)
	})
}

func (u *UI) authorized(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(u.token)) == 1
}

func (u *UI) events(w http.ResponseWriter, r *http.Request) {
	if !u.authorized(r.URL.Query().Get("t")) {
		http.Error(w, "wrong token", http.StatusForbidden)
		return
	}
	u.mu.Lock()
	u.viewers++
	u.gone.Stop()
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		if u.viewers--; u.viewers == 0 {
			u.gone.Reset(u.grace)
		}
		u.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	rc := http.NewResponseController(w)
	for {
		st, changed := u.h.snapshot()
		b, _ := json.Marshal(st)
		if _, err := w.Write([]byte("data: " + string(b) + "\n\n")); err != nil || rc.Flush() != nil {
			return
		}
		select {
		case <-changed:
		case <-time.After(20 * time.Second):
		case <-r.Context().Done():
			return
		}
	}
}

// LoadOperator fetches who is helping, so the person sees it before allowing.
func (h *Helper) LoadOperator(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", h.server+"/api/site", nil)
	if err != nil {
		return err
	}
	resp, err := h.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var in struct{ Operator, OperatorRu string }
	if err := json.NewDecoder(resp.Body).Decode(&in); err != nil {
		return err
	}
	if in.Operator == "" {
		return errors.New("no operator name")
	}
	h.update(func(s *State) { s.Operator, s.OperatorRu = in.Operator, in.OperatorRu })
	return nil
}

func describeDevice() proto.Device {
	d := proto.Device{OS: runtime.GOOS, Arch: runtime.GOARCH, Version: osVersion()}
	d.Host, _ = os.Hostname()
	if u, err := user.Current(); err == nil {
		d.User = u.Username
	}
	d.Home, _ = os.UserHomeDir()
	return d
}

var codeInName = regexp.MustCompile(`PatchIn[ _-]+([0-9A-Za-z]{6})\b`)

// CodeFromPath finds the session code the website put in the app's file name.
func CodeFromPath(file string) string {
	for _, name := range strings.FieldsFunc(file, func(r rune) bool { return r == '/' || r == '\\' }) {
		if m := codeInName.FindStringSubmatch(name); m != nil {
			if code, ok := proto.NormalCode(m[1]); ok {
				return code
			}
		}
	}
	return ""
}

// Open shows the page in the default browser.
func Open(url string) error { return openBrowser(url) }
