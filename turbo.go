package main

import "time"

// Only retain the gap-free prefix on an interrupted parallel download.
type writePrefix struct {
	next int64
	done map[int64]int64
}

func (p *writePrefix) add(off, n int64) {
	p.done[off] = off + n
	for {
		end, ok := p.done[p.next]
		if !ok {
			return
		}
		delete(p.done, p.next)
		p.next = end
	}
}

type TurboStats struct {
	Streams, Retries int
	Buffered         bool
	ReadMS, WriteMS  int64
	Hint             string
}
type turboSample struct {
	start       time.Time
	bytes       int64
	previous    float64
	read, write time.Duration
}

func (t *turboSample) observe(now time.Time, n int, write time.Duration, limit, ceiling int) (TurboStats, bool) {
	t.bytes += int64(n)
	t.write = max(t.write, write)
	dt := now.Sub(t.start)
	if dt < 1500*time.Millisecond {
		return TurboStats{}, false
	}
	rate := float64(t.bytes) / dt.Seconds()
	s := TurboStats{Streams: limit, ReadMS: t.read.Milliseconds(), WriteMS: t.write.Milliseconds(), Buffered: t.write >= 12*time.Millisecond}
	switch {
	case t.write >= 60*time.Millisecond:
		s.Hint = "Slow storage writes observed"
		s.Streams = max(min(3, ceiling), limit-1)
	case t.previous > 0 && rate < t.previous*.75:
		s.Hint = "Throughput dip · testing fewer streams"
		s.Streams = max(min(3, ceiling), limit-1)
	case t.read >= 500*time.Millisecond:
		s.Hint = "Long wait for incoming data"
	case limit < ceiling && rate >= t.previous*.95:
		s.Streams++
		s.Hint = "Testing another stream"
	default:
		s.Hint = "No sustained slowdown detected"
	}
	*t = turboSample{start: now, previous: rate}
	return s, true
}
