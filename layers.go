package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Keep one marker across overlapping transfers and brief gaps between ranges.
func (a *Engine) busy() func() {
	if runtime.GOOS != "android" {
		return func() {}
	}
	path := filepath.Join(a.dir, "wifi-active")
	a.radio.Lock()
	if a.radio.pending != nil {
		a.radio.pending.Stop()
		a.radio.pending = nil
	} else if a.radio.count == 0 {
		_ = os.WriteFile(path, nil, 0600)
	}
	a.radio.count++
	a.radio.Unlock()
	return func() {
		a.radio.Lock()
		defer a.radio.Unlock()
		a.radio.count--
		if a.radio.count == 0 {
			a.radio.pending = time.AfterFunc(time.Second, func() {
				a.radio.Lock()
				defer a.radio.Unlock()
				if a.radio.count == 0 {
					os.Remove(path)
					a.radio.pending = nil
				}
			})
		}
	}
}

const streams = 6

func layerSize(stage, size string) int64 {
	switch stage {
	case "raw", "tls", "disk", "hash":
	default:
		return 0
	}
	switch size {
	case "96":
		return 96 << 20
	case "1536":
		return 1536 << 20
	}
	return 0
}

// Only a paired TLS session can switch to a one-way synthetic TCP stream.
// No file names, user data, tokens or control messages ever use plaintext.
func (a *Engine) serveLayer(w http.ResponseWriter, r *http.Request) {
	stage := r.URL.Query().Get("stage")
	n := layerSize(stage, r.URL.Query().Get("size")) / streams
	h, ok := w.(http.Hijacker)
	if !ok || n == 0 || r.Method != "GET" {
		http.Error(w, "invalid benchmark", 400)
		return
	}
	defer a.busy()()
	sock, _, err := h.Hijack()
	if err != nil {
		return
	}
	defer sock.Close()
	c, ok := sock.(*tls.Conn)
	if !ok {
		return
	}
	defer c.NetConn().Close()
	c.SetDeadline(time.Now().Add(3 * time.Minute))
	block := make([]byte, 1<<20)
	rand.Read(block)
	if _, err = c.Write([]byte{1}); err != nil {
		return
	}
	var ack [1]byte
	if _, err = io.ReadFull(c, ack[:]); err != nil || ack[0] != 1 {
		return
	}
	var dst io.Writer = c
	digest := sha256.New()
	if stage == "raw" {
		dst = c.NetConn()
	}
	if stage == "hash" {
		dst = io.MultiWriter(c, digest)
	}
	for ; n > 0; n -= int64(len(block)) {
		if _, err = dst.Write(block); err != nil {
			return
		}
	}
	if stage == "hash" {
		c.Write(digest.Sum(nil))
	}
}

func (a *Engine) measureLayer(ctx context.Context, p Peer, stage string, size int64) (float64, error) {
	total := layerSize(stage, fmt.Sprint(size>>20))
	if total == 0 || total != size {
		return 0, errors.New("unsupported benchmark")
	}
	if !a.measuring.TryLock() {
		return 0, errors.New("benchmark already running")
	}
	defer a.measuring.Unlock()
	defer a.busy()()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var f *os.File
	if stage == "disk" || stage == "hash" {
		a.mu.Lock()
		dir := a.cfg.Inbox
		a.mu.Unlock()
		var err error
		f, err = os.CreateTemp(dir, ".max-layer-")
		if err != nil {
			return 0, err
		}
		defer os.Remove(f.Name())
		defer f.Close()
	}
	cfg := a.client(p.ID).Transport.(*http.Transport).TLSClientConfig.Clone()
	var conns [streams]*tls.Conn
	var digests [streams][32]byte
	n := total / streams
	parallel := func(work func(int) error) error {
		var wg sync.WaitGroup
		var once sync.Once
		var first error
		for i := range streams {
			wg.Go(func() {
				if err := work(i); err != nil {
					once.Do(func() { first = err; cancel() })
				}
			})
		}
		wg.Wait()
		return first
	}
	defer func() {
		for _, c := range conns {
			if c != nil {
				c.NetConn().Close()
			}
		}
	}()
	err := parallel(func(i int) error {
		s, err := a.peerDial(p.ID)(ctx, "tcp", p.Addr)
		if err != nil {
			return err
		}
		c := tls.Client(s, cfg)
		if err := c.HandshakeContext(ctx); err != nil {
			s.Close()
			return err
		}
		conns[i] = c
		context.AfterFunc(ctx, func() { c.NetConn().Close() })
		deadline, _ := ctx.Deadline()
		c.SetDeadline(deadline)
		if _, err = fmt.Fprintf(c, "GET /layer?stage=%s&size=%d HTTP/1.1\r\nHost: maxshare\r\n\r\n", stage, size>>20); err != nil {
			return err
		}
		var ready [1]byte
		if _, err = io.ReadFull(c, ready[:]); err != nil {
			return err
		}
		if ready[0] != 1 {
			return errors.New("benchmark unavailable. Update both devices and check pairing")
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	start := time.Now()
	err = parallel(func(i int) error {
		c := conns[i]
		if _, err := c.Write([]byte{1}); err != nil {
			return err
		}
		var src io.Reader = c
		if stage == "raw" {
			src = c.NetConn()
		}
		dst := io.Discard
		if f != nil {
			dst = io.NewOffsetWriter(f, int64(i)*n)
		}
		buf := make([]byte, 1<<20)
		for left := n; left > 0; left -= int64(len(buf)) {
			if _, err := io.ReadFull(src, buf); err != nil {
				return err
			}
			if _, err := dst.Write(buf); err != nil {
				return err
			}
		}
		if stage == "hash" {
			_, err := io.ReadFull(c, digests[i][:])
			return err
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if f != nil {
		if err = f.Sync(); err != nil {
			return 0, err
		}
	}
	if stage == "hash" {
		for i := range streams {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			sum := sha256.New()
			if _, err = io.CopyN(sum, io.NewSectionReader(f, int64(i)*n, n), n); err != nil {
				return 0, err
			}
			if !bytes.Equal(sum.Sum(nil), digests[i][:]) {
				return 0, errors.New("benchmark SHA-256 mismatch")
			}
		}
	}
	return float64(total) / 1e6 / time.Since(start).Seconds(), ctx.Err()
}
