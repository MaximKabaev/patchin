// Package proto defines the messages exchanged between a helper (the device
// being fixed) and the relay.
package proto

import "time"

const (
	MaxMessage = 4 << 20   // one WebSocket message
	MaxStream  = 512 << 10 // stdout or stderr kept per command
	MaxBlob    = 500 << 20 // one transferred file
	ChunkSize  = 4 << 20   // file transfers are split so slow links survive proxy timeouts
	MaxSession = 8 * time.Hour
)

type Device struct {
	OS      string `json:"os"`
	Version string `json:"version"`
	Arch    string `json:"arch"`
	Host    string `json:"host"`
	User    string `json:"user"`
	Home    string `json:"home"`
	Helper  string `json:"helper"`
	Lang    string `json:"lang"` // the language the person uses: en or ru
}

// Job kinds.
const (
	Exec = "exec"
	Put  = "put" // relay -> device
	Get  = "get" // device -> relay
)

type Job struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Cmd      string `json:"cmd,omitempty"`
	Dir      string `json:"dir,omitempty"`
	Why      string `json:"why,omitempty"` // plain-language reason, shown to the person
	Timeout  int    `json:"timeout,omitempty"`
	Admin    bool   `json:"admin,omitempty"`
	Ask      bool   `json:"ask,omitempty"` // must be approved on the device
	Rollback string `json:"rollback,omitempty"`
	// RollbackAfter is how long the helper waits to reach the relay again
	// before it undoes the command.
	RollbackAfter int    `json:"rollback_after,omitempty"`
	Path          string `json:"path,omitempty"`
	Size          int64  `json:"size,omitempty"`
	SHA256        string `json:"sha256,omitempty"`
}

// Job states.
const (
	Queued  = "queued"
	Sent    = "sent"
	Asking  = "asking"
	Running = "running"
	Done    = "done"
)

// Result statuses.
const (
	OK         = "ok" // the command ran; see Exit
	Denied     = "denied"
	TimedOut   = "timeout"
	Cancelled  = "cancelled"
	Failed     = "error"
	RolledBack = "rolled_back"
)

type Result struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Exit      int    `json:"exit"`
	Stdout    string `json:"stdout,omitempty"`
	Stderr    string `json:"stderr,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Millis    int64  `json:"ms"`
	Error     string `json:"error,omitempty"`
	Size      int64  `json:"size,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}

// Why access ended. The UIs translate these.
const (
	Stopped    = "stopped"     // the person stopped it
	TimeUp     = "time_up"     //
	ByOperator = "operator"    //
	PageClosed = "page_closed" // the person closed the app's page
	Unused     = "unused"      // nobody used the link in time
	Closed     = "closed"      // the relay no longer knows the session
)

// Errors the person can see. The UIs translate these.
const (
	BadCode        = "bad_code"
	LinkMissing    = "link_missing"
	LinkExpired    = "link_expired"
	LinkEnded      = "link_ended"
	LinkUsed       = "link_used"
	Unreachable    = "unreachable"
	AlreadyAllowed = "already_allowed"
	NotWaiting     = "not_waiting"
	BadRequest     = "bad_request"
)

// Message types.
const (
	// device -> relay
	Hello     = "hello"
	JobState  = "state"
	JobResult = "result"
	Ping      = "ping"
	Bye       = "bye"
	// relay -> device
	Welcome = "welcome"
	Refused = "refused"
	NewJob  = "job"
	Ack     = "ack"
	Cancel  = "cancel"
	Pong    = "pong"
	End     = "end"
)

type Msg struct {
	Type   string    `json:"type"`
	Code   string    `json:"code,omitempty"`
	Secret string    `json:"secret,omitempty"`
	Until  time.Time `json:"until,omitzero"`
	Device *Device   `json:"device,omitempty"`
	Job    *Job      `json:"job,omitempty"`
	Result *Result   `json:"result,omitempty"`
	ID     string    `json:"id,omitempty"`
	State  string    `json:"state,omitempty"`
	Text   string    `json:"text,omitempty"`
}

// Alphabet leaves out characters that are easy to confuse when read aloud.
const Alphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"
const CodeLen = 6

// NormalCode upper-cases s and reports whether it is shaped like a code.
func NormalCode(s string) (string, bool) {
	out := make([]byte, 0, CodeLen)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '-' {
			continue
		}
		if c >= 'a' && c <= 'z' {
			c -= 32
		}
		ok := false
		for j := 0; j < len(Alphabet); j++ {
			ok = ok || Alphabet[j] == c
		}
		if !ok || len(out) == CodeLen {
			return "", false
		}
		out = append(out, c)
	}
	return string(out), len(out) == CodeLen
}
