package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"time"
)

//go:embed scripts/hotspot.ps1
var windowsHost []byte

type directPlan struct {
	Nonce, SSID, Password string
	Host                  bool
	Port                  int
}
type directSession struct {
	swapped             bool
	route               hotspotRoute
	native              bool
	QR, Ready           bool
	Invitation          string
	Proxy               int
	Plan                directPlan
	Peer, Addr, Failure string
	Started             time.Time
	stop                context.CancelFunc
}

var hex32 = regexp.MustCompile("^[0-9a-f]{32}$")

func (s directPlan) valid() bool {
	return hex32.MatchString(s.Nonce) && hex32.MatchString(s.Password) && s.SSID == "DIRECT-MS-"+s.Nonce[:8] && s.Port > 0 && s.Port <= 65535
}
func (a *Engine) installPlan(peer string, p directPlan) error {
	if !p.valid() {
		return errors.New("invalid hotspot parameters")
	}
	if runtime.GOOS != "android" && runtime.GOOS != "windows" {
		return errors.New("unsupported hotspot platform")
	}
	if runtime.GOOS == "windows" && !p.Host {
		return errors.New("Windows must host this connection")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.direct; s != nil {
		if s.QR || (s.Peer != peer && time.Since(s.Started) < 2*time.Minute) {
			return errors.New("hotspot is busy")
		}
		for _, j := range a.cfg.Jobs {
			if j.running {
				return errors.New("pause active transfers before switching networks")
			}
		}
		s.stop()
	}
	ctx, stop := context.WithCancel(context.Background())
	s := &directSession{Plan: p, Peer: peer, Started: time.Now(), stop: stop}
	a.direct = s
	go a.configure(ctx, s)
	return nil
}
func (a *Engine) failDirect(s *directSession, e error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.direct == s {
		s.Failure = e.Error()
		s.Addr = ""
	}
}
func (a *Engine) configure(ctx context.Context, s *directSession) {
	// Let the preparation reply cross the original LAN before changing radios.
	select {
	case <-ctx.Done():
		return
	case <-time.After(900 * time.Millisecond):
	}
	b, _ := json.Marshal(s.Plan)
	if runtime.GOOS == "windows" {
		script := filepath.Join(a.dir, "hotspot.ps1")
		if e := atomicFile(script, windowsHost); e != nil {
			a.failDirect(s, e)
			return
		}
		cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script)
		hideWindow(cmd)
		cmd.Env = append(os.Environ(), "MAX_SHARE_AP="+string(b), "MAX_SHARE_PARENT="+strconv.Itoa(os.Getpid()))
		if s.QR {
			marker := filepath.Join(a.dir, "ap-"+s.Plan.Nonce)
			cmd.Env = append(cmd.Env, "MAX_READY_FILE="+marker)
			defer os.Remove(marker)
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-time.After(250 * time.Millisecond):
						if _, err := os.Stat(marker); err == nil {
							a.mu.Lock()
							s.Ready = true
							a.mu.Unlock()
							return
						}
						a.mu.Lock()
						failed := s.Failure != ""
						a.mu.Unlock()
						if failed {
							return
						}
					}
				}
			}()
		}
		if e := cmd.Run(); e != nil && ctx.Err() == nil {
			a.failDirect(s, fmt.Errorf("Windows hotspot unavailable: %w", e))
		}
		return
	}
	if e := atomicFile(filepath.Join(a.dir, "hotspot-request"), b); e != nil {
		a.failDirect(s, e)
		return
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		b, e := os.ReadFile(filepath.Join(a.dir, "hotspot-result"))
		if e != nil {
			continue
		}
		var v struct {
			Nonce, Error string
			hotspotRoute
		}
		if json.Unmarshal(b, &v) != nil || v.Nonce != s.Plan.Nonce {
			continue
		}
		if v.Error != "" {
			a.failDirect(s, errors.New(v.Error))
			return
		}
		a.mu.Lock()
		if s.route != v.hotspotRoute {
			s.route = v.hotspotRoute
			s.native = false
		}
		if s.QR {
			rejoin := !s.Plan.Host && (s.Addr != "" || s.swapped) && v.Proxy > 0 && s.Proxy != v.Proxy
			s.Ready = s.Plan.Host || v.Proxy > 0
			if rejoin {
				p := Peer{ID: s.Peer, Addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(v.Proxy))}
				a.mu.Unlock()
				attempt, done := context.WithTimeout(ctx, 5*time.Second)
				r, err := a.request(attempt, p, "/direct/rejoin", nil, map[string]int{"Port": a.port})
				if err == nil {
					r.Body.Close()
					a.mu.Lock()
					s.Proxy = v.Proxy
					s.Addr = p.Addr
					a.mu.Unlock()
				}
				done()
				continue
			}
			s.Proxy = v.Proxy
			a.mu.Unlock()
			continue
		}
		connected := s.Addr != ""
		a.mu.Unlock()
		if connected || s.Plan.Host || v.Proxy < 1 {
			continue
		}
		p := Peer{ID: s.Peer, Addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(v.Proxy))}
		attempt, cancel := context.WithTimeout(ctx, 7*time.Second)
		r, e := a.request(attempt, p, "/direct/ready", nil, map[string]any{"Nonce": s.Plan.Nonce, "Port": a.port})
		if e == nil {
			r.Body.Close()
		}
		cancel()
		if e == nil {
			a.mu.Lock()
			if a.direct == s {
				s.Addr = p.Addr
			}
			a.mu.Unlock()
			continue
		}
		if time.Since(s.Started) > 100*time.Second {
			a.failDirect(s, e)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(300 * time.Millisecond):
		}
	}
}
func (a *Engine) directRemote(w http.ResponseWriter, r *http.Request, p Peer) {
	switch r.URL.Path {
	case "/direct/reverse":
		var plan directPlan
		if r.Method != "POST" || decode(r, &plan) != nil {
			http.Error(w, "invalid switch", 400)
			return
		}
		a.mu.Lock()
		err := a.reverseLocked(p.ID, plan)
		a.mu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		reply(w, a.port)
	case "/direct/rejoin":
		var v struct{ Port int }
		if r.Method != "POST" || decode(r, &v) != nil || v.Port < 1 || v.Port > 65535 {
			http.Error(w, "invalid port", 400)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		s := a.direct
		if s == nil || !s.QR || !s.Plan.Host || s.Peer != p.ID || s.Failure != "" {
			http.Error(w, "inactive hotspot", 409)
			return
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		s.Addr = net.JoinHostPort(ip, strconv.Itoa(v.Port))
		reply(w, true)
	case "/direct/platform":
		reply(w, runtime.GOOS)
	case "/direct/prepare":
		var plan directPlan
		if r.Method != "POST" || decode(r, &plan) != nil {
			http.Error(w, "invalid plan", 400)
			return
		}
		if e := a.installPlan(p.ID, plan); e != nil {
			http.Error(w, e.Error(), 409)
			return
		}
		reply(w, true)
	case "/direct/ready":
		var v struct {
			Nonce string
			Port  int
		}
		if r.Method != "POST" || decode(r, &v) != nil || v.Port < 1 || v.Port > 65535 {
			http.Error(w, "invalid route", 400)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		s := a.direct
		if s == nil || s.Peer != p.ID || !s.Plan.Host || v.Nonce != s.Plan.Nonce {
			http.Error(w, "unexpected hotspot session", 409)
			return
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		s.Addr = net.JoinHostPort(ip, strconv.Itoa(v.Port))
		reply(w, true)
	default:
		http.NotFound(w, r)
	}
}
func (a *Engine) prepareSend(ctx context.Context, p Peer) error {
	ctx, cancel := context.WithTimeout(ctx, 110*time.Second)
	defer cancel()
	host := runtime.GOOS == "windows"
	a.mu.Lock()
	s := a.direct
	// An authenticated link works in either direction, even when the sender owns the group.
	reuse := s != nil && s.Peer == p.ID && s.Addr != "" && s.Addr == p.Addr && s.Failure == ""
	savedPeer := a.cfg.Peers[p.ID]
	a.mu.Unlock()
	if reuse {
		pingCtx, pingCancel := context.WithTimeout(ctx, 3*time.Second)
		pr, pe := a.request(pingCtx, p, "/ping", nil, nil)
		if pe == nil {
			pr.Body.Close()
			pingCancel()
			return nil
		}
		pingCancel()
		// Stale direct session: clear it and fall back to saved LAN address.
		a.mu.Lock()
		if a.direct == s {
			s.stop()
			a.direct = nil
		}
		a.mu.Unlock()
		if savedPeer.Addr != "" {
			p = savedPeer
		}
	}
	var platform string
	r, e := a.request(ctx, p, "/direct/platform", url.Values{}, nil)
	if e != nil && savedPeer.Addr != "" && savedPeer.Addr != p.Addr {
		p = savedPeer
		r, e = a.request(ctx, p, "/direct/platform", url.Values{}, nil)
	}
	if e != nil {
		return fmt.Errorf("open updated MAX Share on both devices on the same LAN for hotspot setup: %w", e)
	}
	e = json.NewDecoder(r.Body).Decode(&platform)
	r.Body.Close()
	if e != nil {
		return e
	}
	if host && platform == "windows" {
		return errors.New("use LAN mode for two Windows PCs")
	}
	_, port, _ := net.SplitHostPort(p.Addr)
	n, _ := strconv.Atoi(port)
	if s != nil && !s.QR && s.Peer == p.ID {
		n = s.Plan.Port
	}
	nonce := token(16)
	plan := directPlan{nonce, "DIRECT-MS-" + nonce[:8], token(16), !host, a.port}
	r, e = a.request(ctx, p, "/direct/prepare", nil, plan)
	if e != nil {
		return e
	}
	r.Body.Close()
	plan.Host = host
	plan.Port = n
	if e = a.installPlan(p.ID, plan); e != nil {
		return e
	}
	for {
		a.mu.Lock()
		s := a.direct
		ready := s != nil && s.Plan.Nonce == nonce && s.Addr != ""
		var failure string
		if s != nil {
			failure = s.Failure
		}
		a.mu.Unlock()
		if failure != "" {
			return errors.New(failure)
		}
		if ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("hotspot connection timed out; open both apps, allow Nearby devices and approve the Wi-Fi connection")
		case <-time.After(250 * time.Millisecond):
		}
	}
}
