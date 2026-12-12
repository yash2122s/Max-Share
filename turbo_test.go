package main

import (
	"testing"
	"time"
)

func TestResumeGap(t *testing.T) {
	p := writePrefix{next: 100, done: map[int64]int64{}}
	p.add(120, 10)
	p.add(100, 10)
	if p.next != 110 {
		t.Fatal("skipped a hole", p.next)
	}
	p.add(110, 10)
	if p.next != 130 || len(p.done) != 0 {
		t.Fatal("lost contiguous bytes")
	}
}

func TestDiagnosticsPreserveWorkers(t *testing.T) {
	start := time.Now()
	sample := turboSample{start: start}
	stats := TurboStats{Streams: 6}
	for i := 1; i <= 5; i++ {
		sample.observe(&stats, start.Add(time.Duration(i)*2*time.Second), time.Second, 80*time.Millisecond)
		if stats.Streams != 6 || stats.WriteMS != 80 || stats.ReadMS != 1000 {
			t.Fatal(stats)
		}
	}
}
