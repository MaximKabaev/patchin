package helper

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/MaximKabaev/patchin/internal/proto"
)

const askTimeout = 10 * time.Minute

// accept starts a job once; the relay may send the same one again after a
// reconnect.
func (h *Helper) accept(ctx context.Context, j proto.Job) {
	h.mu.Lock()
	if h.seen[j.ID] || h.st.Phase == Ended {
		h.mu.Unlock()
		return
	}
	h.seen[j.ID] = true
	jctx, cancel := context.WithCancel(ctx)
	h.cancels[j.ID] = cancel
	h.jobs.Add(1)
	h.mu.Unlock()
	h.update(func(s *State) {
		s.Items = append(s.Items, Item{ID: j.ID, Time: time.Now().UTC(), Kind: j.Kind, Why: j.Why, Cmd: j.Cmd,
			Path: j.Path, Size: j.Size, Admin: j.Admin, Rollback: j.Rollback, State: proto.Running})
		if len(s.Items) > maxItems {
			s.Items = append([]Item{}, s.Items[len(s.Items)-maxItems:]...)
		}
	})
	go func() {
		defer h.jobs.Done()
		defer cancel()
		start := time.Now()
		r := h.perform(jctx, j)
		r.ID, r.Millis = j.ID, time.Since(start).Milliseconds()
		h.mu.Lock()
		delete(h.cancels, j.ID)
		h.outbox[j.ID] = r
		h.mu.Unlock()
		h.item(j.ID, func(i *Item) {
			i.State, i.Status, i.Exit, i.Millis, i.Error = proto.Done, r.Status, r.Exit, r.Millis, r.Error
			if r.Size > 0 {
				i.Size = r.Size
			}
		})
		h.send(proto.Msg{Type: proto.JobResult, Result: r})
	}()
}

func (h *Helper) item(id string, f func(*Item)) {
	h.update(func(s *State) {
		for i := range s.Items {
			if s.Items[i].ID == id {
				f(&s.Items[i])
			}
		}
	})
}

func (h *Helper) perform(ctx context.Context, j proto.Job) *proto.Result {
	st, _ := h.snapshot()
	if j.Ask || st.AskEach {
		if r := h.ask(ctx, j.ID); r != nil {
			return r
		}
	}
	h.send(proto.Msg{Type: proto.JobState, ID: j.ID, State: proto.Running})
	switch j.Kind {
	case proto.Exec:
		return h.exec(ctx, j)
	case proto.Put:
		return h.put(ctx, j)
	case proto.Get:
		return h.get(ctx, j)
	}
	return &proto.Result{Status: proto.Failed, Error: "this version of the app does not know how to do that"}
}

// ask waits for the person's answer and returns nil if they allowed it.
func (h *Helper) ask(ctx context.Context, id string) *proto.Result {
	ch := make(chan bool, 1)
	h.mu.Lock()
	h.decide[id] = ch
	h.mu.Unlock()
	h.item(id, func(i *Item) { i.State = proto.Asking })
	h.send(proto.Msg{Type: proto.JobState, ID: id, State: proto.Asking})
	defer func() {
		h.mu.Lock()
		delete(h.decide, id)
		h.mu.Unlock()
	}()
	select {
	case ok := <-ch:
		if !ok {
			return &proto.Result{Status: proto.Denied, Error: "the person did not allow this step"}
		}
		h.item(id, func(i *Item) { i.State = proto.Running })
		return nil
	case <-ctx.Done():
		return &proto.Result{Status: proto.Cancelled}
	case <-time.After(askTimeout):
		return &proto.Result{Status: proto.Denied, Error: "nobody answered within 10 minutes"}
	}
}

func (h *Helper) exec(ctx context.Context, j proto.Job) *proto.Result {
	h.mu.Lock()
	lang := h.device.Lang
	h.mu.Unlock()
	r := runShell(ctx, j, lang)
	if j.Rollback == "" || r.Status == proto.Denied {
		return r
	}
	if h.reachable(ctx, time.Duration(j.RollbackAfter)*time.Second) {
		return r
	}
	// Runs even if access was stopped meanwhile, so nobody is left offline.
	undo := runShell(context.Background(), proto.Job{Cmd: j.Rollback, Dir: j.Dir, Admin: j.Admin, Timeout: 60}, lang)
	r.Status = proto.RolledBack
	r.Error = fmt.Sprintf("the device could not reach the relay for %d seconds, so the rollback ran (%s, exit %d) %s",
		j.RollbackAfter, undo.Status, undo.Exit, strings.TrimSpace(undo.Stdout+undo.Stderr+undo.Error))
	return r
}

// reachable waits for a full round trip to the relay made after the command.
func (h *Helper) reachable(ctx context.Context, d time.Duration) bool {
	deadline := time.Now().Add(d)
	pause := min(3*time.Second, d/4) // let the change take effect first
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pause):
		}
		h.mu.Lock()
		conn := h.conn
		h.mu.Unlock()
		if conn == nil {
			continue
		}
		if h.ping(conn, 5*time.Second) {
			return true
		}
		conn.CloseNow() // reconnect over the new route
	}
	return false
}

func (h *Helper) blobRequest(ctx context.Context, method, id, query, byteRange string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, h.server+"/dev/blob/"+id+query, body)
	if err != nil {
		return nil, err
	}
	st, _ := h.snapshot()
	req.Header.Set("X-Patchin-Code", st.Code)
	req.Header.Set("Authorization", "Bearer "+h.secret)
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	return h.http.Do(req)
}

// retry repeats a chunk while the connection recovers.
func retry(ctx context.Context, f func() error) error {
	var err error
	for i := range 8 {
		if err = f(); err == nil || ctx.Err() != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(min(i+1, 5)) * time.Second):
		}
	}
	return err
}

func failed(ctx context.Context, err error) *proto.Result {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &proto.Result{Status: proto.TimedOut}
	case ctx.Err() != nil:
		return &proto.Result{Status: proto.Cancelled}
	}
	return &proto.Result{Status: proto.Failed, Error: err.Error()}
}

func (h *Helper) put(ctx context.Context, j proto.Job) *proto.Result {
	path := expand(j.Path)
	tmp, err := os.CreateTemp(filepath.Dir(path), ".patchin-*")
	if err != nil {
		return failed(ctx, err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	sum := sha256.New()
	for off := int64(0); off < j.Size; {
		end := min(off+proto.ChunkSize, j.Size)
		var chunk []byte
		err := retry(ctx, func() error {
			resp, err := h.blobRequest(ctx, "GET", j.ID, "", fmt.Sprintf("bytes=%d-%d", off, end-1), nil)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusPartialContent {
				return errors.New("download failed: " + resp.Status)
			}
			chunk, err = io.ReadAll(io.LimitReader(resp.Body, proto.ChunkSize))
			if err == nil && int64(len(chunk)) != end-off {
				err = io.ErrUnexpectedEOF
			}
			return err
		})
		if err != nil {
			return failed(ctx, err)
		}
		if _, err := tmp.Write(chunk); err != nil {
			return failed(ctx, err)
		}
		sum.Write(chunk)
		off = end
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != j.SHA256 {
		return &proto.Result{Status: proto.Failed, Error: "the file arrived damaged"}
	}
	if err := tmp.Close(); err != nil {
		return failed(ctx, err)
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	os.Chmod(tmp.Name(), mode)
	if err := os.Rename(tmp.Name(), path); err != nil {
		return failed(ctx, err)
	}
	return &proto.Result{Status: proto.OK, Stdout: path, Size: j.Size, SHA256: j.SHA256}
}

func (h *Helper) get(ctx context.Context, j proto.Job) *proto.Result {
	path := expand(j.Path)
	st, err := os.Stat(path)
	if err != nil {
		return failed(ctx, err)
	}
	if !st.Mode().IsRegular() {
		return &proto.Result{Status: proto.Failed, Error: path + " is not a regular file"}
	}
	if st.Size() > proto.MaxBlob {
		return &proto.Result{Status: proto.Failed, Error: "the file is larger than 500 MB"}
	}
	f, err := os.Open(path)
	if err != nil {
		return failed(ctx, err)
	}
	defer f.Close()
	sum := sha256.New()
	buf := make([]byte, proto.ChunkSize)
	var off int64
	for {
		n, err := io.ReadFull(f, buf)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return failed(ctx, err)
		}
		last := err != nil
		if n > 0 || off == 0 {
			sendErr := retry(ctx, func() error {
				resp, err := h.blobRequest(ctx, "POST", j.ID, "?offset="+strconv.FormatInt(off, 10), "", bytes.NewReader(buf[:n]))
				if err != nil {
					return err
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					return errors.New("upload failed: " + resp.Status)
				}
				return nil
			})
			if sendErr != nil {
				return failed(ctx, sendErr)
			}
			sum.Write(buf[:n])
			off += int64(n)
		}
		if last || off >= proto.MaxBlob {
			break
		}
	}
	return &proto.Result{Status: proto.OK, Stdout: path, Size: off, SHA256: hex.EncodeToString(sum.Sum(nil))}
}

// expand resolves ~ and relative paths against the home folder.
func expand(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(home, p[2:])
	}
	if !filepath.IsAbs(p) {
		return filepath.Join(home, p)
	}
	return p
}
