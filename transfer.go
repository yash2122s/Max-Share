package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Meta struct {
	Size     int64
	Dir      bool
	Modified int64
}
type Job struct {
	Outgoing                            bool
	ID, Peer, Path, Dest, State, Detail string
	Mode                                string
	Verified                            bool
	Items                               []string
	Bytes, Total                        int64
	Speed                               float64
	Turbo                               TurboStats
	Created                             time.Time
	cancel                              context.CancelFunc
	running                             bool
	meter                               rateMeter
}

func serveChunk(w http.ResponseWriter, r *http.Request, f *os.File, size int64) error {
	offset, e := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if e != nil || offset < 0 || offset > size {
		return errors.New("invalid offset")
	}
	n, e := strconv.ParseInt(r.URL.Query().Get("n"), 10, 64)
	if e != nil || n < 1 || n > 32<<20 {
		return errors.New("invalid chunk size")
	}
	n = min(n, size-offset)
	w.Header().Set("Content-Length", fmt.Sprint(n))
	bp := transferBufPool.Get().(*[]byte)
	buf := *bp
	defer transferBufPool.Put(bp)
	_, e = io.CopyBuffer(w, io.NewSectionReader(f, offset, n), buf)
	return e
}

// Eight 250 ms buckets of completed writes. Resumed bytes never enter the meter.
type rateMeter struct {
	start   time.Time
	last    int64
	buckets [8]int64
}

func (m *rateMeter) add(now time.Time, n int64) {
	if m.start.IsZero() {
		m.start = now
	}
	tick := int64(now.Sub(m.start) / (250 * time.Millisecond))
	for i := max(m.last+1, tick-7); i <= tick; i++ {
		m.buckets[i%8] = 0
	}
	m.last = tick
	m.buckets[tick%8] += n
}

func (m rateMeter) rate(now time.Time) float64 {
	if m.start.IsZero() || now.Sub(m.start) < 250*time.Millisecond {
		return 0
	}
	m.add(now, 0)
	var total int64
	for _, n := range m.buckets {
		total += n
	}
	elapsed := now.Sub(m.start) - time.Duration(max(0, m.last-7))*250*time.Millisecond
	return float64(total) / elapsed.Seconds()
}

func (j Job) snapshot() Job {
	if !j.Outgoing && j.State == "Transferring" {
		j.Speed = j.meter.rate(time.Now())
	}
	return j
}

func (a *Engine) recordBytes(j *Job, n int64) {
	a.mu.Lock()
	j.Bytes += n
	j.meter.add(time.Now(), n)
	a.mu.Unlock()
}
func (a *Engine) enqueue(peer, s string) (string, error) {
	return a.enqueueBatch(peer, []string{s}, "LAN")
}

func displayNameForItem(s string) string {
	b := path.Base(s)
	if strings.HasPrefix(s, "grant/") {
		if i := strings.IndexByte(b, '-'); i >= 0 && i+1 < len(b) {
			return b[i+1:]
		}
	}
	return b
}

func (a *Engine) enqueueBatch(peer string, items []string, mode string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(items) == 0 {
		return "", errors.New("select a file or folder")
	}
	for _, s := range items {
		if !pathOK(s) || s == "." {
			return "", errors.New("select a file or folder")
		}
	}
	active := 0
	for _, j := range a.cfg.Jobs {
		if j.State != "Complete" && j.State != "Failed" && j.State != "Cancelled" {
			active++
		}
	}
	if active >= 128 {
		return "", errors.New("queue full")
	}
	dest, e := os.MkdirTemp(a.cfg.Inbox, "Transfer-")
	if e != nil {
		return "", e
	}
	label := displayNameForItem(items[0])
	if len(items) > 1 {
		label = fmt.Sprintf("%s (+%d more)", label, len(items)-1)
	}
	if mode == "" {
		mode = "LAN"
	}
	j := &Job{ID: token(12), Peer: peer, Path: label, Items: append([]string(nil), items...), Dest: dest, Mode: mode, State: "Queued", Created: time.Now()}
	a.cfg.Jobs[j.ID] = j
	if e = a.save(); e != nil {
		delete(a.cfg.Jobs, j.ID)
		os.Remove(dest)
		return "", e
	}
	go a.run(j)
	return j.ID, nil
}
func (a *Engine) run(j *Job) {
	a.mu.Lock()
	if j.running || j.State == "Paused" || j.State == "Complete" {
		a.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.running = true
	j.cancel = cancel
	a.mu.Unlock()
	var err error
	defer func() {
		cancel()
		a.mu.Lock()
		defer a.mu.Unlock()
		j.running = false
		j.cancel = nil
		j.Speed = 0
		if j.State != "Paused" && j.State != "Cancelled" {
			if err != nil {
				j.State = "Failed"
				j.Detail = err.Error()
			} else {
				j.State = "Complete"
				j.Verified = true
				j.Detail = ""
			}
		}
		_ = a.save()
	}()
	select {
	case a.workers <- struct{}{}:
		defer func() { <-a.workers }()
	case <-ctx.Done():
		err = ctx.Err()
		return
	}
	for delay := time.Second; ; delay = min(delay*2, 30*time.Second) {
		p, ok := a.peer(j.Peer)
		if !ok {
			err = errors.New("device trust revoked")
			return
		}
		a.mu.Lock()
		if ctx.Err() != nil {
			a.mu.Unlock()
			err = ctx.Err()
			return
		}
		j.meter = rateMeter{}
		j.State = "Transferring"
		j.Detail = ""
		j.Bytes = 0
		j.Total = 0
		a.mu.Unlock()
		err = a.fetchTree(ctx, j, p)
		if err == nil || ctx.Err() != nil {
			return
		}
		var ne net.Error
		if !errors.As(err, &ne) && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return
		}
		a.mu.Lock()
		if ctx.Err() != nil {
			a.mu.Unlock()
			return
		}
		j.State = "Reconnecting"
		j.Turbo.Retries++
		j.Detail = err.Error()
		j.Speed = 0
		a.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
func (a *Engine) control(id, cmd string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.cfg.Jobs[id]
	if j == nil {
		return errors.New("unknown transfer")
	}
	if cmd == "pause" && j.State != "Complete" && j.State != "Cancelled" {
		j.State = "Paused"
		if j.cancel != nil {
			j.cancel()
		}
	} else if cmd == "cancel" && j.State != "Complete" && j.State != "Cancelled" {
		j.State = "Cancelled"
		j.Speed = 0
		if j.cancel != nil {
			j.cancel()
		}
	} else if cmd == "resume" && !j.running && (j.State == "Paused" || j.State == "Failed") {
		j.State = "Queued"
		go a.run(j)
	} else {
		return errors.New("transfer is changing state")
	}
	return a.save()
}
func (a *Engine) getJSON(ctx context.Context, p Peer, route, s string, v any) error {
	r, e := a.request(ctx, p, route, url.Values{"path": {s}}, nil)
	if e != nil {
		return e
	}
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

type task struct {
	s, local string
	m        Meta
}

func (a *Engine) fetchTree(ctx context.Context, j *Job, p Peer) error {
	root, e := os.OpenRoot(j.Dest)
	if e != nil {
		return e
	}
	defer root.Close()
	// Work files live alongside the job, in a private per-job staging directory.
	stagePath := filepath.Join(j.Dest, ".maxshare-"+j.ID)
	if e = os.MkdirAll(stagePath, 0700); e != nil {
		return e
	}
	stage, e := os.OpenRoot(stagePath)
	if e != nil {
		return e
	}
	defer stage.Close()
	var files []task
	var visit func(string, string, int) error
	visit = func(s, local string, depth int) error {
		if depth > 256 {
			return errors.New("folder depth exceeds 256")
		}
		var m Meta
		if e := a.getJSON(ctx, p, "/meta", s, &m); e != nil {
			return e
		}
		if !m.Dir {
			if m.Size < 0 {
				return errors.New("invalid size")
			}
			files = append(files, task{s, local, m})
			a.mu.Lock()
			j.Total += m.Size
			a.mu.Unlock()
			return nil
		}
		if e := root.MkdirAll(local, 0700); e != nil {
			return e
		}
		var ls []Entry
		if e := a.getJSON(ctx, p, "/list", s, &ls); e != nil {
			return e
		}
		for _, v := range ls {
			if !pathOK(v.Name) || v.Name == "." || path.Base(v.Name) != v.Name {
				return errors.New("invalid remote filename")
			}
			if e := visit(path.Join(s, v.Name), path.Join(local, v.Name), depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	items := j.Items
	if len(items) == 0 {
		items = []string{j.Path}
	}
	for _, item := range items {
		if e = visit(item, displayNameForItem(item), 0); e != nil {
			return e
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	queue := make(chan task)
	var first error
	var once sync.Once
	for i := 0; i < min(len(files), 3); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range queue {
				if e := a.fetchFile(ctx, j, p, root, stage, f); e != nil {
					once.Do(func() { first = e; cancel() })
					return
				}
			}
		}()
	}
loop:
	for _, f := range files {
		select {
		case queue <- f:
		case <-ctx.Done():
			break loop
		}
	}
	close(queue)
	wg.Wait()
	if first != nil {
		return first
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	stage.Close()
	_ = os.Remove(stagePath)
	return nil
}
func digest(f *os.File) (string, error) {
	h := sha256.New()
	_, e := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), e
}
func (a *Engine) fetchFile(ctx context.Context, j *Job, p Peer, root, stage *os.Root, t task) error {
	var want string
	if e := a.getJSON(ctx, p, "/hash", t.s, &want); e != nil {
		return e
	}
	if len(want) != 64 {
		return errors.New("invalid SHA-256")
	}
	if f, e := root.Open(t.local); e == nil {
		sum, e := digest(f)
		f.Close()
		if e == nil && sum == want {
			a.mu.Lock()
			j.Bytes += t.m.Size
			a.mu.Unlock()
			return nil
		}
		return fmt.Errorf("destination exists: %s", t.local)
	}
	part := fingerprint([]byte(t.local + "\x00" + want))
	f, e := stage.OpenFile(part, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	offset, e := f.Seek(0, io.SeekEnd)
	if e != nil {
		return e
	}
	if offset > t.m.Size {
		return errors.New("partial file exceeds source size")
	}
	a.mu.Lock()
	j.Bytes += offset
	a.mu.Unlock()
	block := int64(8 << 20)
	var buf []byte
	if t.m.Size-offset >= 16<<20 {
		if e := a.fetchParallel(ctx, j, p, f, t.s, offset, t.m.Size); e != nil {
			return e
		}
		offset = t.m.Size
	} else if offset < t.m.Size {
		bp := transferBufPool.Get().(*[]byte)
		defer transferBufPool.Put(bp)
		buf = *bp
	}
	for offset < t.m.Size {
		n := min(block, t.m.Size-offset)
		start := time.Now()
		r, e := a.request(ctx, p, "/read", url.Values{"path": {t.s}, "offset": {fmt.Sprint(offset)}, "n": {fmt.Sprint(n)}}, nil)
		if e != nil {
			return e
		}
		if r.ContentLength != n {
			r.Body.Close()
			return errors.New("source length changed")
		}
		w, e := io.CopyBuffer(f, io.LimitReader(r.Body, n), buf)
		r.Body.Close()
		if e != nil {
			return e
		}
		if w != n {
			return io.ErrUnexpectedEOF
		}
		offset += w
		elapsed := time.Since(start).Seconds()
		rate := float64(w) / elapsed
		a.recordBytes(j, w)
		block = max(1<<20, min(32<<20, int64(rate*.25)))
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	got, e := digest(f)
	f.Close()
	if e != nil {
		return e
	}
	if got != want {
		stage.Remove(part)
		return errors.New("SHA-256 mismatch; retry to read the current source")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return root.Rename(filepath.Join(filepath.Base(stage.Name()), part), filepath.FromSlash(t.local))
}

var transferBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 1<<20)
		return &b
	},
}

func (a *Engine) fetchParallel(ctx context.Context, j *Job, p Peer, f io.WriterAt, remotePath string, offset, size int64) error {
	workers := 6
	// Spend the extra sockets only on a single large direct transfer.
	if j.Mode == "Direct Hotspot" && size-offset >= 256<<20 && len(a.workers) == 1 && len(j.Items) <= 1 {
		workers = 8
	}
	return a.fetchRanges(ctx, j, p, f, remotePath, offset, size, workers)
}

func (a *Engine) fetchRanges(ctx context.Context, j *Job, p Peer, f io.WriterAt, remotePath string, offset, size int64, workers int) error {
	type chunk struct {
		off, n int64
	}
	const chunkSize = int64(16 << 20)
	prefix := writePrefix{next: offset, done: make(map[int64]int64)}
	var progress sync.Mutex
	var limit atomic.Int32
	limit.Store(int32(workers))
	var tune turboSample
	tune.start = time.Now()
	a.mu.Lock()
	j.Turbo.Streams = workers
	a.mu.Unlock()
	ch := make(chan chunk, 12)
	dispatchDone := make(chan struct{})
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	setErr := func(e error) {
		if e == nil {
			return
		}
		errMu.Lock()
		if firstErr == nil {
			firstErr = e
			cancel()
		}
		errMu.Unlock()
	}

	// Keep sockets draining while storage absorbs bursts. Bound queued data to
	// four blocks plus one write per stream, even for multi-gigabyte files.
	type block struct {
		buf *[]byte
		n   int
		off int64
	}
	writes := make(chan block, 4)
	var buffered atomic.Bool
	write := func(b block) {
		start := time.Now()
		n, err := f.WriteAt((*b.buf)[:b.n], b.off)
		if err != nil {
			setErr(err)
		} else if n != b.n {
			setErr(io.ErrShortWrite)
		} else {
			// At 80 MB/s a 1 MiB block arrives about every 13 ms.
			// Keep the inline path on fast storage until a write stalls.
			elapsed := time.Since(start)
			progress.Lock()
			prefix.add(b.off, int64(n))
			if elapsed >= 12*time.Millisecond {
				buffered.Store(true)
			}
			if stats, ready := tune.observe(time.Now(), n, elapsed, int(limit.Load()), workers); ready {
				limit.Store(int32(stats.Streams))
				buffered.Store(stats.Buffered)
				a.mu.Lock()
				stats.Retries = j.Turbo.Retries
				j.Turbo = stats
				a.mu.Unlock()
			}
			progress.Unlock()
			a.recordBytes(j, int64(n))
		}
	}
	var writers sync.WaitGroup
	for range workers {
		writers.Add(1)
		go func() {
			defer writers.Done()
			for b := range writes {
				if pctx.Err() == nil {
					write(b)
				}
				transferBufPool.Put(b.buf)
			}
		}()
	}
	for index := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bp := transferBufPool.Get().(*[]byte)
			defer func() { transferBufPool.Put(bp) }()
			for {
				for index >= int(limit.Load()) {
					select {
					case <-pctx.Done():
						return
					case <-dispatchDone:
						return
					case <-time.After(150 * time.Millisecond):
					}
				}
				c, ok := <-ch
				if !ok {
					return
				}
				if pctx.Err() != nil {
					return
				}
				r, e := a.request(pctx, p, "/read", url.Values{"path": {remotePath}, "offset": {fmt.Sprint(c.off)}, "n": {fmt.Sprint(c.n)}}, nil)
				if e != nil {
					setErr(e)
					return
				}
				if r.ContentLength != c.n {
					r.Body.Close()
					setErr(errors.New("source length changed"))
					return
				}
				pos := c.off
				rem := c.n
				last := time.Now()
				for rem > 0 {
					if pctx.Err() != nil {
						r.Body.Close()
						return
					}
					buf := *bp
					toRead := int64(len(buf))
					if rem < toRead {
						toRead = rem
					}
					nr, re := io.ReadFull(r.Body, buf[:toRead])
					wait := time.Since(last)
					progress.Lock()
					tune.read = max(tune.read, wait)
					progress.Unlock()
					if re != nil {
						r.Body.Close()
						setErr(re)
						return
					}
					b := block{bp, nr, pos}
					if !buffered.Load() {
						write(b)
					} else {
						select {
						case writes <- b:
							bp = transferBufPool.Get().(*[]byte)
						case <-pctx.Done():
							r.Body.Close()
							return
						}
					}
					pos += int64(nr)
					rem -= int64(nr)
					last = time.Now()
				}
				r.Body.Close()
			}
		}()
	}

	for off := offset; off < size; off += chunkSize {
		n := min(chunkSize, size-off)
		select {
		case <-pctx.Done():
			break
		case ch <- chunk{off: off, n: n}:
		}
		if pctx.Err() != nil {
			break
		}
	}
	close(ch)
	close(dispatchDone)
	wg.Wait()
	close(writes)
	writers.Wait()
	if firstErr != nil || ctx.Err() != nil {
		if file, ok := f.(*os.File); ok {
			if e := file.Truncate(prefix.next); e != nil {
				return e
			}
		}
	}
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}
