package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func node(t testing.TB) (*Engine, Peer) {
	t.Helper()
	d := t.TempDir()
	a, e := newEngine(filepath.Join(d, "private"), filepath.Join(d, "data"), "test")
	if e != nil {
		t.Fatal(e)
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	a.port = l.Addr().(*net.TCPAddr).Port
	s := http.Server{Handler: http.HandlerFunc(a.remote)}
	go s.Serve(tls.NewListener(l, &tls.Config{Certificates: []tls.Certificate{a.cert}, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAnyClientCert}))
	t.Cleanup(func() { s.Close() })
	return a, Peer{a.id, "test", l.Addr().String()}
}
func pairNodes(t testing.TB, a, b *Engine, p Peer) {
	t.Helper()
	a.mu.Lock()
	a.invite = token(24)
	a.expires = time.Now().Add(time.Minute)
	iv := Invitation{p.Addr, p.ID, a.invite}
	a.mu.Unlock()
	raw, _ := json.Marshal(iv)
	in := Input{Value: "maxshare:" + base64.RawURLEncoding.EncodeToString(raw)}
	if _, e := b.action(context.Background(), "pair", in); e != nil {
		t.Fatal(e)
	}
	if _, e := b.action(context.Background(), "pair", in); e == nil {
		t.Fatal("invitation replayed")
	}
}
func TestMutualTrust(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	if _, e := b.request(t.Context(), p, "/list", url.Values{"path": {"."}}, nil); e == nil {
		t.Fatal("unpaired access")
	}
	wrong := p
	wrong.ID = token(32)
	if _, e := b.request(t.Context(), wrong, "/list", nil, nil); e == nil {
		t.Fatal("accepted wrong pin")
	}
	pairNodes(t, a, b, p)
	if _, ok := a.peer(b.id); !ok {
		t.Fatal("reverse trust")
	}
	_, e := a.action(t.Context(), "forget", Input{Peer: b.id})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.request(t.Context(), p, "/list", url.Values{"path": {"."}}, nil); e == nil {
		t.Fatal("revoked access")
	}
}
func TestPathBoundary(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	pairNodes(t, a, b, p)
	for _, s := range []string{"../secret", "a/../b", "/etc/passwd", "C:/windows", "one\\two", "name:stream", "a//b", "file."} {
		if _, e := b.request(t.Context(), p, "/meta", url.Values{"path": {s}}, nil); e == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	if runtime.GOOS != "windows" {
		os.Symlink(filepath.Join(a.dir, "identity.pem"), filepath.Join(a.cfg.Share, "outside"))
		if _, e := b.request(t.Context(), p, "/hash", url.Values{"path": {"outside"}}, nil); e == nil {
			t.Fatal("symlink escape")
		}
	}
}
func TestLocalSession(t *testing.T) {
	a, _ := node(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/state", bytes.NewBufferString("{}"))
	a.admin(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = httptest.NewRecorder()
	r.Header.Set("Authorization", "Bearer "+a.session)
	a.admin(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
}
func TestLargeOffset(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	pairNodes(t, a, b, p)
	f, e := os.Create(filepath.Join(a.cfg.Share, "large"))
	if e != nil {
		t.Fatal(e)
	}
	offset := int64(5) << 30
	if _, e = f.WriteAt([]byte("abcdef"), offset); e != nil {
		f.Close()
		t.Skip(e)
	}
	f.Close()
	res, e := b.request(t.Context(), p, "/read", url.Values{"path": {"large"}, "offset": {fmt.Sprint(offset)}, "n": {"6"}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if string(out) != "abcdef" {
		t.Fatal("wrong offset")
	}
}
func waitJob(t testing.TB, a *Engine, id string) Job {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		j := *a.cfg.Jobs[id]
		a.mu.Unlock()
		if j.State == "Complete" {
			return j
		}
		if j.State == "Failed" {
			t.Fatal(j.Detail)
		}
		time.Sleep(time.Millisecond * 5)
	}
	t.Fatal("transfer timeout")
	return Job{}
}
func TestFolderAndReverseSend(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	pairNodes(t, a, b, p)
	d := filepath.Join(a.cfg.Share, "photos")
	os.MkdirAll(filepath.Join(d, "empty"), 0700)
	for _, name := range []string{"cat.jpg", "zero", "தமிழ்.txt"} {
		if e := os.WriteFile(filepath.Join(d, name), []byte(name), 0600); e != nil {
			t.Fatal(e)
		}
	}
	os.WriteFile(filepath.Join(d, "zero"), nil, 0600)
	id, e := a.action(t.Context(), "send", Input{Peer: b.id, Path: "photos"})
	if e != nil {
		t.Fatal(e)
	}
	j := waitJob(t, b, id.(string))
	for _, s := range []string{"cat.jpg", "zero", "தமிழ்.txt", "empty"} {
		if _, e := os.Stat(filepath.Join(j.Dest, "photos", s)); e != nil {
			t.Fatal(e)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(j.Dest, "photos", "cat.jpg")); string(got) != "cat.jpg" {
		t.Fatal("wrong bytes")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		done := a.cfg.Outgoing[id.(string)].State == "Complete"
		a.mu.Unlock()
		if done {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("sender history stale")
}
func TestResumeAndCorruption(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	pairNodes(t, a, b, p)
	data := bytes.Repeat([]byte("maxshare"), 1<<20)
	os.WriteFile(filepath.Join(a.cfg.Share, "movie"), data, 0600)
	for _, corrupt := range []bool{false, true} {
		dest := t.TempDir()
		j := &Job{ID: token(8), Peer: p.ID, Path: "movie", Dest: dest, State: "Paused"}
		stage := filepath.Join(dest, ".maxshare-"+j.ID)
		os.Mkdir(stage, 0700)
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		partial := append([]byte(nil), data[:len(data)/2]...)
		if corrupt {
			partial[0] ^= 1
		}
		os.WriteFile(filepath.Join(stage, fingerprint([]byte("movie\x00"+sum))), partial, 0600)
		b.mu.Lock()
		b.cfg.Jobs[j.ID] = j
		b.mu.Unlock()
		if e := b.control(j.ID, "resume"); e != nil {
			t.Fatal(e)
		}
		if corrupt {
			deadline := time.Now().Add(10 * time.Second)
			for {
				b.mu.Lock()
				state := j.State
				b.mu.Unlock()
				if state == "Failed" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("corruption accepted")
				}
				time.Sleep(time.Millisecond * 5)
			}
			if _, e := os.Stat(filepath.Join(dest, "movie")); !os.IsNotExist(e) {
				t.Fatal("published corrupt file")
			}
			if e := b.control(j.ID, "resume"); e != nil {
				t.Fatal(e)
			}
		}
		waitJob(t, b, j.ID)
		got, _ := os.ReadFile(filepath.Join(dest, "movie"))
		if !bytes.Equal(data, got) {
			t.Fatal("final bytes differ")
		}
	}
}
func TestRateWindow(t *testing.T) {
	start := time.Now()
	m := rateMeter{start: start}
	for i := 0; i < 8; i++ {
		m.add(start.Add(time.Duration(i)*250*time.Millisecond), 20e6)
	}
	if v := m.rate(start.Add(2 * time.Second)); v != 80e6 {
		t.Fatal(v)
	}
	if v := m.rate(start.Add(4 * time.Second)); v != 0 {
		t.Fatal("stale speed", v)
	}
	m.add(start.Add(4*time.Second), 1e6)
	if v := m.rate(start.Add(4100 * time.Millisecond)); v >= 1e6 || v <= 0 {
		t.Fatal("drop hidden", v)
	}
}

type delayedWriter struct{ io.WriterAt }

func (w delayedWriter) WriteAt(data []byte, off int64) (int, error) {
	if off == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	return w.WriterAt.WriteAt(data, off)
}

func TestFixedWorkerTransfer(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	pairNodes(t, a, b, p)
	data := bytes.Repeat([]byte("offset-check-"), 1400000)
	if err := os.WriteFile(filepath.Join(a.cfg.Share, "source"), data, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(t.TempDir(), "sink")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	j := &Job{}
	if err = b.fetchParallel(t.Context(), j, p, delayedWriter{f}, "source", 0, int64(len(data))); err != nil {
		t.Fatal(err)
	}
	if j.Turbo.Streams != 6 {
		t.Fatal("expected six workers", j.Turbo)
	}
	got, err := os.ReadFile(f.Name())
	if err != nil || !bytes.Equal(got, data) || j.Bytes != int64(len(data)) {
		t.Fatal("buffered output mismatch", err, j.Bytes)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err = b.fetchParallel(ctx, j, p, f, "source", 0, int64(len(data))); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestTransferMeasurement(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	pairNodes(t, a, b, p)
	const size = 128 << 20
	f, e := os.Create(filepath.Join(a.cfg.Share, "fixture"))
	if e != nil {
		t.Fatal(e)
	}
	_, e = io.CopyN(f, zeros{}, size)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	id, e := b.enqueue(p.ID, "fixture")
	if e != nil {
		t.Fatal(e)
	}
	waitJob(t, b, id)
	duration := time.Since(start)
	mb := size / duration.Seconds() / 1e6
	t.Logf("128 MiB loopback TLS transfer including source hash, destination sync and SHA-256 verification: %.3f s, %.2f MB/s, %.2f Mbps", duration.Seconds(), mb, mb*8)
	for _, cmd := range []string{"network", "storage"} {
		v, e := b.action(t.Context(), cmd, Input{Peer: p.ID})
		if e != nil {
			t.Fatal(e)
		}
		t.Logf("64 MiB %s: %.2f MB/s", cmd, v)
	}
}

func TestReconnectAndPause(t *testing.T) {
	a, p := node(t)
	b, _ := node(t)
	pairNodes(t, a, b, p)
	if e := os.WriteFile(filepath.Join(a.cfg.Share, "record"), []byte("verified"), 0600); e != nil {
		t.Fatal(e)
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	offline := p
	offline.Addr = l.Addr().String()
	l.Close()
	b.mu.Lock()
	b.cfg.Peers[p.ID] = offline
	b.mu.Unlock()
	id, e := b.enqueue(p.ID, "record")
	if e != nil {
		t.Fatal(e)
	}
	await := func(state string, stopped bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			b.mu.Lock()
			j := b.cfg.Jobs[id]
			ok := j.State == state && (!stopped || !j.running)
			b.mu.Unlock()
			if ok {
				return
			}
			time.Sleep(time.Millisecond * 10)
		}
		t.Fatal("never reached " + state)
	}
	await("Reconnecting", false)
	if e = b.control(id, "pause"); e != nil {
		t.Fatal(e)
	}
	await("Paused", true)
	if e = b.control(id, "resume"); e != nil {
		t.Fatal(e)
	}
	await("Reconnecting", false)
	b.verifyAddress(offline, p.Addr)
	j := waitJob(t, b, id)
	if j.Bytes != 8 {
		t.Fatal(j.Bytes)
	}
}

func TestHotspotRouteProof(t *testing.T) {
	host, address := node(t)
	client, _ := node(t)
	pairNodes(t, host, client, address)
	nonce := token(16)
	plan := directPlan{Nonce: nonce, Password: token(16), SSID: "DIRECT-MS-" + nonce[:8], Host: true, Port: 43976}
	if !plan.valid() {
		t.Fatal("invalid generated plan")
	}
	host.mu.Lock()
	host.direct = &directSession{Peer: client.id, Plan: plan}
	host.mu.Unlock()
	send := func(proof string) error {
		r, e := client.request(t.Context(), address, "/direct/ready", nil, map[string]any{"Nonce": proof, "Port": 43976})
		if e == nil {
			r.Body.Close()
		}
		return e
	}
	if send(token(16)) == nil {
		t.Fatal("accepted wrong session")
	}
	if e := send(nonce); e != nil {
		t.Fatal(e)
	}
	p, ok := host.peer(client.id)
	if !ok || p.Addr != "127.0.0.1:43976" {
		t.Fatal("receiver did not select authenticated hotspot path")
	}
	host.mu.Lock()
	host.direct.Failure = "disconnected"
	saved := host.cfg.Peers[client.id]
	host.mu.Unlock()
	if got, _ := host.peer(client.id); got.Addr != saved.Addr {
		t.Fatal("disconnected hotspot still overrides the saved address")
	}
}

func TestReverseHotspotReuse(t *testing.T) {
	host, _ := node(t)
	client, addr := node(t)
	pairNodes(t, client, host, addr)
	host.mu.Lock()
	host.direct = &directSession{Peer: client.id, Addr: addr.Addr, Plan: directPlan{Host: true}}
	host.mu.Unlock()
	if err := host.prepareSend(t.Context(), addr); err != nil {
		t.Fatal(err)
	}
}

func TestAddressesPrioritization(t *testing.T) {
	dir := t.TempDir()
	e := &Engine{dir: dir}
	if err := os.WriteFile(filepath.Join(dir, "interfaces"), []byte("169.254.243.95 192.168.56.1 192.168.137.1 192.168.0.110"), 0o600); err != nil {
		t.Fatal(err)
	}
	ips := e.addresses()
	if len(ips) == 0 {
		t.Fatal("expected at least one address")
	}
	if ips[0] != "192.168.0.110" {
		t.Fatalf("expected primary LAN IP 192.168.0.110 first, got %v", ips)
	}
	for _, ip := range ips {
		if strings.HasPrefix(ip, "169.254.") {
			t.Fatalf("expected APIPA 169.254.x.x excluded when valid LAN IP exists, got %v", ips)
		}
	}
}

func TestHealthVerifyAndIncomingConfirm(t *testing.T) {
	sender, _ := node(t)
	receiver, rAddr := node(t)
	pairNodes(t, receiver, sender, rAddr)

	// 1. Verify handshake
	v, err := sender.action(t.Context(), "verify", Input{Peer: receiver.id})
	if err != nil {
		t.Fatal(err)
	}
	hm := v.(map[string]any)
	if hm["id"] != receiver.id {
		t.Fatalf("expected receiver id %s, got %v", receiver.id, hm["id"])
	}

	// 2. Grant multi-file batch from outside Share
	extDir := t.TempDir()
	f1 := filepath.Join(extDir, "alpha.bin")
	f2 := filepath.Join(extDir, "beta.bin")
	if err := os.WriteFile(f1, bytes.Repeat([]byte("A"), 128<<10), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, bytes.Repeat([]byte("B"), 64<<10), 0o600); err != nil {
		t.Fatal(err)
	}

	resAny, err := sender.action(t.Context(), "sendBatch", Input{
		Peer:       receiver.id,
		Paths:      []string{f1, f2},
		FileCount:  2,
		TotalBytes: (128 + 64) << 10,
		Action:     "lan",
		Mode:       "5 GHz Wi-Fi Direct",
	})
	if err != nil {
		t.Fatal(err)
	}
	resJSON, _ := json.Marshal(resAny)
	var reqRes struct {
		ID, Status string
	}
	_ = json.Unmarshal(resJSON, &reqRes)
	if reqRes.Status != "pending" || reqRes.ID == "" {
		t.Fatalf("expected pending confirmation, got %+v", reqRes)
	}

	// 3. Receiver accepts incoming transfer
	accAny, err := receiver.action(t.Context(), "incoming", Input{ID: reqRes.ID, Action: "accept"})
	if err != nil {
		t.Fatal(err)
	}
	accMap := accAny.(map[string]string)
	jobID := accMap["JobID"]
	if accMap["Status"] != "accepted" || jobID == "" {
		t.Fatalf("expected accepted job, got %v", accMap)
	}

	// 4. Wait for completion and SHA-256 verification
	j := waitJob(t, receiver, jobID)
	if j.Mode != "LAN" {
		t.Fatalf("unverified hotspot label leaked into transfer: %s", j.Mode)
	}
	if !j.Verified {
		t.Fatal("expected SHA-256 Verified=true on completed job")
	}

	// 5. Reject and Cancel paths
	res2, err := sender.action(t.Context(), "sendBatch", Input{
		Peer:  receiver.id,
		Paths: []string{f1},
		Mode:  "LAN",
	})
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := json.Marshal(res2)
	var r2 struct{ ID string }
	_ = json.Unmarshal(b2, &r2)
	if _, err := receiver.action(t.Context(), "incoming", Input{ID: r2.ID, Action: "reject"}); err != nil {
		t.Fatal(err)
	}
	stAny, err := sender.action(t.Context(), "sendStatus", Input{Peer: receiver.id, ID: r2.ID})
	if err != nil {
		t.Fatal(err)
	}
	if stAny.(PendingTransfer).Status != "rejected" {
		t.Fatalf("expected rejected status, got %+v", stAny)
	}
}

func TestLocalBrowseSortAndError(t *testing.T) {
	a, _ := node(t)
	d := t.TempDir()
	_ = os.WriteFile(filepath.Join(d, "z.txt"), []byte("12"), 0o600)
	_ = os.WriteFile(filepath.Join(d, "a.jpg"), []byte("12345"), 0o600)

	res, err := a.localBrowse(Input{Path: d, ID: "size"})
	if err != nil {
		t.Fatal(err)
	}
	m := res.(map[string]any)
	items := m["items"].([]LocalItem)
	if len(items) != 2 || items[0].Name != "a.jpg" {
		t.Fatalf("expected a.jpg first when sorted by size, got %+v", items)
	}

	bad, err := a.localBrowse(Input{Path: filepath.Join(d, "nonexistent")})
	if err != nil {
		t.Fatal(err)
	}
	if bad.(map[string]any)["error"] == "" {
		t.Fatal("expected clear error message for inaccessible folder")
	}
}
