package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Peer struct{ ID, Name, Addr string }
type PendingTransfer struct {
	ID, Peer, PeerName, Mode, Status, JobID string
	Paths                                   []string
	FileCount                               int
	TotalBytes                              int64
	Created                                 time.Time
}
type Config struct {
	Writeback, Preallocate bool
	Scores                 map[string]Calibration
	Grants                 map[string]*Grant
	Outgoing               map[string]*Job
	Name, Share, Inbox     string
	Peers                  map[string]Peer
	Jobs                   map[string]*Job
	AutoAccept             bool
	SetupDone              bool
}
type Engine struct {
	info      Link
	timing    map[string]timing
	measuring sync.Mutex
	radio     struct {
		sync.Mutex
		count   int
		pending *time.Timer
	}
	direct                   *directSession
	probing                  map[string]bool
	mu                       sync.Mutex
	cfg                      Config
	dir, id, session, invite string
	netMode                  string
	expires                  time.Time
	cert                     tls.Certificate
	port                     int
	workers                  chan struct{}
	seen                     map[string]Sight
	clients                  map[string]*http.Client
	grants                   map[string]*Grant
	pending                  map[string]*PendingTransfer
}
type Sight struct {
	Name, Addr string
	At         time.Time
}

func token(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func fingerprint(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func atomicFile(name string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(name), ".save-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), name)
}
func identity(dir string) (tls.Certificate, error) {
	file := filepath.Join(dir, "identity.pem")
	b, e := os.ReadFile(file)
	if os.IsNotExist(e) {
		key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if e != nil {
			return tls.Certificate{}, e
		}
		serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
		if e != nil {
			return tls.Certificate{}, e
		}
		tmpl := x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "MAX Share"}, NotBefore: time.Now().Add(-time.Hour * 24), NotAfter: time.Now().AddDate(20, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature}
		der, e := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
		if e != nil {
			return tls.Certificate{}, e
		}
		pk, e := x509.MarshalECPrivateKey(key)
		if e != nil {
			return tls.Certificate{}, e
		}
		b = append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: pk})...)
		if e = atomicFile(file, b); e != nil {
			return tls.Certificate{}, e
		}
	} else if e != nil {
		return tls.Certificate{}, e
	}
	return tls.X509KeyPair(b, b)
}
func newEngine(dir, base, name string) (*Engine, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	c, e := identity(dir)
	if e != nil {
		return nil, e
	}
	a := &Engine{probing: map[string]bool{}, dir: dir, id: fingerprint(c.Certificate[0]), cert: c, session: token(32), workers: make(chan struct{}, 3), seen: map[string]Sight{}, clients: map[string]*http.Client{}, grants: map[string]*Grant{}, pending: map[string]*PendingTransfer{}}
	a.cfg = Config{Outgoing: map[string]*Job{}, Name: name, Share: filepath.Join(base, "Shared"), Inbox: filepath.Join(base, "Received"), Peers: map[string]Peer{}, Jobs: map[string]*Job{}}
	b, e := os.ReadFile(filepath.Join(dir, "config.json"))
	if e == nil {
		if e = json.Unmarshal(b, &a.cfg); e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	} else {
		for _, p := range []string{a.cfg.Share, a.cfg.Inbox} {
			if e = os.MkdirAll(p, 0700); e != nil {
				return nil, e
			}
		}
		if e = a.save(); e != nil {
			return nil, e
		}
	}
	a.timing = map[string]timing{}
	if a.cfg.Scores == nil {
		a.cfg.Scores = map[string]Calibration{}
	}
	if a.cfg.Grants != nil {
		a.grants = a.cfg.Grants
	}
	a.cfg.Grants = a.grants
	for k, g := range a.grants {
		if time.Now().After(g.Until) {
			delete(a.grants, k)
		}
	}
	return a, nil
}
func (a *Engine) save() error {
	b, e := json.Marshal(a.cfg)
	if e != nil {
		return e
	}
	return atomicFile(filepath.Join(a.dir, "config.json"), b)
}
func (a *Engine) client(id string) *http.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.clients[id]; c != nil {
		return c
	}
	// The pairing invitation carries the exact certificate digest. Both peers pin it.
	tr := &http.Transport{DisableCompression: true, MaxIdleConnsPerHost: 16, WriteBufferSize: 1 << 20, ReadBufferSize: 1 << 20, ResponseHeaderTimeout: 10 * time.Minute, TLSHandshakeTimeout: 8 * time.Second, DialContext: a.peerDial(id), TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{a.cert}, InsecureSkipVerify: true, VerifyConnection: func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) != 1 || fingerprint(cs.PeerCertificates[0].Raw) != id {
			return errors.New("device certificate mismatch")
		}
		return nil
	}}}
	c := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	a.clients[id] = c
	return c
}
func (a *Engine) request(ctx context.Context, p Peer, route string, q url.Values, body any) (*http.Response, error) {
	var r io.Reader
	method := "GET"
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		r = bytes.NewReader(b)
		method = "POST"
	}
	req, e := http.NewRequestWithContext(ctx, method, "https://"+p.Addr+route+"?"+q.Encode(), r)
	if e != nil {
		return nil, e
	}
	resp, e := a.client(p.ID).Do(req)
	if e != nil {
		return nil, e
	}
	if resp.StatusCode != 200 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("peer %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return resp, nil
}
func decode(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(v)
}
func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func pathOK(s string) bool {
	if s == "." {
		return true
	}
	if s == "" || strings.ContainsAny(s, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(s)) {
		return false
	}
	for _, v := range strings.Split(s, "/") {
		if v == "" || v == "." || v == ".." || strings.HasSuffix(v, ".") || strings.HasSuffix(v, " ") {
			return false
		}
	}
	return true
}

type Entry struct {
	Name string
	Dir  bool
	Size int64
}

func entries(root *os.Root, s string) ([]Entry, error) {
	d, e := root.Open(s)
	if e != nil {
		return nil, e
	}
	defer d.Close()
	ls, e := d.ReadDir(-1)
	if e != nil {
		return nil, e
	}
	out := []Entry{}
	for _, v := range ls {
		if v.Type()&os.ModeSymlink != 0 || !pathOK(v.Name()) {
			continue
		}
		i, e := v.Info()
		if e != nil {
			return nil, e
		}
		if i.Mode().IsRegular() || i.IsDir() {
			out = append(out, Entry{i.Name(), i.IsDir(), i.Size()})
		}
	}
	return out, nil
}
func (a *Engine) peer(id string) (Peer, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.cfg.Peers[id]
	if s := a.direct; ok && s != nil && s.Peer == id && s.Addr != "" && s.Failure == "" {
		p.Addr = s.Addr
	}
	return p, ok
}

type Pair struct {
	Token, Name string
	Port        int
}

func (a *Engine) remote(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) != 1 {
		http.Error(w, "certificate required", 403)
		return
	}
	id := fingerprint(r.TLS.PeerCertificates[0].Raw)
	if r.URL.Path == "/pair" && r.Method == "POST" {
		var m Pair
		if decode(r, &m) != nil || m.Port < 1 || m.Port > 65535 || len(m.Name) > 120 {
			http.Error(w, "invalid invitation", 400)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		s := a.direct
		qrPair := s != nil && s.QR && s.Plan.Host && s.Ready && s.Failure == "" && s.Invitation == m.Token && time.Since(s.Started) < 3*time.Minute
		if m.Token == "" || (!qrPair && (m.Token != a.invite || time.Now().After(a.expires))) {
			http.Error(w, "invitation expired", 403)
			return
		}
		if !qrPair {
			a.invite = ""
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		a.cfg.Peers[id] = Peer{id, m.Name, net.JoinHostPort(ip, fmt.Sprint(m.Port))}
		if e := a.save(); e != nil {
			delete(a.cfg.Peers, id)
			http.Error(w, e.Error(), 500)
			return
		}
		if qrPair {
			s.Invitation = ""
			s.Peer = id
			s.Addr = a.cfg.Peers[id].Addr
		}
		reply(w, a.cfg.Name)
		return
	}
	p, ok := a.peer(id)
	if !ok {
		http.Error(w, "unpaired device", 403)
		return
	}
	if r.URL.Path == "/link" {
		a.exchange(w, r, id)
		return
	}
	if r.URL.Path == "/read" {
		c := &counter{ResponseWriter: w, a: a, id: id}
		c.socket, _ = r.Context().Value(socketKey{}).(*measuredSocket)
		defer c.publish()
		w = c
	}
	if r.URL.Path == "/layer" {
		a.serveLayer(w, r)
		return
	}
	if r.URL.Path == "/read" || r.URL.Path == "/hash" || r.URL.Path == "/bench" {
		defer a.busy()()
	}
	if strings.HasPrefix(r.URL.Path, "/direct/") {
		a.directRemote(w, r, p)
		return
	}
	if r.URL.Path == "/ping" {
		reply(w, true)
		return
	}
	if r.URL.Path == "/health" {
		a.mu.Lock()
		name, mode := a.cfg.Name, a.netMode
		a.mu.Unlock()
		if mode == "" {
			mode = "LAN"
		}
		reply(w, map[string]any{"id": a.id, "name": name, "mode": mode, "platform": runtime.GOOS})
		return
	}
	if r.URL.Path == "/job" {
		a.remoteJob(w, r, p)
		return
	}
	if r.URL.Path == "/offer/request" && r.Method == "POST" {
		var m struct {
			Paths      []string
			FileCount  int
			TotalBytes int64
			Mode       string
		}
		if decode(r, &m) != nil || len(m.Paths) == 0 || len(m.Paths) > 512 {
			http.Error(w, "invalid transfer request", 400)
			return
		}
		for _, v := range m.Paths {
			if !pathOK(v) || v == "." {
				http.Error(w, "invalid path", 400)
				return
			}
		}
		a.mu.Lock()
		auto := a.cfg.AutoAccept
		a.mu.Unlock()
		if auto {
			jid, e := a.enqueueBatch(p.ID, m.Paths, m.Mode)
			if e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
			reply(w, map[string]string{"ID": jid, "Status": "accepted", "JobID": jid})
			return
		}
		reqID := token(12)
		pt := &PendingTransfer{
			ID: reqID, Peer: p.ID, PeerName: p.Name, Mode: m.Mode,
			Status: "pending", Paths: m.Paths, FileCount: max(1, m.FileCount),
			TotalBytes: m.TotalBytes, Created: time.Now(),
		}
		a.mu.Lock()
		a.pending[reqID] = pt
		a.mu.Unlock()
		reply(w, map[string]string{"ID": reqID, "Status": "pending"})
		return
	}
	if r.URL.Path == "/offer/status" && r.Method == "GET" {
		id := r.URL.Query().Get("id")
		a.mu.Lock()
		pt := a.pending[id]
		var snap PendingTransfer
		ok := pt != nil && pt.Peer == p.ID
		if ok {
			snap = *pt
		}
		a.mu.Unlock()
		if !ok {
			http.Error(w, "unknown transfer request", 404)
			return
		}
		reply(w, snap)
		return
	}
	if r.URL.Path == "/offer" && r.Method == "POST" {
		var m struct{ Path string }
		if decode(r, &m) != nil || !pathOK(m.Path) || m.Path == "." {
			http.Error(w, "invalid path", 400)
			return
		}
		j, e := a.enqueue(p.ID, m.Path)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		reply(w, j)
		return
	}
	if r.Method != "GET" {
		http.Error(w, "method", 405)
		return
	}
	if r.URL.Path == "/bench" {
		w.Header().Set("Content-Length", "67108864")
		io.CopyN(w, zeros{}, 64<<20)
		return
	}
	a.mu.Lock()
	share := a.cfg.Share
	a.mu.Unlock()
	s := r.URL.Query().Get("path")
	if !pathOK(s) {
		http.Error(w, "invalid path", 400)
		return
	}
	if strings.HasPrefix(s, "grant/") {
		a.serveGranted(w, r, s)
		return
	}
	root, e := os.OpenRoot(share)
	if e != nil {
		http.Error(w, "shared volume unavailable", 503)
		return
	}
	defer root.Close()
	switch r.URL.Path {
	case "/list":
		ls, e := entries(root, s)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		reply(w, ls)
	case "/meta", "/read", "/hash":
		f, e := root.Open(s)
		if e != nil {
			http.Error(w, e.Error(), 404)
			return
		}
		defer f.Close()
		i, e := f.Stat()
		if e != nil || (!i.IsDir() && !i.Mode().IsRegular()) {
			http.Error(w, "unsupported file", 400)
			return
		}
		if r.URL.Path == "/meta" {
			reply(w, Meta{i.Size(), i.IsDir(), i.ModTime().UnixNano()})
			return
		}
		if r.URL.Path == "/hash" && i.Mode().IsRegular() {
			h := sha256.New()
			if _, e := io.Copy(h, f); e != nil {
				http.Error(w, e.Error(), 500)
				return
			}
			reply(w, hex.EncodeToString(h.Sum(nil)))
			return
		}
		if i.IsDir() {
			http.Error(w, "directory", 400)
			return
		}
		if e = serveChunk(w, r, f, i.Size()); e != nil {
			http.Error(w, e.Error(), 400)
		}
	default:
		http.NotFound(w, r)
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }
