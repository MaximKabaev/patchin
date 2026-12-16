// Package helper is the app the person runs. It does nothing until they click
// Allow, shows every step, and stops when they say so or the time is up.
package helper

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/MaximKabaev/patchin/internal/proto"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Phases, as shown by the UI.
const (
	Start        = "start"
	Connecting   = "connecting"
	Connected    = "connected"
	Reconnecting = "reconnecting"
	Ended        = "ended"
)

type Item struct {
	ID       string    `json:"id"`
	Time     time.Time `json:"time"`
	Kind     string    `json:"kind"`
	Why      string    `json:"why"`
	Cmd      string    `json:"cmd"`
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	Admin    bool      `json:"admin"`
	Rollback string    `json:"rollback"`
	State    string    `json:"state"`
	Status   string    `json:"status"`
	Exit     int       `json:"exit"`
	Millis   int64     `json:"ms"`
	Error    string    `json:"error"`
}

type State struct {
	Phase     string    `json:"phase"`
	Code      string    `json:"code"`
	Operator  string    `json:"operator"`
	Computer  string    `json:"computer"`
	OS        string    `json:"os"`
	Until     time.Time `json:"until,omitzero"`
	AskEach   bool      `json:"askEach"`
	Error     string    `json:"error"`
	EndReason string    `json:"endReason"`
	Items     []Item    `json:"items"`
}

const maxItems = 500 // shown in the UI

type Helper struct {
	server string // https://...
	http   *http.Client
	device proto.Device
	secret string

	mu       sync.Mutex
	st       State
	changed  chan struct{}
	conn     *websocket.Conn
	ready    bool // the relay accepted this connection
	seen     map[string]bool
	outbox   map[string]*proto.Result // results the relay has not confirmed
	decide   map[string]chan bool
	cancels  map[string]context.CancelFunc
	pongs    map[string]chan struct{}
	ctx      context.Context // alive while access is allowed
	stop     context.CancelFunc
	jobs     sync.WaitGroup
	finished chan struct{}
}

func New(server, code, version string) *Helper {
	b := make([]byte, 32)
	rand.Read(b)
	code, _ = proto.NormalCode(code)
	d := describeDevice()
	d.Helper = version
	h := &Helper{
		server: strings.TrimRight(server, "/"), http: &http.Client{Timeout: 5 * time.Minute},
		device: d, secret: hex.EncodeToString(b), changed: make(chan struct{}),
		seen: map[string]bool{}, outbox: map[string]*proto.Result{}, decide: map[string]chan bool{},
		cancels: map[string]context.CancelFunc{}, pongs: map[string]chan struct{}{}, finished: make(chan struct{}),
	}
	h.st = State{Phase: Start, Code: code, Computer: d.Host, OS: d.Version, Items: []Item{}}
	return h
}

// Finished is closed once access is over and everything has stopped.
func (h *Helper) Finished() <-chan struct{} { return h.finished }

func (h *Helper) snapshot() (State, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.st
	s.Items = append([]Item{}, h.st.Items...)
	return s, h.changed
}

func (h *Helper) update(f func(*State)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f(&h.st)
	close(h.changed)
	h.changed = make(chan struct{})
}

// Allow starts access. It is only ever called by a click in the local UI.
func (h *Helper) Allow(code string, d time.Duration, askEach bool) error {
	code, ok := proto.NormalCode(code)
	if !ok {
		return errors.New("That code is not complete. It has 6 letters and numbers.")
	}
	if d <= 0 || d > proto.MaxSession {
		return errors.New("Choose how long to allow access.")
	}
	h.mu.Lock()
	if h.st.Phase != Start {
		h.mu.Unlock()
		return errors.New("Access was already allowed.")
	}
	h.st.Phase, h.st.Code, h.st.AskEach, h.st.Error = Connecting, code, askEach, ""
	h.st.Until = time.Now().Add(d).UTC()
	h.ctx, h.stop = context.WithDeadline(context.Background(), h.st.Until)
	ctx := h.ctx
	h.mu.Unlock()
	h.update(func(*State) {})
	go h.run(ctx)
	go func() {
		<-ctx.Done()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			h.Stop(timeUp)
		}
	}()
	return nil
}

func (h *Helper) SetAskEach(v bool) { h.update(func(s *State) { s.AskEach = v }) }

func (h *Helper) Decide(id string, allow bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := h.decide[id]
	if ch == nil {
		return errors.New("That step is no longer waiting.")
	}
	delete(h.decide, id)
	ch <- allow
	return nil
}

// Stop ends access now. reason completes the sentence "Access ended because ...".
func (h *Helper) Stop(reason string) {
	h.mu.Lock()
	if h.st.Phase == Ended {
		h.mu.Unlock()
		return
	}
	started := h.ctx != nil
	h.st.Phase, h.st.EndReason = Ended, reason
	conn, ready := h.conn, h.ready
	if started {
		h.stop()
	}
	h.mu.Unlock()
	h.update(func(*State) {})
	go func() {
		if conn != nil && ready {
			text := ""
			if reason == timeUp {
				text = "time"
			}
			write(conn, proto.Msg{Type: proto.Bye, Text: text})
			conn.Close(websocket.StatusNormalClosure, "")
		}
		h.jobs.Wait()
		close(h.finished)
	}()
}

const timeUp = "the time was up"

// run keeps a connection to the relay until access ends.
func (h *Helper) run(ctx context.Context) {
	wait := time.Second
	first := true
	for ctx.Err() == nil {
		connected, refused := h.connect(ctx)
		if ctx.Err() != nil {
			break
		}
		if refused != "" || (first && !connected) {
			msg := refused
			if msg == "" {
				msg = "Could not reach " + strings.TrimPrefix(h.server, "https://") + ". Check the internet connection and try again."
			}
			if first {
				// Nothing was allowed yet, so the person can correct the code.
				h.mu.Lock()
				if h.st.Phase == Connecting {
					h.stop()
					h.ctx, h.stop = nil, nil
					h.st.Phase, h.st.Error, h.st.Until = Start, msg, time.Time{}
				}
				h.mu.Unlock()
				h.update(func(*State) {})
			} else {
				h.Stop("the session was closed")
			}
			return
		}
		if connected {
			first, wait = false, time.Second
		}
		h.update(func(s *State) {
			if s.Phase != Ended {
				s.Phase = Reconnecting
			}
		})
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		wait = min(wait*2, 10*time.Second)
	}
}

func (h *Helper) connect(ctx context.Context) (connected bool, refused string) {
	dial, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(dial, strings.Replace(h.server, "http", "ws", 1)+"/ws/device", nil)
	if err != nil {
		return false, ""
	}
	defer conn.CloseNow()
	conn.SetReadLimit(proto.MaxMessage)
	st, _ := h.snapshot()
	if err := write(conn, proto.Msg{Type: proto.Hello, Code: st.Code, Secret: h.secret, Until: st.Until, Device: &h.device}); err != nil {
		return false, ""
	}
	var m proto.Msg
	if err := wsjson.Read(dial, conn, &m); err != nil {
		return false, ""
	}
	if m.Type != proto.Welcome {
		if m.Text == "" {
			m.Text = "The session was refused."
		}
		return false, m.Text
	}

	h.mu.Lock()
	if h.st.Phase == Ended {
		h.mu.Unlock()
		write(conn, proto.Msg{Type: proto.Bye})
		return true, ""
	}
	h.conn, h.ready = conn, true
	var unsent []*proto.Result
	for _, r := range h.outbox {
		unsent = append(unsent, r)
	}
	h.mu.Unlock()
	h.update(func(s *State) {
		if s.Phase != Ended {
			s.Phase = Connected
		}
	})
	defer func() {
		h.mu.Lock()
		if h.conn == conn {
			h.conn, h.ready = nil, false
		}
		h.mu.Unlock()
	}()
	for _, r := range unsent {
		write(conn, proto.Msg{Type: proto.JobResult, Result: r})
	}

	done := make(chan struct{})
	defer close(done)
	go h.heartbeat(conn, done)
	for {
		var m proto.Msg
		// Not tied to ctx: Stop says goodbye on this connection first.
		if err := wsjson.Read(context.Background(), conn, &m); err != nil {
			return true, ""
		}
		switch m.Type {
		case proto.NewJob:
			if m.Job != nil {
				h.accept(ctx, *m.Job)
			}
		case proto.Ack:
			h.mu.Lock()
			delete(h.outbox, m.ID)
			h.mu.Unlock()
		case proto.Cancel:
			h.mu.Lock()
			if c := h.cancels[m.ID]; c != nil {
				c()
			}
			h.mu.Unlock()
		case proto.Pong:
			h.mu.Lock()
			if ch := h.pongs[m.ID]; ch != nil {
				close(ch)
				delete(h.pongs, m.ID)
			}
			h.mu.Unlock()
		case proto.End:
			h.Stop(m.Text)
			return true, ""
		}
	}
}

func write(conn *websocket.Conn, m proto.Msg) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, conn, m)
}

// heartbeat drops a dead connection quickly, which matters when a VPN change
// silently breaks it.
func (h *Helper) heartbeat(conn *websocket.Conn, done <-chan struct{}) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			if !h.ping(conn, 10*time.Second) {
				conn.CloseNow()
				return
			}
		}
	}
}

// ping reports whether the relay answered on this connection.
func (h *Helper) ping(conn *websocket.Conn, d time.Duration) bool {
	b := make([]byte, 6)
	rand.Read(b)
	id, ch := hex.EncodeToString(b), make(chan struct{})
	h.mu.Lock()
	h.pongs[id] = ch
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.pongs, id)
		h.mu.Unlock()
	}()
	if write(conn, proto.Msg{Type: proto.Ping, ID: id}) != nil {
		return false
	}
	select {
	case <-ch:
		return true
	case <-time.After(d):
		return false
	}
}

// send delivers a message if connected. Results are also kept in the outbox.
func (h *Helper) send(m proto.Msg) {
	h.mu.Lock()
	conn := h.conn
	h.mu.Unlock()
	if conn != nil {
		write(conn, m)
	}
}
