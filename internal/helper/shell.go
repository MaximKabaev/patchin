package helper

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/MaximKabaev/patchin/internal/proto"
)

// runShell runs a command in the system's normal shell with the rights of the
// person, or through the system's own password prompt when Admin is set.
func runShell(ctx context.Context, j proto.Job, lang string) *proto.Result {
	if j.Timeout <= 0 {
		j.Timeout = 120
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(j.Timeout)*time.Second)
	defer cancel()
	if j.Admin {
		return runAdmin(ctx, j, lang)
	}
	name, args, cleanup, err := shellCommand(j.Cmd)
	if err != nil {
		return failed(ctx, err)
	}
	defer cleanup()
	return run(ctx, j.Dir, name, args...)
}

func run(ctx context.Context, dir, name string, args ...string) *proto.Result {
	cmd := exec.Command(name, args...)
	var stdout, stderr capture
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 2 * time.Second // a background child may keep the pipes open
	cmd.Dir = expand(dir)
	if dir == "" {
		cmd.Dir, _ = os.UserHomeDir()
	}
	prepare(cmd)
	if err := cmd.Start(); err != nil {
		return failed(ctx, err)
	}
	exited := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			killTree(cmd)
		case <-exited:
		}
	}()
	err := cmd.Wait()
	close(exited)

	r := &proto.Result{Status: proto.OK, Exit: cmd.ProcessState.ExitCode(),
		Stdout: stdout.String(), Stderr: stderr.String(), Truncated: stdout.cut() || stderr.cut()}
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		r.Status = proto.TimedOut
	case ctx.Err() != nil:
		r.Status = proto.Cancelled
	case err != nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay):
		r.Status, r.Error = proto.Failed, err.Error()
	}
	return r
}

// capture keeps the beginning and the end of long output.
type capture struct {
	mu   sync.Mutex
	head []byte
	tail []byte
	lost int
}

const half = proto.MaxStream / 2

func (c *capture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(p)
	if room := half - len(c.head); room > 0 {
		k := min(room, len(p))
		c.head = append(c.head, p[:k]...)
		p = p[k:]
	}
	c.tail = append(c.tail, p...)
	if len(c.tail) > 2*half {
		drop := len(c.tail) - half
		c.lost += drop
		c.tail = append([]byte{}, c.tail[drop:]...)
	}
	return n, nil
}

func (c *capture) cut() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lost > 0 || len(c.tail) > half
}

func (c *capture) String() string {
	cut := c.cut()
	c.mu.Lock()
	defer c.mu.Unlock()
	var b bytes.Buffer
	b.Write(c.head)
	if cut {
		b.WriteString("\n... output shortened ...\n")
	}
	b.Write(c.tail[max(0, len(c.tail)-half):])
	return strings.TrimPrefix(strings.ToValidUTF8(b.String(), "\uFFFD"), "\uFEFF")
}
