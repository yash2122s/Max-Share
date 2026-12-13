package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRoleSelection(t *testing.T) {
	k := Link{Model: "Redmi K20 Pro", Host: true, Five: true}
	x := Link{Model: "2201122G", Five: true, AX: true}
	if prefer(k, x, Calibration{}) || !prefer(x, k, Calibration{}) || !prefer(k, x, Calibration{75, 30}) {
		t.Fatal("role")
	}
	k.Role = "here"
	if !prefer(k, x, Calibration{20, 70}) {
		t.Fatal("override")
	}
}
func TestGrantRecovery(t *testing.T) {
	a, _ := node(t)
	var paths []string
	for _, name := range []string{"one", "two"} {
		file := filepath.Join(t.TempDir(), name)
		if e := os.WriteFile(file, []byte(name), 0600); e != nil {
			t.Fatal(e)
		}
		g, e := a.registerGrant([]string{file}, "peer")
		if e != nil {
			t.Fatal(e)
		}
		paths = append(paths, g[0])
	}
	b, e := newEngine(a.dir, t.TempDir(), "test")
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range paths {
		if _, _, ok := b.resolveGrant(s, "peer"); !ok {
			t.Fatal("lost grant")
		}
		if _, _, ok := b.resolveGrant(s, "other"); ok {
			t.Fatal("wrong peer")
		}
	}
}
func TestDirectNeverFallsBack(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	pairNodes(t, a, b, p)
	j := &Job{Peer: p.ID, Mode: "Direct Hotspot", State: "Queued", Created: time.Now()}
	b.run(j)
	if !strings.Contains(j.Detail, "fallback blocked") {
		t.Fatal(j.Detail)
	}
}

func TestPairCalibration(t *testing.T) {
	a, p := node(t)
	b, q := node(t)
	pairNodes(t, a, b, p)
	for _, here := range []bool{true, false} {
		a.mu.Lock()
		a.direct = &directSession{QR: true, Ready: true, Plan: directPlan{Host: here}, Peer: b.id, Addr: q.Addr}
		a.mu.Unlock()
		b.direct = &directSession{QR: true, Ready: true, Plan: directPlan{Host: !here}, Peer: a.id, Addr: p.Addr}
		if _, e := b.action(t.Context(), "link", Input{Action: "calibrate", Peer: a.id, Value: "{}"}); e != nil {
			t.Fatal(e)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	x, y := a.cfg.Scores[b.id], b.cfg.Scores[a.id]
	if x.Here <= 0 || x.There <= 0 || x.Here != y.There || x.There != y.Here {
		t.Fatal(x, y)
	}
}
