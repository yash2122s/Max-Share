package main

import (
	"context"
	"time"
)

// Only a peer that proves possession of the pinned key can update its address.
func (a *Engine) verifyAddress(p Peer, addr string) {
	defer func() { a.mu.Lock(); delete(a.probing, p.ID); a.mu.Unlock() }()
	p.Addr = addr
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, e := a.request(ctx, p, "/ping", nil, nil)
	if e != nil {
		return
	}
	r.Body.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.cfg.Peers[p.ID]; ok {
		a.cfg.Peers[p.ID] = p
		_ = a.save()
	}
}
