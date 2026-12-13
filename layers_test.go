package main

import (
	"context"
	"os"
	"testing"
)

func TestLayers(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	if _, err := b.measureLayer(t.Context(), p, "raw", 96<<20); err == nil {
		t.Fatal("unpaired access")
	}
	pairNodes(t, a, b, p)
	for _, stage := range []string{"raw", "tls", "disk", "hash"} {
		speed, err := b.action(t.Context(), "layer", Input{Peer: p.ID, Action: stage, TotalBytes: 96 << 20})
		if err != nil || speed.(float64) <= 0 {
			t.Fatal(stage, err)
		}
		t.Logf("%s %.2f MB/s", stage, speed)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.measureLayer(ctx, p, "disk", 96<<20); err == nil {
		t.Fatal("cancellation ignored")
	}
	if files, err := os.ReadDir(b.cfg.Inbox); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}
