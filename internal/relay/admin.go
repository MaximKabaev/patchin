package relay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/MaximKabaev/patchin/internal/proto"
)

// Admin is the operator API. It listens on loopback only. The master token can
// do everything; a session token works for that one session.
func (r *Relay) Admin() http.Handler {
	m := http.NewServeMux()
	master := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			if !sameHash(bearer(req), hash(r.cfg.Token)) {
				fail(w, http.StatusUnauthorized, errors.New("wrong or missing operator token"))
				return
			}
			h(w, req)
		}
	}
	scoped := func(h func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			code, _ := proto.NormalCode(req.PathValue("code"))
			tok := bearer(req)
			r.mu.Lock()
			s := r.sessions[code]
			allowed := sameHash(tok, hash(r.cfg.Token)) || (s != nil && sameHash(tok, s.TokenHash))
			r.mu.Unlock()
			if !allowed {
				fail(w, http.StatusUnauthorized, errors.New("this token does not work for that session"))
				return
			}
			if s == nil {
				fail(w, http.StatusNotFound, errNoSession)
				return
			}
			h(w, req, code)
		}
	}

	m.HandleFunc("GET /v1/sessions", master(func(w http.ResponseWriter, req *http.Request) {
		writeJSON(w, 200, r.list())
	}))
	m.HandleFunc("POST /v1/sessions", master(func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Label string `json:"label"`
		}
		if !readJSON(w, req, &in) {
			return
		}
		writeJSON(w, 200, r.create(in.Label))
	}))
	// A new session token replaces the old one.
	m.HandleFunc("POST /v1/sessions/{code}/token", master(scoped(func(w http.ResponseWriter, req *http.Request, code string) {
		tok := randomHex(32)
		r.mu.Lock()
		s := r.sessions[code]
		s.TokenHash = hash(tok)
		r.saveLocked()
		v := r.view(s)
		r.mu.Unlock()
		v.Token = tok
		writeJSON(w, 200, v)
	})))
	m.HandleFunc("GET /v1/sessions/{code}", scoped(func(w http.ResponseWriter, req *http.Request, code string) {
		ctx, cancel := waitContext(req)
		defer cancel()
		var v View
		err := r.wait(ctx, code, func(s *session) bool {
			v = r.view(s)
			return v.State == Connected || v.State == Ended
		})
		if err != nil {
			fail(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, 200, v)
	}))
	m.HandleFunc("DELETE /v1/sessions/{code}", scoped(func(w http.ResponseWriter, req *http.Request, code string) {
		r.end(code, "closed by the helper")
		w.WriteHeader(http.StatusNoContent)
	}))
	m.HandleFunc("POST /v1/sessions/{code}/jobs", scoped(func(w http.ResponseWriter, req *http.Request, code string) {
		var j proto.Job
		if !readJSON(w, req, &j) {
			return
		}
		if err := r.checkJob(code, &j); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		id, err := r.submit(code, j)
		if err != nil {
			fail(w, http.StatusConflict, err)
			return
		}
		writeJSON(w, 200, map[string]string{"id": id})
	}))
	m.HandleFunc("GET /v1/sessions/{code}/jobs/{id}", scoped(func(w http.ResponseWriter, req *http.Request, code string) {
		ctx, cancel := waitContext(req)
		defer cancel()
		id, from := req.PathValue("id"), req.URL.Query().Get("from")
		var out struct {
			State   string        `json:"state"`
			Session string        `json:"session"`
			Result  *proto.Result `json:"result,omitempty"`
		}
		err := r.wait(ctx, code, func(s *session) bool {
			j := s.jobs[id]
			if j == nil {
				out.State = ""
				return true
			}
			out.State, out.Result, out.Session = j.State, j.Result, s.state()
			return j.State == proto.Done || (from != "" && from != j.State+"/"+out.Session)
		})
		if err != nil || out.State == "" {
			fail(w, http.StatusNotFound, errors.New("no such job"))
			return
		}
		writeJSON(w, 200, out)
	}))
	m.HandleFunc("DELETE /v1/sessions/{code}/jobs/{id}", scoped(func(w http.ResponseWriter, req *http.Request, code string) {
		r.mu.Lock()
		s := r.sessions[code]
		j, c := s.jobs[req.PathValue("id")], s.conn
		if j != nil && j.State == proto.Queued {
			j.State = proto.Done
			j.Result = &proto.Result{ID: j.ID, Status: proto.Cancelled}
			s.touch()
		}
		r.mu.Unlock()
		if j == nil {
			fail(w, http.StatusNotFound, errors.New("no such job"))
			return
		}
		if c != nil {
			c.write(proto.Msg{Type: proto.Cancel, ID: j.ID})
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	// Upload the contents for a later "put" job.
	m.HandleFunc("POST /v1/sessions/{code}/blobs", scoped(func(w http.ResponseWriter, req *http.Request, code string) {
		id := randomHex(6)
		if err := os.MkdirAll(r.blobDir(code), 0o700); err != nil {
			fail(w, 500, err)
			return
		}
		f, err := os.OpenFile(r.blobPath(code, id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			fail(w, 500, err)
			return
		}
		defer f.Close()
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(f, h), http.MaxBytesReader(w, req.Body, proto.MaxBlob))
		if err != nil {
			os.Remove(f.Name())
			fail(w, http.StatusRequestEntityTooLarge, err)
			return
		}
		writeJSON(w, 200, proto.Job{ID: id, Kind: proto.Put, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))})
	}))
	m.HandleFunc("GET /v1/sessions/{code}/blobs/{id}", scoped(func(w http.ResponseWriter, req *http.Request, code string) {
		id := req.PathValue("id")
		if !isHex(id) {
			fail(w, http.StatusNotFound, errors.New("no such file"))
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, req, r.blobPath(code, id))
	}))
	m.HandleFunc("GET /v1/sessions/{code}/log", scoped(func(w http.ResponseWriter, req *http.Request, code string) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		http.ServeFile(w, req, r.logPath(code))
	}))
	return m
}

func (r *Relay) checkJob(code string, j *proto.Job) error {
	switch j.Kind {
	case proto.Exec:
		if strings.TrimSpace(j.Cmd) == "" {
			return errors.New("the command is empty")
		}
		if len(j.Cmd) > 256<<10 {
			return errors.New("the command is too long; send it as a file")
		}
		j.ID = ""
	case proto.Put:
		st, err := os.Stat(r.blobPath(code, j.ID))
		if !isHex(j.ID) || err != nil || st.Size() != j.Size || j.Path == "" {
			return errors.New("upload the file first, then name where it goes")
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.sessions[code].jobs[j.ID] != nil {
			return errors.New("that upload was already used")
		}
	case proto.Get:
		if j.Path == "" {
			return errors.New("name the file to fetch")
		}
		j.ID = ""
	default:
		return errors.New("unknown job kind")
	}
	if j.Timeout <= 0 {
		j.Timeout = 120
	}
	if j.Timeout > 3600 {
		j.Timeout = 3600
	}
	if j.Rollback != "" && j.RollbackAfter <= 0 {
		j.RollbackAfter = 45
	}
	return nil
}

func isHex(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil && s != ""
}

func bearer(req *http.Request) string {
	return strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
}

func waitContext(req *http.Request) (context.Context, context.CancelFunc) {
	n, _ := strconv.Atoi(req.URL.Query().Get("wait"))
	return context.WithTimeout(req.Context(), time.Duration(min(max(n, 0), 300))*time.Second)
}

func readJSON(w http.ResponseWriter, req *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func fail(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
