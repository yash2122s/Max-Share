package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOfflinePairAndTransfer(t *testing.T) {
	host, h := node(t)
	phone, _ := node(t)
	secret := token(24)
	nonce := token(16)
	plan := directPlan{nonce, "DIRECT-MS-" + nonce[:8], token(16), true, host.port}
	host.direct = &directSession{Plan: plan, QR: true, Ready: true, Started: time.Now(), Invitation: secret}
	raw := offlineCode(h.ID, secret, plan)
	id, key, join, err := parseOffline(raw, phone.id)
	if err != nil || join.Host || join.Port != host.port || join.SSID != plan.SSID || key != secret || id != h.ID {
		t.Fatal(err)
	}
	for _, bad := range []string{raw + "!", raw + ":0", "maxshare:direct:"} {
		if _, _, _, err = parseOffline(bad, phone.id); err == nil {
			t.Fatal("invalid QR accepted")
		}
	}
	if _, _, _, err = parseOffline(raw, host.id); err == nil {
		t.Fatal("accepted own QR")
	}
	session := &directSession{Plan: join, Peer: id, QR: true, Ready: true}
	phone.direct = session
	if _, err = phone.pairOffline(t.Context(), session, key, host.port); err != nil {
		t.Fatal(err)
	}
	if _, err = phone.pairOffline(t.Context(), session, key, host.port); err == nil {
		t.Fatal("replayed QR")
	}
	if phone.cfg.Peers[id].Addr != "" {
		t.Fatal("proxy persisted")
	}
	host.mu.Lock()
	host.direct.Addr = "127.0.0.1:1"
	host.mu.Unlock()
	r, err := phone.request(t.Context(), h, "/direct/rejoin", nil, map[string]int{"Port": phone.port})
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if p, _ := host.peer(phone.id); p.Addr == "127.0.0.1:1" {
		t.Fatal("route not restored")
	}
	for _, ends := range [][2]*Engine{{phone, host}, {host, phone}} {
		src, dst := ends[0], ends[1]
		if err = os.WriteFile(filepath.Join(src.cfg.Share, "test.bin"), []byte("offline"), 0600); err != nil {
			t.Fatal(err)
		}
		job, err := dst.enqueueBatch(src.id, []string{"test.bin"}, "Direct Hotspot")
		if err != nil {
			t.Fatal(err)
		}
		if !waitJob(t, dst, job).Verified {
			t.Fatal("not verified")
		}
	}
}

func BenchmarkWorkers(b *testing.B) {
	src, p := node(b)
	dst, _ := node(b)
	pairNodes(b, src, dst, p)
	const size = 256 << 20
	f, err := os.Create(filepath.Join(src.cfg.Share, "sample"))
	if err != nil {
		b.Fatal(err)
	}
	if _, err = io.CopyN(f, zeros{}, size); err != nil {
		b.Fatal(err)
	}
	f.Close()
	out, err := os.CreateTemp(b.TempDir(), "sink")
	if err != nil {
		b.Fatal(err)
	}
	defer out.Close()
	for _, n := range []int{6, 8, 10} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.SetBytes(size)
			for b.Loop() {
				if err := dst.fetchRanges(context.Background(), &Job{}, p, out, "sample", 0, size, n); err != nil {
					b.Fatal(err)
				}
				if err := out.Sync(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
