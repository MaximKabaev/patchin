// Package relay is the server side: it hands out session links, keeps the
// connection to each device, and passes jobs from the operator to the device.
package relay

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/MaximKabaev/patchin/internal/proto"
)

// Session states.
const (
	Waiting   = "waiting"   // link made, nobody has allowed access yet
	Connected = "connected" //
	Offline   = "offline"   // allowed, but the device is not reachable right now
	Ended     = "ended"
)

const (
	claimWindow = 24 * time.Hour // how long an unused link stays valid
	keepEnded   = 24 * time.Hour // how long an ended session stays listed
	maxPending  = 64             // unfinished jobs per session
	maxJobs     = 2000           // remembered jobs per session
)

type Config struct {
	PublicURL string // e.g. https://patchin.example.com
	Operator  string // who is helping, shown to the person before they allow
	// OperatorRu is the same name for the Russian pages; optional.
	OperatorRu string
	DataDir    string
	Token      string // master token for the operator API
}

type session struct {
	Code       string        `json:"code"`
	Label      string        `json:"label"`
	Created    time.Time     `json:"created"`
	ClaimBy    time.Time     `json:"claim_by"`
	Until      time.Time     `json:"until,omitzero"`
	SecretHash string        `json:"secret_hash,omitempty"`
	TokenHash  string        `json:"token_hash"`
	Device     *proto.Device `json:"device,omitempty"`
	EndedAt    time.Time     `json:"ended_at,omitzero"`
	EndReason  string        `json:"end_reason,omitempty"`
	LastSeen   time.Time     `json:"last_seen,omitzero"`

	conn    *deviceConn
	jobs    map[string]*job
	order   []string
	changed chan struct{}
}

type job struct {
	proto.Job
	State  string        `json:"state"`
	Result *proto.Result `json:"result,omitempty"`
}

// View is what the operator API returns for a session.
type View struct {
	Code      string        `json:"code"`
	Label     string        `json:"label"`
	URL       string        `json:"url"`
	State     string        `json:"state"`
	Created   time.Time     `json:"created"`
	Until     time.Time     `json:"until,omitzero"`
	LastSeen  time.Time     `json:"last_seen,omitzero"`
	Device    *proto.Device `json:"device,omitempty"`
	EndReason string        `json:"end_reason,omitempty"`
	Token     string        `json:"token,omitempty"` // only when it is created
}

type Relay struct {
	cfg      Config
	mu       sync.Mutex
	sessions map[string]*session
	logMu    sync.Mutex
	limit    *limiter
}

var (
	errNoSession = errors.New("no such session")
	errEnded     = errors.New("this session has ended")
	errBusy      = errors.New("too many unfinished jobs in this session")
)

func New(cfg Config) (*Relay, error) {
	if len(cfg.Token) < 32 {
		return nil, errors.New("the operator token must be at least 32 characters")
	}
	for _, d := range []string{"blobs", "logs", "dl"} {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, d), 0o700); err != nil {
			return nil, err
		}
	}
	r := &Relay{cfg: cfg, sessions: map[string]*session{}, limit: newLimiter(30, time.Minute)}
	b, err := os.ReadFile(r.statePath())
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err == nil {
		var list []*session
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, err
		}
		for _, s := range list {
			s.jobs, s.changed = map[string]*job{}, make(chan struct{})
			r.sessions[s.Code] = s
		}
	}
	return r, nil
}

// Run expires sessions until ctx ends.
func (r *Relay) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.sweep(time.Now())
		}
	}
}

func (r *Relay) sweep(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	dirty := false
	for code, s := range r.sessions {
		switch {
		case !s.EndedAt.IsZero():
			if now.Sub(s.EndedAt) > time.Hour {
				os.RemoveAll(r.blobDir(code))
			}
			if now.Sub(s.EndedAt) > keepEnded {
				delete(r.sessions, code)
				dirty = true
			}
		case s.SecretHash == "" && now.After(s.ClaimBy):
			r.endLocked(s, proto.Unused)
			dirty = true
		case s.SecretHash != "" && now.After(s.Until):
			r.endLocked(s, proto.TimeUp)
			dirty = true
		}
	}
	if dirty {
		r.saveLocked()
	}
	r.limit.sweep(now)
}

func (r *Relay) statePath() string          { return filepath.Join(r.cfg.DataDir, "sessions.json") }
func (r *Relay) blobDir(code string) string { return filepath.Join(r.cfg.DataDir, "blobs", code) }
func (r *Relay) blobPath(code, id string) string {
	return filepath.Join(r.blobDir(code), id)
}

func (r *Relay) saveLocked() {
	list := make([]*session, 0, len(r.sessions))
	for _, s := range r.sessions {
		list = append(list, s)
	}
	b, err := json.Marshal(list)
	if err == nil {
		tmp := r.statePath() + ".tmp"
		if err = os.WriteFile(tmp, b, 0o600); err == nil {
			err = os.Rename(tmp, r.statePath())
		}
	}
	if err != nil {
		log.Printf("saving sessions: %v", err)
	}
}

func (s *session) touch() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *session) state() string {
	switch {
	case !s.EndedAt.IsZero():
		return Ended
	case s.conn != nil:
		return Connected
	case s.SecretHash != "":
		return Offline
	}
	return Waiting
}

func (r *Relay) view(s *session) View {
	return View{Code: s.Code, Label: s.Label, URL: r.cfg.PublicURL + "/" + s.Code, State: s.state(),
		Created: s.Created, Until: s.Until, LastSeen: s.LastSeen, Device: s.Device, EndReason: s.EndReason}
}

func (r *Relay) create(label string) View {
	r.mu.Lock()
	defer r.mu.Unlock()
	code := randomCode()
	for r.sessions[code] != nil {
		code = randomCode()
	}
	token := randomHex(32)
	now := time.Now().UTC()
	s := &session{Code: code, Label: label, Created: now, ClaimBy: now.Add(claimWindow),
		TokenHash: hash(token), jobs: map[string]*job{}, changed: make(chan struct{})}
	r.sessions[code] = s
	r.saveLocked()
	r.audit(code, "created", map[string]any{"label": label})
	v := r.view(s)
	v.Token = token
	return v
}

func (r *Relay) list() []View {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]View, 0, len(r.sessions))
	for _, s := range r.sessions {
		out = append(out, r.view(s))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}

func (r *Relay) end(code, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.sessions[code]
	if s == nil {
		return errNoSession
	}
	if s.EndedAt.IsZero() {
		r.endLocked(s, reason)
		r.saveLocked()
	}
	return nil
}

func (r *Relay) endLocked(s *session, reason string) {
	s.EndedAt, s.EndReason = time.Now().UTC(), reason
	for _, j := range s.jobs {
		if j.State != proto.Done {
			j.State = proto.Done
			j.Result = &proto.Result{ID: j.ID, Status: proto.Cancelled, Error: "the session ended: " + reason}
		}
	}
	if c := s.conn; c != nil {
		s.conn = nil
		go c.finish(proto.Msg{Type: proto.End, Text: reason})
	}
	r.audit(s.Code, "ended", map[string]any{"reason": reason})
	s.touch()
}

// submit queues a job. A device that is briefly offline gets it on reconnect.
func (r *Relay) submit(code string, j proto.Job) (string, error) {
	r.mu.Lock()
	s := r.sessions[code]
	if s == nil {
		r.mu.Unlock()
		return "", errNoSession
	}
	if !s.EndedAt.IsZero() {
		r.mu.Unlock()
		return "", errEnded
	}
	pending := 0
	for _, x := range s.jobs {
		if x.State != proto.Done {
			pending++
		}
	}
	if pending >= maxPending {
		r.mu.Unlock()
		return "", errBusy
	}
	if j.ID == "" {
		j.ID = randomHex(6)
	}
	x := &job{Job: j, State: proto.Queued}
	s.jobs[j.ID] = x
	s.order = append(s.order, j.ID)
	if len(s.order) > maxJobs && s.jobs[s.order[0]].State == proto.Done {
		delete(s.jobs, s.order[0])
		s.order = s.order[1:]
	}
	r.audit(code, "job", map[string]any{"id": j.ID, "kind": j.Kind, "cmd": j.Cmd, "path": j.Path,
		"why": j.Why, "admin": j.Admin, "ask": j.Ask, "rollback": j.Rollback})
	c := s.conn
	s.touch()
	r.mu.Unlock()
	if c != nil {
		r.send(s, c, x)
	}
	return j.ID, nil
}

func (r *Relay) send(s *session, c *deviceConn, j *job) {
	spec := j.Job
	if c.write(proto.Msg{Type: proto.NewJob, Job: &spec}) != nil {
		return // it is sent again on reconnect
	}
	r.mu.Lock()
	if j.State == proto.Queued {
		j.State = proto.Sent
		s.touch()
	}
	r.mu.Unlock()
}

// wait blocks until done reports true, the session changes no more, or ctx ends.
func (r *Relay) wait(ctx context.Context, code string, done func(*session) bool) error {
	for {
		r.mu.Lock()
		s := r.sessions[code]
		if s == nil {
			r.mu.Unlock()
			return errNoSession
		}
		if done(s) {
			r.mu.Unlock()
			return nil
		}
		ch := s.changed
		r.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil
		}
	}
}

// audit records what was done, never the output, which may be personal.
func (r *Relay) audit(code, event string, data map[string]any) {
	data["time"], data["event"] = time.Now().UTC(), event
	b, _ := json.Marshal(data)
	r.logMu.Lock()
	defer r.logMu.Unlock()
	f, err := os.OpenFile(r.logPath(code), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("audit: %v", err)
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

func (r *Relay) logPath(code string) string {
	return filepath.Join(r.cfg.DataDir, "logs", code+".jsonl")
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func sameHash(plain, hashed string) bool {
	return hashed != "" && subtle.ConstantTimeCompare([]byte(hash(plain)), []byte(hashed)) == 1
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func randomCode() string {
	out := make([]byte, 0, proto.CodeLen)
	b := make([]byte, 1)
	limit := byte(256 / len(proto.Alphabet) * len(proto.Alphabet))
	for len(out) < proto.CodeLen {
		rand.Read(b)
		if b[0] < limit {
			out = append(out, proto.Alphabet[int(b[0])%len(proto.Alphabet)])
		}
	}
	return string(out)
}
