package relay

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/MaximKabaev/patchin/internal/proto"
)

//go:embed all:web
var webFiles embed.FS

// The guide for the operator's agents. It holds nothing secret, but no page
// links to it and search engines are told to skip it.
//
//go:embed agents.md
var agentGuide string

// Release files in DataDir/dl.
const (
	macFile     = "PatchIn-mac.zip"
	windowsFile = "PatchIn-windows.exe"
	metaFile    = "meta.json"
)

const CSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

type download struct {
	Available bool  `json:"available"`
	Size      int64 `json:"size"`
	Signed    bool  `json:"signed"`
}

type siteInfo struct {
	Operator   string              `json:"operator"`
	OperatorRu string              `json:"operatorRu"`
	Version    string              `json:"version"`
	Downloads  map[string]download `json:"downloads"`
	Code       string              `json:"code,omitempty"`
	State      string              `json:"state,omitempty"`
}

// Public is the website, the downloads and the endpoint helpers connect to.
func (r *Relay) Public() http.Handler {
	web, _ := fs.Sub(webFiles, "web")
	m := http.NewServeMux()
	page := func(w http.ResponseWriter, name string, status int) {
		b, err := fs.ReadFile(web, name)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(status)
		w.Write(b)
	}
	assets := http.FileServerFS(web)
	m.HandleFunc("GET /assets/{file...}", func(w http.ResponseWriter, req *http.Request) {
		if st, err := fs.Stat(web, "assets/"+req.PathValue("file")); err != nil || st.IsDir() {
			page(w, "404.html", http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=300")
		assets.ServeHTTP(w, req)
	})
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, req *http.Request) { page(w, "index.html", 200) })
	m.HandleFunc("GET /{path...}", func(w http.ResponseWriter, req *http.Request) {
		if _, ok := proto.NormalCode(req.PathValue("path")); ok {
			w.Header().Set("X-Robots-Tag", "noindex")
			page(w, "link.html", 200)
			return
		}
		page(w, "404.html", http.StatusNotFound)
	})
	m.HandleFunc("GET /agents.md", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		io.WriteString(w, strings.ReplaceAll(agentGuide, "{{URL}}", r.cfg.PublicURL))
	})
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, req *http.Request) { io.WriteString(w, "ok\n") })
	m.HandleFunc("GET /api/site", func(w http.ResponseWriter, req *http.Request) { writeJSON(w, 200, r.site()) })
	m.HandleFunc("GET /api/link/{code}", func(w http.ResponseWriter, req *http.Request) {
		ip := clientIP(req)
		if !r.limit.ok(ip) {
			fail(w, http.StatusTooManyRequests, errors.New("too many attempts, wait a minute"))
			return
		}
		info := r.site()
		info.Code, info.State = r.linkState(req.PathValue("code"))
		if info.State == "missing" {
			r.limit.miss(ip)
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, info)
	})
	m.HandleFunc("GET /dl/{code}/{os}", r.serveDownload)
	m.HandleFunc("GET /ws/device", r.serveDevice)
	m.HandleFunc("GET /dev/blob/{id}", r.serveDeviceBlob)
	m.HandleFunc("POST /dev/blob/{id}", r.serveDeviceBlob)

	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", CSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		m.ServeHTTP(w, req)
	})
}

func (r *Relay) linkState(raw string) (code, state string) {
	code, ok := proto.NormalCode(raw)
	if !ok {
		return "", "missing"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.sessions[code]
	switch {
	case s == nil:
		return code, "missing"
	case !s.EndedAt.IsZero():
		return code, "ended"
	case s.SecretHash != "":
		return code, "used"
	case time.Now().After(s.ClaimBy):
		return code, "missing"
	}
	return code, "ready"
}

func (r *Relay) dl(name string) string { return filepath.Join(r.cfg.DataDir, "dl", name) }

func (r *Relay) site() siteInfo {
	var meta struct {
		Version       string `json:"version"`
		MacSigned     bool   `json:"mac_signed"`
		WindowsSigned bool   `json:"windows_signed"`
	}
	if b, err := os.ReadFile(r.dl(metaFile)); err == nil {
		json.Unmarshal(b, &meta)
	}
	one := func(name string, signed bool) download {
		st, err := os.Stat(r.dl(name))
		if err != nil {
			return download{}
		}
		return download{Available: true, Size: st.Size(), Signed: signed}
	}
	return siteInfo{Operator: r.cfg.Operator, OperatorRu: r.cfg.OperatorRu, Version: meta.Version, Downloads: map[string]download{
		"mac":     one(macFile, meta.MacSigned),
		"windows": one(windowsFile, meta.WindowsSigned),
	}}
}

// serveDownload puts the session code in the file name, which is how the app
// learns it. Renaming does not affect the code signature.
func (r *Relay) serveDownload(w http.ResponseWriter, req *http.Request) {
	ip := clientIP(req)
	if !r.limit.ok(ip) {
		http.Error(w, "too many attempts, wait a minute", http.StatusTooManyRequests)
		return
	}
	code, state := r.linkState(req.PathValue("code"))
	// The link page explains what is wrong, in the person's language.
	back := func() { http.Redirect(w, req, "/"+url.PathEscape(req.PathValue("code")), http.StatusSeeOther) }
	if state != "ready" {
		r.limit.miss(ip)
		back()
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	switch req.PathValue("os") {
	case "windows":
		f, err := os.Open(r.dl(windowsFile))
		if err != nil {
			back()
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/vnd.microsoft.portable-executable")
		w.Header().Set("Content-Disposition", `attachment; filename="PatchIn-`+code+`.exe"`)
		http.ServeContent(w, req, "", time.Time{}, f)
	case "mac":
		b, err := renameApp(r.dl(macFile), "PatchIn "+code+".app")
		if err != nil {
			if !os.IsNotExist(err) {
				log.Printf("mac download: %v", err)
			}
			back()
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="PatchIn `+code+`.zip"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(b)
	default:
		http.NotFound(w, req)
	}
}

// renameApp copies a zip with its top-level .app folder renamed, without
// recompressing anything.
func renameApp(path, name string) ([]byte, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		top, rest, ok := strings.Cut(f.Name, "/")
		if !ok || !strings.HasSuffix(top, ".app") {
			return nil, errors.New("unexpected file in the Mac zip: " + f.Name)
		}
		h := f.FileHeader
		h.Name = name + "/" + rest
		dst, err := zw.CreateRaw(&h)
		if err != nil {
			return nil, err
		}
		src, err := f.OpenRaw()
		if err != nil {
			return nil, err
		}
		if _, err := io.Copy(dst, src); err != nil {
			return nil, err
		}
	}
	err = zw.Close()
	return buf.Bytes(), err
}
