package netx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RangedFile reads a remote file with HTTP range requests, in blocks, so a zip's directory and a few of its
// entries can be read without downloading the whole archive. MafiaHub release zips carry the game client too;
// a server only needs a third of the bytes.
type RangedFile struct {
	ctx     context.Context
	url     string
	size    int64
	refresh func(context.Context) (string, error) // signed URLs expire; this gets a fresh one

	mu     sync.Mutex
	blocks map[int64][]byte
	order  []int64
	// Bytes fetched so far, for progress reporting.
	Fetched int64
}

const blockSize = 4 << 20
const keepBlocks = 4

// OpenRanged opens a remote file. refresh is called to get the URL and again when it has expired.
func OpenRanged(ctx context.Context, refresh func(context.Context) (string, error)) (*RangedFile, error) {
	u, err := refresh(ctx)
	if err != nil {
		return nil, err
	}
	f := &RangedFile{ctx: ctx, url: u, refresh: refresh, blocks: map[int64][]byte{}}
	var res *http.Response
	err = f.retry(func() error {
		var err error
		if res, err = f.get(0, 0); err == nil {
			res.Body.Close()
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	cr := res.Header.Get("Content-Range") // bytes 0-0/12345
	i := strings.LastIndexByte(cr, '/')
	if res.StatusCode != http.StatusPartialContent || i < 0 {
		return nil, errors.New("server does not support range requests")
	}
	if f.size, err = strconv.ParseInt(cr[i+1:], 10, 64); err != nil || f.size <= 0 {
		return nil, fmt.Errorf("bad Content-Range %q", cr)
	}
	return f, nil
}

// Size is the remote file's length.
func (f *RangedFile) Size() int64 { return f.size }

func (f *RangedFile) get(from, to int64) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		res, err := Get(f.ctx, f.url, http.Header{"Range": {fmt.Sprintf("bytes=%d-%d", from, to)}})
		if err != nil {
			return nil, err
		}
		// An expired signed URL answers 403 (or 400); get a new one once.
		if (res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusBadRequest) && attempt == 0 {
			res.Body.Close()
			if f.url, err = f.refresh(f.ctx); err != nil {
				return nil, err
			}
			continue
		}
		if res.StatusCode != http.StatusPartialContent {
			res.Body.Close()
			return nil, &statusError{res.StatusCode}
		}
		return res, nil
	}
}

func (f *RangedFile) block(n int64) ([]byte, error) {
	if b, ok := f.blocks[n]; ok {
		return b, nil
	}
	from := n * blockSize
	to := min(from+blockSize, f.size) - 1
	var b []byte
	err := f.retry(func() error {
		res, err := f.get(from, to)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if b, err = io.ReadAll(io.LimitReader(res.Body, to-from+1)); err != nil {
			return err
		}
		if int64(len(b)) != to-from+1 {
			return io.ErrUnexpectedEOF
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	f.Fetched += int64(len(b))
	f.blocks[n] = b
	f.order = append(f.order, n)
	if len(f.order) > keepBlocks {
		delete(f.blocks, f.order[0])
		f.order = f.order[1:]
	}
	return b, nil
}

// ReadAt implements io.ReaderAt.
func (f *RangedFile) ReadAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if off >= f.size {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) && off < f.size {
		b, err := f.block(off / blockSize)
		if err != nil {
			return n, err
		}
		c := copy(p[n:], b[off%blockSize:])
		n += c
		off += int64(c)
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// statusError is an answer other than 206 to a range request.
type statusError struct{ code int }

func (e *statusError) Error() string { return fmt.Sprintf("range request: HTTP %d", e.code) }

// retryWait is the pause before each new try of a block; tests shorten it.
var retryWait = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}

// retry runs fn again after a network hiccup (a reset connection, a timeout, a cut-off body, a 5xx or 429 answer),
// so one bad moment doesn't fail a download of hundreds of megabytes.
func (f *RangedFile) retry(fn func() error) error {
	err := fn()
	for _, wait := range retryWait {
		if err == nil || !transient(err) || f.ctx.Err() != nil {
			break
		}
		select {
		case <-f.ctx.Done():
			return f.ctx.Err()
		case <-time.After(wait):
		}
		err = fn()
	}
	return err
}

// transient reports an error that can pass by itself. A refused host, a bad answer or a cancelled download isn't one.
func transient(err error) bool {
	var se *statusError
	if errors.As(err, &se) {
		return se.code >= 500 || se.code == http.StatusTooManyRequests
	}
	if errors.Is(err, ErrNotAllowed) || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return true // connection refused, reset or aborted, DNS hiccups
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") || strings.Contains(msg, "forcibly closed") || strings.Contains(msg, "broken pipe")
}
