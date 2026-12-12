package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// The receiver owns the durable transfer. The sender mirrors its status and
// forwards controls, so unplugging the sender cannot erase the receiver's job.
func (a *Engine) remoteJob(w http.ResponseWriter, r *http.Request, p Peer) {
	id := r.URL.Query().Get("id")
	a.mu.Lock()
	j := a.cfg.Jobs[id]
	if j == nil || j.Peer != p.ID {
		a.mu.Unlock()
		http.Error(w, "unknown transfer", 404)
		return
	}
	snapshot := j.snapshot()
	a.mu.Unlock()
	if r.Method == "POST" {
		var in Input
		if decode(r, &in) != nil {
			http.Error(w, "invalid control", 400)
			return
		}
		if e := a.control(id, in.Action); e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		reply(w, true)
		return
	}
	snapshot.Dest = ""
	reply(w, snapshot)
}
func (a *Engine) follow(j *Job) {
	for {
		a.mu.Lock()
		peer, id := j.Peer, j.ID
		old := j.State
		a.mu.Unlock()
		if old == "Complete" || old == "Cancelled" {
			return
		}
		p, ok := a.peer(peer)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		r, e := a.request(ctx, p, "/job", url.Values{"id": {id}}, nil)
		var update Job
		if e == nil {
			e = json.NewDecoder(r.Body).Decode(&update)
			r.Body.Close()
		}
		cancel()
		a.mu.Lock()
		if e == nil && update.ID == id {
			j.State = update.State
			j.Detail = update.Detail
			j.Total = update.Total
			j.Bytes = update.Bytes
			j.Speed = update.Speed
			j.Turbo = update.Turbo
			j.Verified = update.Verified
			if update.Mode != "" {
				j.Mode = update.Mode
			}
		} else {
			j.State = "Waiting for receiver"
			j.Speed = 0
		}
		if old != j.State {
			_ = a.save()
		}
		done := j.State == "Complete" || j.State == "Cancelled"
		a.mu.Unlock()
		if done {
			return
		}
		time.Sleep(1500 * time.Millisecond)
	}
}
func (a *Engine) outControl(ctx context.Context, in Input) error {
	a.mu.Lock()
	j := a.cfg.Outgoing[in.ID]
	a.mu.Unlock()
	if j == nil {
		return errors.New("unknown outgoing transfer")
	}
	p, ok := a.peer(j.Peer)
	if !ok {
		return errors.New("device trust revoked")
	}
	r, e := a.request(ctx, p, "/job", url.Values{"id": {in.ID}}, in)
	if e == nil {
		r.Body.Close()
	}
	return e
}
