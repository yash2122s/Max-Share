package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Inject repeatable network pacing and storage stalls on real loopback TLS.
// These artificial delays are for regression testing, not hardware predictions.
type pacedTransport struct{ http.RoundTripper }
type pacedBody struct {
	io.ReadCloser
	count int
}

func (p pacedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	res, e := p.RoundTripper.RoundTrip(r)
	if e == nil {
		res.Body = &pacedBody{ReadCloser: res.Body}
	}
	return res, e
}
func (p *pacedBody) Read(b []byte) (int, error) {
	if p.count >= 1<<20 {
		time.Sleep(15 * time.Millisecond)
		p.count -= 1 << 20
	}
	n, e := p.ReadCloser.Read(b)
	p.count += n
	return n, e
}

type stallSink struct{ *os.File }

func (s stallSink) WriteAt(b []byte, off int64) (int, error) {
	if off%(8<<20) == 0 {
		time.Sleep(100 * time.Millisecond)
	}
	return s.File.WriteAt(b, off)
}
func BenchmarkStalls(b *testing.B) {
	src, p := node(b)
	dst, _ := node(b)
	pairNodes(b, src, dst, p)
	const size = 192 << 20
	f, e := os.Create(filepath.Join(src.cfg.Share, "sample"))
	if e != nil {
		b.Fatal(e)
	}
	if _, e = io.CopyN(f, zeros{}, size); e != nil {
		b.Fatal(e)
	}
	f.Close()
	out, e := os.CreateTemp(b.TempDir(), "out")
	if e != nil {
		b.Fatal(e)
	}
	defer out.Close()
	client := dst.client(p.ID)
	client.Transport = pacedTransport{client.Transport}
	b.SetBytes(size)
	for b.Loop() {
		if err := dst.fetchParallel(b.Context(), &Job{}, p, stallSink{out}, "sample", 0, size); err != nil {
			b.Fatal(err)
		}
		if err := out.Sync(); err != nil {
			b.Fatal(err)
		}
	}
}

type shortSink struct{}

func (shortSink) WriteAt(b []byte, off int64) (int, error) {
	time.Sleep(5 * time.Millisecond)
	return len(b) - 1, nil
}

func TestQueuedShortWrite(t *testing.T) {
	src, p := node(t)
	dst, _ := node(t)
	pairNodes(t, src, dst, p)
	file, e := os.Create(filepath.Join(src.cfg.Share, "sample"))
	if e != nil {
		t.Fatal(e)
	}
	const size = 32 << 20
	if e = file.Truncate(size); e != nil {
		t.Fatal(e)
	}
	file.Close()
	j := &Job{}
	err := dst.fetchParallel(t.Context(), j, p, shortSink{}, "sample", 0, size)
	if err != io.ErrShortWrite || j.Bytes != 0 {
		t.Fatal("failed writes counted or not propagated", err, j.Bytes)
	}
}

func TestQueueDiagnostic(t *testing.T) {
	now := time.Now()
	s := turboSample{start: now}
	stats := TurboStats{}
	s.queue(750*time.Millisecond, 250*time.Millisecond)
	s.observe(&stats, now.Add(2*time.Second), time.Second, time.Millisecond)
	if stats.BlockedPct != 25 || s.waiting != 0 {
		t.Fatal(stats, s)
	}
}
