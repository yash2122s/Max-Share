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
	Streams, Retries, BlockedPct int

	ReadMS, WriteMS int64
	Hint            string
}
type turboSample struct {
	start            time.Time
	read, write      time.Duration
	reading, waiting time.Duration
}

// Each reader reports the previous completed handoff with its next read.
func (t *turboSample) queue(read, wait time.Duration) { t.reading += read; t.waiting += wait }

// Measurements never change concurrency or the write path.
func (t *turboSample) observe(stats *TurboStats, now time.Time, read, write time.Duration) {
	t.read = max(t.read, read)
	t.write = max(t.write, write)
	if now.Sub(t.start) < 1500*time.Millisecond {
		return
	}
	stats.ReadMS = t.read.Milliseconds()
	stats.WriteMS = t.write.Milliseconds()
	stats.BlockedPct = int(100 * t.waiting / max(time.Nanosecond, t.reading+t.waiting))
	stats.Hint = "No long waits sampled"
	if stats.BlockedPct >= 20 {
		stats.Hint = "Readers waiting for the write queue"
	} else if stats.WriteMS >= 60 && stats.ReadMS >= 500 {
		stats.Hint = "Both read and write delays observed"
	} else if stats.WriteMS >= 60 {
		stats.Hint = "Slow storage writes observed"
	} else if stats.ReadMS >= 500 {
		stats.Hint = "Long wait for incoming data"
	}
	*t = turboSample{start: now}
}
