package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDirectSendEitherSide(t *testing.T) {
	host, h := node(t)
	client, _ := node(t)
	secret := token(24)
	host.direct = &directSession{Ready: true, QR: true, Plan: directPlan{Host: true}, Started: time.Now(), Invitation: secret}
	client.direct = &directSession{Ready: true, QR: true, Peer: h.ID}
	if _, e := client.pairOffline(t.Context(), client.direct, secret, host.port); e != nil {
		t.Fatal(e)
	}
	for _, ends := range [][2]*Engine{{host, client}, {client, host}} {
		src, dst := ends[0], ends[1]
		state, e := src.action(t.Context(), "state", Input{})
		if e != nil || state.(map[string]any)["activePeer"] != dst.id {
			t.Fatal("missing active peer", e)
		}
		if _, e = src.action(t.Context(), "verify", Input{Peer: dst.id}); e != nil {
			t.Fatal(e)
		}
		file := filepath.Join(t.TempDir(), "movie.bin")
		data := make([]byte, 17<<20)
		for i := 0; i < len(data); i += 4096 {
			data[i] = byte(i >> 20)
		}
		if e = os.WriteFile(file, data, 0600); e != nil {
			t.Fatal(e)
		}
		reply, e := src.action(t.Context(), "sendBatch", Input{Peer: dst.id, Paths: []string{file}, Action: "direct"})
		if e != nil {
			t.Fatal(e)
		}
		raw, _ := json.Marshal(reply)
		var offer struct{ ID, Status string }
		if json.Unmarshal(raw, &offer) != nil || offer.Status != "pending" {
			t.Fatal("expected confirmation")
		}
		accept, e := dst.action(t.Context(), "incoming", Input{ID: offer.ID, Action: "accept"})
		if e != nil {
			t.Fatal(e)
		}
		job := waitJob(t, dst, accept.(map[string]string)["JobID"])
		if job.Mode != "Direct Hotspot" || !job.Verified || job.Bytes != int64(len(data)) {
			t.Fatal(job)
		}
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	host.direct.Failure = "lost"
	if host.sessionPeerLocked() != "" {
		t.Fatal("lost session advertised")
	}
}
func TestHotspotRouteBoundToSession(t *testing.T) {
	var v struct{ hotspotRoute }
	if err := json.Unmarshal([]byte(`{"Gateway":"192.168.49.1","Proxy":44123,"Handle":998877665544}`), &v); err != nil {
		t.Fatal(err)
	}
	s := &directSession{Peer: "client", Plan: directPlan{Port: 43976}}
	const local = "127.0.0.1:44123"
	if v.target(s, "client", local) != "192.168.49.1:43976" {
		t.Fatal(v)
	}
	if v.target(s, "other", local) != "" || v.target(s, "client", "127.0.0.1:44124") != "" {
		t.Fatal("wrong peer or port")
	}
	s.Plan.Host = true
	if v.target(s, "client", local) != "" {
		t.Fatal("host used client route")
	}
}
