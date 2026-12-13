package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"sync/atomic"
	"time"
)

type Link struct {
	Radio, Model, Role string
	Five, Six, AX      bool
	Host, Measured     bool
	Score              float64
	Sender             string
}
type Calibration struct{ Here, There float64 }

func rank(l Link) int {
	n := 0
	if l.Five {
		n += 2
	}
	if l.Six {
		n++
	}
	if l.AX {
		n += 2
	}
	if l.Model == "2201122G" {
		n += 8
	}
	return n
}
func prefer(a, b Link, c Calibration) bool {
	if a.Role == "here" || a.Role == "there" {
		return a.Role == "here"
	}
	if b.Role == "here" || b.Role == "there" {
		return b.Role == "there"
	}
	if c.Here > 0 && c.There > 0 && c.Here != c.There {
		return c.Here > c.There
	}
	if rank(a) == rank(b) {
		return a.Host
	}
	return rank(a) > rank(b)
}
func (a *Engine) localLink(id string) Link {
	l := a.info
	l.Sender = ""
	l.Host = a.direct != nil && a.direct.Plan.Host
	c := a.cfg.Scores[id]
	l.Score = c.Here
	if !l.Host {
		l.Score = c.There
	}
	if m := a.timing[id]; time.Since(m.at) < 6*time.Second {
		l.Sender = m.msg
	}
	return l
}
func (a *Engine) exchange(w http.ResponseWriter, r *http.Request, id string) {
	var v Link
	if r.Method != "POST" || decode(r, &v) != nil || len(v.Radio) > 1024 || len(v.Model) > 100 {
		http.Error(w, "bad link", 400)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sessionPeerLocked() != id {
		http.Error(w, "direct link lost", 409)
		return
	}
	if v.Measured && v.Host != a.direct.Plan.Host && v.Score > 0 && v.Score < 1e6 {
		c := a.cfg.Scores[id]
		if v.Host {
			c.There = v.Score
		} else {
			c.Here = v.Score
		}
		a.cfg.Scores[id] = c
		if err := a.save(); err != nil {
			http.Error(w, "calibration save failed", 500)
			return
		}
	}
	reply(w, a.localLink(id))
}
func (a *Engine) link(ctx context.Context, p Peer, in Input) (any, error) {
	var l Link
	if json.Unmarshal([]byte(in.Value), &l) != nil {
		return nil, errors.New("missing radio data")
	}
	a.mu.Lock()
	if a.sessionPeerLocked() != p.ID || a.direct.Addr != p.Addr {
		a.mu.Unlock()
		return nil, errors.New("Direct lost. Stop and reconnect.")
	}
	session := a.direct
	l.Measured = false
	a.info = l
	l = a.localLink(p.ID)
	a.mu.Unlock()
	if in.Action == "calibrate" {
		speed, e := a.measureLayer(ctx, p, "raw", 96<<20)
		if e != nil {
			return nil, e
		}
		a.mu.Lock()
		if a.direct != session || a.sessionPeerLocked() != p.ID {
			a.mu.Unlock()
			return nil, errors.New("route changed")
		}
		c := a.cfg.Scores[p.ID]
		if l.Host {
			c.Here = speed
		} else {
			c.There = speed
		}
		a.cfg.Scores[p.ID] = c
		e = a.save()
		l = a.localLink(p.ID)
		l.Measured = true
		a.mu.Unlock()
		if e != nil {
			return nil, e
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	r, e := a.request(ctx, p, "/link", nil, l)
	if e != nil {
		return nil, e
	}
	defer r.Body.Close()
	var remote Link
	if e = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&remote); e != nil {
		return nil, e
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.direct != session || a.sessionPeerLocked() != p.ID {
		return nil, errors.New("Direct disconnected")
	}
	c := a.cfg.Scores[p.ID]
	// Save the opposite endpoint's measurement only for a missing role.
	if remote.Host != l.Host && remote.Score > 0 && remote.Score < 1e6 && l.Score == 0 {
		if l.Host {
			c.Here = remote.Score
		} else {
			c.There = remote.Score
		}
		a.cfg.Scores[p.ID] = c
		if e = a.save(); e != nil {
			return nil, e
		}
	}
	return map[string]any{"remote": remote, "local": l, "scores": c, "here": prefer(l, remote, c)}, nil
}

type timing struct {
	at  time.Time
	msg string
}
type counter struct {
	socket *measuredSocket
	http.ResponseWriter
	a           *Engine
	id          string
	read, write time.Duration
	bytes       int
}
type countedSource struct {
	io.Reader
	c *counter
}

func (s countedSource) Read(b []byte) (int, error) {
	t := time.Now()
	n, e := s.Reader.Read(b)
	s.c.read += time.Since(t)
	return n, e
}
func (c *counter) Write(b []byte) (int, error) {
	var before int64
	if c.socket != nil {
		before = c.socket.nanos.Load()
	}
	n, e := c.ResponseWriter.Write(b)
	if c.socket != nil {
		c.write += time.Duration(c.socket.nanos.Load() - before)
	}
	c.bytes += n
	if c.bytes >= 1<<20 || e != nil {
		c.publish()
	}
	return n, e
}
func (c *counter) publish() {
	if c.bytes == 0 {
		return
	}
	label := "no long wait"
	if c.write > 50*time.Millisecond && c.write > c.read {
		label = "sender blocked on network (TCP write)"
	} else if c.read > 50*time.Millisecond {
		label = "sender blocked on storage (source/SAF)"
	}
	msg := fmt.Sprintf("%s · %.2f MiB · source %.1f ms · socket write %.1f ms", label, float64(c.bytes)/(1<<20), float64(c.read)/1e6, float64(c.write)/1e6)
	c.a.mu.Lock()
	prior := c.a.timing[c.id]
	if label != "no long wait" || time.Since(prior.at) > 2*time.Second {
		c.a.timing[c.id] = timing{time.Now(), msg}
	}
	c.a.mu.Unlock()
	c.read = 0
	c.write = 0
	c.bytes = 0
}
func source(w http.ResponseWriter, r io.Reader) io.Reader {
	if c, ok := w.(*counter); ok {
		return countedSource{r, c}
	}
	return r
}

// Both endpoints already pin each other's certificate. Never issue a fresh
// invitation while reversing the group or interrupt an active transfer.
func (a *Engine) reverseLocked(id string, plan directPlan) error {
	if runtime.GOOS != "android" || a.sessionPeerLocked() != id || a.direct.Plan.Host == plan.Host || !plan.valid() {
		return errors.New("no matching Android direct session")
	}
	for _, pt := range a.pending {
		if pt.Status == "pending" {
			return errors.New("answer pending offers first")
		}
	}
	if err := a.stopOfflineLocked(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &directSession{Peer: id, Plan: plan, QR: true, Started: time.Now(), stop: cancel, swapped: true}
	a.direct = s
	go a.configure(ctx, s)
	return nil
}

func (a *Engine) reverse(ctx context.Context, p Peer) error {
	a.mu.Lock()
	if a.sessionPeerLocked() != p.ID || a.direct.Addr != p.Addr || runtime.GOOS != "android" {
		a.mu.Unlock()
		return errors.New("connect two Android devices first")
	}
	host := a.direct.Plan.Host
	for _, j := range a.cfg.Jobs {
		if j.running {
			a.mu.Unlock()
			return errors.New("finish transfers first")
		}
	}
	a.mu.Unlock()
	nonce := token(16)
	plan := directPlan{nonce, "DIRECT-MS-" + nonce[:8], token(16), host, a.port}
	r, e := a.request(ctx, p, "/direct/reverse", nil, plan)
	if e != nil {
		return e
	}
	defer r.Body.Close()
	if e = json.NewDecoder(r.Body).Decode(&plan.Port); e != nil {
		return e
	}
	plan.Host = !host
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reverseLocked(p.ID, plan)
}

type socketKey struct{}
type measuredSocket struct {
	net.Conn
	nanos atomic.Int64
}

func (s *measuredSocket) Write(b []byte) (int, error) {
	start := time.Now()
	n, e := s.Conn.Write(b)
	s.nanos.Add(time.Since(start).Nanoseconds())
	return n, e
}

type measuredListener struct{ net.Listener }

func (l measuredListener) Accept() (net.Conn, error) {
	c, e := l.Listener.Accept()
	if e != nil {
		return nil, e
	}
	return &measuredSocket{Conn: c}, nil
}
func socketContext(ctx context.Context, c net.Conn) context.Context {
	if tc, ok := c.(*tls.Conn); ok {
		if s, ok := tc.NetConn().(*measuredSocket); ok {
			return context.WithValue(ctx, socketKey{}, s)
		}
	}
	return ctx
}
