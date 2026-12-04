package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/store"
)

// Job is a long-running task (install, game update) the UI follows by polling.
type Job struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	ServerID string    `json:"serverId,omitempty"`
	Stage    string    `json:"stage"`
	Done     int64     `json:"done"`
	Total    int64     `json:"total"`
	Finished bool      `json:"finished"`
	Error    string    `json:"error,omitempty"`
	Result   any       `json:"result,omitempty"`
	Started  time.Time `json:"startedAt"`

	mu sync.Mutex
}

func (j *Job) Set(stage string, done, total int64) {
	j.mu.Lock()
	j.Stage, j.Done, j.Total = stage, done, total
	j.mu.Unlock()
}

// Snapshot is a copy safe to encode.
func (j *Job) Snapshot() Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	return Job{ID: j.ID, Kind: j.Kind, ServerID: j.ServerID, Stage: j.Stage, Done: j.Done, Total: j.Total, Finished: j.Finished, Error: j.Error, Result: j.Result, Started: j.Started}
}

type Jobs struct {
	mu     sync.Mutex
	jobs   map[string]*Job
	closed bool // the panel is shutting down or installing its own update
}

var errClosing = errors.New("LatchAdmin is shutting down or installing an update; try again when it's back")

func newJobs() *Jobs { return &Jobs{jobs: map[string]*Job{}} }

// Start runs fn in the background. Only one job per server at a time.
func (js *Jobs) Start(kind, serverID string, fn func(ctx context.Context, j *Job) (any, error)) (*Job, error) {
	js.mu.Lock()
	if js.closed {
		js.mu.Unlock()
		return nil, errClosing
	}
	for id, j := range js.jobs {
		s := j.Snapshot()
		if s.Finished && time.Since(s.Started) > time.Hour {
			delete(js.jobs, id)
			continue
		}
		if serverID != "" && s.ServerID == serverID && !s.Finished {
			js.mu.Unlock()
			return nil, errBusy
		}
	}
	j := &Job{ID: store.NewID(), Kind: kind, ServerID: serverID, Stage: "queued", Started: time.Now()}
	js.jobs[j.ID] = j
	js.mu.Unlock()
	go func() {
		var res any
		var err error
		func() {
			// A bug in one job must not take the whole panel (and every game server) down with it.
			defer func() {
				if r := recover(); r != nil {
					log.Printf("job %s (%s) panicked: %v\n%s", j.ID, kind, r, debug.Stack())
					err = fmt.Errorf("the %s job failed unexpectedly: %v", kind, r)
				}
			}()
			res, err = fn(context.Background(), j)
		}()
		j.mu.Lock()
		j.Finished, j.Result = true, res
		if err != nil {
			j.Error = err.Error()
		}
		j.mu.Unlock()
	}()
	return j, nil
}

func (js *Jobs) Get(id string) (*Job, bool) {
	js.mu.Lock()
	defer js.mu.Unlock()
	j, ok := js.jobs[id]
	return j, ok
}

// setServer ties a job to the server it created (an install, once the server is added).
func (j *Job) setServer(id string) {
	j.mu.Lock()
	j.ServerID = id
	j.mu.Unlock()
}

// close refuses new jobs; reopen allows them again.
func (js *Jobs) close() {
	js.mu.Lock()
	js.closed = true
	js.mu.Unlock()
}

func (js *Jobs) reopen() {
	js.mu.Lock()
	js.closed = false
	js.mu.Unlock()
}

// Busy reports whether any job is still running.
func (js *Jobs) Busy() bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	for _, j := range js.jobs {
		if !j.Snapshot().Finished {
			return true
		}
	}
	return false
}

// Wait blocks until no job runs, or the timeout passes.
func (js *Jobs) Wait(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for js.Busy() && time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
	}
}

// Active returns the unfinished job for a server, if any.
func (js *Jobs) Active(serverID string) *Job {
	js.mu.Lock()
	defer js.mu.Unlock()
	for _, j := range js.jobs {
		if s := j.Snapshot(); s.ServerID == serverID && !s.Finished {
			return j
		}
	}
	return nil
}
