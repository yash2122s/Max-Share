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

func TestTurboAdapts(t *testing.T) {
	start := time.Now()
	sample := turboSample{start: start}
	for i, step := range []struct {
		bytes       int
		write       time.Duration
		limit, want int
		buffer      bool
	}{
		{160000000, time.Millisecond, 8, 8, false},
		{60000000, time.Millisecond, 8, 7, false},
		{60000000, 80 * time.Millisecond, 7, 6, true},
		{80000000, time.Millisecond, 6, 7, false},
		{10000000, 80 * time.Millisecond, 3, 3, true},
	} {
		st, ok := sample.observe(start.Add(time.Duration(i+1)*2*time.Second), step.bytes, step.write, step.limit, 8)
		if !ok || st.Streams != step.want || st.Buffered != step.buffer {
			t.Fatalf("sample %d: %+v", i, st)
		}
	}
}
