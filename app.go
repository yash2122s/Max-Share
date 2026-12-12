package main

import (
	"context"
	"crypto/tls"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	qr "github.com/skip2/go-qrcode"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed web/*
var assets embed.FS

type Invitation struct{ Addr, ID, Token string }

func (a *Engine) addresses() []string {
	type cand struct {
		ip    string
		score int
	}
	var cands []cand
	add := func(ip net.IP, baseScore int) {
		ip4 := ip.To4()
		if ip4 == nil || ip4.IsLoopback() || ip4.IsMulticast() || ip4.IsUnspecified() {
			return
		}
		score := baseScore
		s := ip4.String()
		if ip4.IsLinkLocalUnicast() {
			// APIPA 169.254.x.x: only use if nothing else is available.
			score -= 1000
		} else if ip4[0] == 192 && ip4[1] == 168 && ip4[2] == 56 {
			// VirtualBox Host-Only default subnet.
			score -= 400
		} else if ip4[0] == 192 && ip4[1] == 168 && ip4[2] == 137 {
			// Windows Mobile Hotspot / ICS subnet: usable, but lower than primary LAN.
			score -= 50
		} else if ip4.IsPrivate() {
			score += 200
		}
		cands = append(cands, cand{ip: s, score: score})
	}

	raw, _ := os.ReadFile(filepath.Join(a.dir, "interfaces"))
	for _, v := range strings.Fields(string(raw)) {
		if ip := net.ParseIP(v); ip != nil {
			add(ip, 300)
		}
	}

	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			base := 100
			if iface.Flags&net.FlagRunning != 0 {
				base += 100
			}
			low := strings.ToLower(iface.Name)
			for _, virt := range []string{"vethernet", "wsl", "hyper-v", "virtualbox", "vmware", "vbox", "docker", "bluetooth", "npcap", "loopback", "teredo", "isatap"} {
				if strings.Contains(low, virt) {
					base -= 500
					break
				}
			}
			for _, pref := range []string{"wi-fi", "wifi", "wlan", "ethernet", "eth", "en0", "en1"} {
				if strings.Contains(low, pref) {
					base += 50
					break
				}
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, v := range addrs {
				ip, _, e := net.ParseCIDR(v.String())
				if e == nil {
					add(ip, base)
				}
			}
		}
	} else {
		addrs, _ := net.InterfaceAddrs()
		for _, v := range addrs {
			ip, _, e := net.ParseCIDR(v.String())
			if e == nil {
				add(ip, 100)
			}
		}
	}

	// Sort highest score first, preserving order on ties.
	for i := 1; i < len(cands); i++ {
		for j := i; j > 0 && cands[j].score > cands[j-1].score; j-- {
			cands[j], cands[j-1] = cands[j-1], cands[j]
		}
	}

	out := []string{}
	seen := map[string]bool{}
	for _, c := range cands {
		if !seen[c.ip] {
			out = append(out, c.ip)
			seen[c.ip] = true
		}
	}
	return out
}
func (a *Engine) discovery() {
	group := &net.UDPAddr{IP: net.IPv4(239, 255, 43, 77), Port: 43977}
	l, e := net.ListenMulticastUDP("udp4", nil, group)
	if e == nil {
		go func() {
			defer l.Close()
			buf := make([]byte, 1024)
			for {
				n, src, e := l.ReadFromUDP(buf)
				if e != nil {
					return
				}
				var m struct {
					MAX, Name string
					Port      int
				}
				if json.Unmarshal(buf[:n], &m) != nil || len(m.MAX) != 64 || len(m.Name) > 120 || m.MAX == a.id || m.Port < 1 || m.Port > 65535 {
					continue
				}
				addr := net.JoinHostPort(src.IP.String(), fmt.Sprint(m.Port))
				a.mu.Lock()
				for k, v := range a.seen {
					if time.Since(v.At) > 30*time.Second {
						delete(a.seen, k)
					}
				}
				if len(a.seen) < 256 {
					a.seen[m.MAX] = Sight{m.Name, addr, time.Now()}
				}
				if p, ok := a.cfg.Peers[m.MAX]; ok && p.Addr != addr && !a.probing[p.ID] {
					a.probing[p.ID] = true
					go a.verifyAddress(p, addr)
				}
				a.mu.Unlock()
			}
		}()
	}
	for {
		a.mu.Lock()
		b, _ := json.Marshal(map[string]any{"MAX": a.id, "Name": a.cfg.Name, "Port": a.port})
		a.mu.Unlock()
		for _, ip := range a.addresses() {
			c, e := net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)}, group)
			if e == nil {
				c.Write(b)
				c.Close()
			}
		}
		time.Sleep(4 * time.Second)
	}
}

type Input struct{ Peer, Path, Value, ID, Action, Share, Inbox, Name string }

func validateFolders(dir, share, inbox string) error {
	var paths []string
	for _, p := range []string{dir, share, inbox} {
		if !filepath.IsAbs(p) {
			return errors.New("provide absolute folder paths")
		}
		v, e := filepath.EvalSymlinks(p)
		if e != nil {
			return e
		}
		i, e := os.Stat(v)
		if e != nil || !i.IsDir() {
			return errors.New("folder unavailable")
		}
		paths = append(paths, v)
	}
	for i, p := range paths {
		for k, q := range paths {
			if i == k {
				continue
			}
			r, e := filepath.Rel(p, q)
			if e == nil && (r == "." || filepath.IsLocal(r)) {
				return errors.New("choose separate folders for sharing, downloads, and private state")
			}
		}
	}
	return nil
}
func (a *Engine) admin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+a.session {
		http.Error(w, "local session required", 403)
		return
	}
	var in Input
	if e := decode(r, &in); e != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	result, e := a.action(r.Context(), strings.TrimPrefix(r.URL.Path, "/api/"), in)
	if e != nil {
		http.Error(w, e.Error(), 400)
		return
	}
	reply(w, result)
}
func (a *Engine) action(ctx context.Context, cmd string, in Input) (any, error) {
	switch cmd {
	case "state":
		a.mu.Lock()
		defer a.mu.Unlock()
		jobs := []Job{}
		for _, j := range a.cfg.Jobs {
			jobs = append(jobs, *j)
		}
		for _, j := range a.cfg.Outgoing {
			jobs = append(jobs, *j)
		}
		sort.Slice(jobs, func(i, k int) bool { return jobs[i].Created.After(jobs[k].Created) })
		seen := map[string]Sight{}
		for id, s := range a.seen {
			if time.Since(s.At) < 18*time.Second {
				seen[id] = s
			}
		}
		peers := map[string]Peer{}
		for k, v := range a.cfg.Peers {
			peers[k] = v
		}
		return map[string]any{"name": a.cfg.Name, "peers": peers, "jobs": jobs, "seen": seen, "share": a.cfg.Share, "inbox": a.cfg.Inbox, "ips": a.addresses()}, nil
	case "invite":
		ips := a.addresses()
		if len(ips) == 0 {
			return nil, errors.New("connect to Wi-Fi, hotspot or Ethernet first")
		}
		ip := ips[0]
		for _, v := range ips {
			if v == in.Value {
				ip = v
			}
		}
		a.mu.Lock()
		a.invite = token(24)
		a.expires = time.Now().Add(3 * time.Minute)
		iv := Invitation{net.JoinHostPort(ip, fmt.Sprint(a.port)), a.id, a.invite}
		a.mu.Unlock()
		b, _ := json.Marshal(iv)
		code := "maxshare:" + base64.RawURLEncoding.EncodeToString(b)
		png, e := qr.Encode(code, qr.Medium, 360)
		return map[string]string{"code": code, "image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)}, e
	case "pair":
		raw, e := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(strings.TrimSpace(in.Value), "maxshare:"))
		if e != nil {
			return nil, errors.New("invalid invitation")
		}
		var iv Invitation
		if json.Unmarshal(raw, &iv) != nil || len(iv.ID) != 64 || len(iv.Token) != 48 || iv.ID == a.id {
			return nil, errors.New("invalid invitation or same device")
		}
		host, port, e := net.SplitHostPort(iv.Addr)
		n, _ := strconv.Atoi(port)
		if e != nil || net.ParseIP(host) == nil || n < 1 || n > 65535 {
			return nil, errors.New("invalid peer address")
		}
		a.mu.Lock()
		name := a.cfg.Name
		a.mu.Unlock()
		p := Peer{ID: iv.ID, Addr: iv.Addr}
		r, e := a.request(ctx, p, "/pair", nil, Pair{iv.Token, name, a.port})
		if e != nil {
			return nil, e
		}
		defer r.Body.Close()
		if e = json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&p.Name); e != nil {
			return nil, e
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.cfg.Peers[p.ID] = p
		return p.Name, a.save()
	case "forget":
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.cfg.Peers, in.Peer)
		for _, j := range a.cfg.Jobs {
			if j.Peer == in.Peer && j.cancel != nil {
				j.State = "Paused"
				j.cancel()
			}
		}
		return true, a.save()
	case "settings":
		if e := validateFolders(a.dir, in.Share, in.Inbox); e != nil {
			return nil, e
		}
		if strings.TrimSpace(in.Name) == "" || len(in.Name) > 120 {
			return nil, errors.New("enter a device name under 120 bytes")
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.cfg.Name = in.Name
		a.cfg.Share = in.Share
		a.cfg.Inbox = in.Inbox
		return true, a.save()
	case "outControl":
		return true, a.outControl(ctx, in)
	case "control":
		return true, a.control(in.ID, in.Action)
	case "storage":
		a.mu.Lock()
		dir := a.cfg.Inbox
		a.mu.Unlock()
		f, e := os.CreateTemp(dir, ".max-bench-")
		if e != nil {
			return nil, e
		}
		defer os.Remove(f.Name())
		defer f.Close()
		start := time.Now()
		n, e := io.CopyN(f, zeros{}, 64<<20)
		if e != nil {
			return nil, e
		}
		if e = f.Sync(); e != nil {
			return nil, e
		}
		return float64(n) / time.Since(start).Seconds() / 1e6, nil
	case "local":
		if !pathOK(in.Path) {
			return nil, errors.New("invalid path")
		}
		a.mu.Lock()
		s := a.cfg.Share
		a.mu.Unlock()
		root, e := os.OpenRoot(s)
		if e != nil {
			return nil, e
		}
		defer root.Close()
		return entries(root, in.Path)
	}
	p, ok := a.peer(in.Peer)
	if !ok {
		return nil, errors.New("pair a device first")
	}
	switch cmd {
	case "browse":
		var ls []Entry
		e := a.getJSON(ctx, p, "/list", in.Path, &ls)
		return ls, e
	case "receive":
		return a.enqueue(p.ID, in.Path)
	case "send":
		if in.Action == "hotspot" {
			if e := a.prepareSend(ctx, p); e != nil {
				return nil, e
			}
			p, ok = a.peer(in.Peer)
			if !ok {
				return nil, errors.New("trust revoked")
			}
		}
		r, e := a.request(ctx, p, "/offer", nil, map[string]string{"Path": in.Path})
		if e != nil {
			return nil, e
		}
		defer r.Body.Close()
		var id string
		e = json.NewDecoder(r.Body).Decode(&id)
		if e != nil {
			return nil, e
		}
		a.mu.Lock()
		j := &Job{ID: id, Peer: p.ID, Path: in.Path, State: "Queued", Outgoing: true, Created: time.Now()}
		a.cfg.Outgoing[id] = j
		e = a.save()
		a.mu.Unlock()
		go a.follow(j)
		return id, e
	case "network":
		start := time.Now()
		r, e := a.request(ctx, p, "/bench", url.Values{}, nil)
		if e != nil {
			return nil, e
		}
		defer r.Body.Close()
		n, e := io.Copy(io.Discard, r.Body)
		if n != 64<<20 && e == nil {
			e = io.ErrUnexpectedEOF
		}
		return float64(n) / time.Since(start).Seconds() / 1e6, e
	}
	return nil, errors.New("unknown action")
}
func main() {
	home, _ := os.UserHomeDir()
	usercfg, _ := os.UserConfigDir()
	dir := flag.String("state", filepath.Join(usercfg, "MAXShare"), "private state")
	base := flag.String("files", filepath.Join(home, "MAX Share"), "default storage")
	name := flag.String("name", "", "device name")
	port := flag.Int("port", 43976, "peer TLS port")
	headless := flag.Bool("headless", false, "service mode")
	flag.Parse()
	if runtime.GOOS == "android" {
		parent := os.Getppid()
		go func() {
			for {
				time.Sleep(300 * time.Millisecond)
				if os.Getppid() != parent || parent == 1 {
					os.Exit(0)
				}
			}
		}()
	}
	if *name == "" {
		*name, _ = os.Hostname()
	}
	if runtime.GOOS == "windows" && !*headless {
		if b, err := os.ReadFile(filepath.Join(*dir, "session")); err == nil {
			u, err := url.Parse(string(b))
			if err == nil && u.Scheme == "http" && u.Hostname() == "127.0.0.1" {
				c, err := net.DialTimeout("tcp", u.Host, 300*time.Millisecond)
				if err == nil {
					c.Close()
					exec.Command("rundll32", "url.dll,FileProtocolHandler", u.String()).Start()
					return
				}
			}
		}
	}
	a, e := newEngine(*dir, *base, *name)
	if e != nil {
		log.Fatal(e)
	}
	var ln net.Listener
	for i := 0; i < 15; i++ {
		ln, e = net.Listen("tcp", fmt.Sprintf(":%d", *port))
		if e == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if e != nil {
		log.Fatal(e)
	}
	a.port = ln.Addr().(*net.TCPAddr).Port
	server := http.Server{Handler: http.HandlerFunc(a.remote), ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 60 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{a.cert}, ClientAuth: tls.RequireAnyClientCert}}
	go server.Serve(tls.NewListener(ln, server.TLSConfig))
	go a.discovery()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		log.Fatal(e)
	}
	url := "http://" + l.Addr().String() + "/#" + a.session
	if e = atomicFile(filepath.Join(*dir, "session"), []byte(url)); e != nil {
		log.Fatal(e)
	}
	a.mu.Lock()
	for _, j := range a.cfg.Jobs {
		if j.State != "Paused" && j.State != "Complete" && j.State != "Failed" {
			go a.run(j)
		}
	}
	for _, j := range a.cfg.Outgoing {
		if j.State != "Complete" {
			go a.follow(j)
		}
	}
	a.mu.Unlock()
	mux := http.NewServeMux()
	sub, _ := fs.Sub(assets, "web")
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/", a.admin)
	mux.HandleFunc("/exit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+a.session {
			http.Error(w, "denied", 403)
			return
		}
		reply(w, true)
		go func() { time.Sleep(time.Millisecond * 100); os.Exit(0) }()
	})
	if runtime.GOOS == "windows" && !*headless {
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	local := http.Server{ReadHeaderTimeout: 8 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != l.Addr().String() {
			http.Error(w, "host", 403)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	})}
	log.Fatal(local.Serve(l))
}
