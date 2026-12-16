package relay

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/MaximKabaev/patchin/internal/proto"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const silence = 35 * time.Second // the helper pings every 10 seconds

type deviceConn struct {
	ws *websocket.Conn
}

func (c *deviceConn) write(m proto.Msg) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, c.ws, m)
}

func (c *deviceConn) finish(m proto.Msg) {
	c.write(m)
	c.ws.Close(websocket.StatusNormalClosure, "")
}

func (r *Relay) serveDevice(w http.ResponseWriter, req *http.Request) {
	// Only the helper connects here. Browsers always send Origin.
	if req.Header.Get("Origin") != "" {
		http.Error(w, "not for browsers", http.StatusForbidden)
		return
	}
	ip := clientIP(req)
	if !r.limit.ok(ip) {
		http.Error(w, "too many attempts", http.StatusTooManyRequests)
		return
	}
	ws, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxMessage)
	c := &deviceConn{ws: ws}

	var hello proto.Msg
	if err := c.read(&hello, 10*time.Second); err != nil || hello.Type != proto.Hello || hello.Device == nil || len(hello.Secret) < 32 {
		return
	}
	s, refusal := r.claim(hello, c)
	if refusal != "" {
		r.limit.miss(ip)
		c.finish(proto.Msg{Type: proto.Refused, Text: refusal})
		return
	}
	defer r.drop(s, c)

	if c.write(proto.Msg{Type: proto.Welcome, Until: s.Until}) != nil {
		return
	}
	r.mu.Lock()
	var todo []*job
	for _, id := range s.order {
		if j := s.jobs[id]; j != nil && j.State != proto.Done {
			todo = append(todo, j)
		}
	}
	r.mu.Unlock()
	for _, j := range todo {
		r.send(s, c, j)
	}

	for {
		var m proto.Msg
		if c.read(&m, silence) != nil {
			return
		}
		switch m.Type {
		case proto.Ping:
			c.write(proto.Msg{Type: proto.Pong, ID: m.ID})
		case proto.JobState:
			r.mu.Lock()
			if j := s.jobs[m.ID]; j != nil && j.State != proto.Done && (m.State == proto.Asking || m.State == proto.Running) {
				j.State = m.State
				s.touch()
			}
			r.mu.Unlock()
		case proto.JobResult:
			if m.Result != nil {
				r.finishJob(s, m.Result)
				c.write(proto.Msg{Type: proto.Ack, ID: m.Result.ID})
			}
		case proto.Bye:
			reason := "stopped on the device"
			if m.Text == "time" {
				reason = "the time was up"
			}
			r.end(s.Code, reason)
			return
		}
	}
}

func (c *deviceConn) read(m *proto.Msg, d time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return wsjson.Read(ctx, c.ws, m)
}

// claim ties a session to the first device that allows it. Later connections
// must present the same secret.
func (r *Relay) claim(m proto.Msg, c *deviceConn) (*session, string) {
	code, _ := proto.NormalCode(m.Code)
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.sessions[code]
	now := time.Now().UTC()
	switch {
	case s == nil:
		return nil, "This link does not exist. Ask for a new one."
	case !s.EndedAt.IsZero():
		return nil, "This session has ended. Ask for a new link."
	case s.SecretHash == "":
		if now.After(s.ClaimBy) {
			return nil, "This link has expired. Ask for a new one."
		}
		s.SecretHash = hash(m.Secret)
		s.Until = m.Until.UTC()
		if latest := now.Add(proto.MaxSession); s.Until.After(latest) || s.Until.Before(now) {
			s.Until = latest
		}
		r.audit(code, "allowed", map[string]any{"device": m.Device, "until": s.Until})
	case !sameHash(m.Secret, s.SecretHash):
		return nil, "This link was already used. Ask for a new one."
	}
	if s.conn != nil {
		s.conn.ws.CloseNow()
	}
	s.conn, s.Device, s.LastSeen = c, m.Device, now
	r.saveLocked()
	s.touch()
	return s, ""
}

func (r *Relay) drop(s *session, c *deviceConn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.conn == c {
		s.conn, s.LastSeen = nil, time.Now().UTC()
		r.saveLocked()
		s.touch()
	}
}

func (r *Relay) finishJob(s *session, res *proto.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j := s.jobs[res.ID]
	if j == nil || j.State == proto.Done {
		return
	}
	j.State, j.Result = proto.Done, res
	r.audit(s.Code, "result", map[string]any{"id": res.ID, "status": res.Status, "exit": res.Exit, "ms": res.Millis, "error": res.Error})
	s.touch()
}

// serveDeviceBlob moves file contents in chunks, for a job of that session only.
func (r *Relay) serveDeviceBlob(w http.ResponseWriter, req *http.Request) {
	code, _ := proto.NormalCode(req.Header.Get("X-Patchin-Code"))
	secret := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	id := req.PathValue("id")
	r.mu.Lock()
	s := r.sessions[code]
	var kind string
	if s != nil && s.EndedAt.IsZero() && sameHash(secret, s.SecretHash) {
		if j := s.jobs[id]; j != nil && j.State != proto.Done {
			kind = j.Kind
		}
	}
	r.mu.Unlock()
	switch {
	case kind == proto.Put && req.Method == http.MethodGet:
		http.ServeFile(w, req, r.blobPath(code, id))
	case kind == proto.Get && req.Method == http.MethodPost:
		off, err := strconv.ParseInt(req.URL.Query().Get("offset"), 10, 64)
		if err != nil || off < 0 || off > proto.MaxBlob {
			http.Error(w, "bad offset", http.StatusBadRequest)
			return
		}
		if err := r.writeChunk(code, id, off, req.Body); err != nil {
			log.Printf("chunk: %v", err)
			http.Error(w, "could not store the chunk", http.StatusInternalServerError)
		}
	default:
		http.Error(w, "not allowed", http.StatusForbidden)
	}
}

func (r *Relay) writeChunk(code, id string, off int64, body io.Reader) error {
	if err := os.MkdirAll(r.blobDir(code), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(r.blobPath(code, id), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(body, proto.ChunkSize))
	return err
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
