package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	qr "github.com/skip2/go-qrcode"
	"net"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const offlinePrefix = "maxshare:direct:"

var offlinePattern = regexp.MustCompile(`^([a-f0-9]{64}):([a-f0-9]{48}):([a-f0-9]{32}):([a-f0-9]{32}):([0-9]{1,5})$`)

func offlineCode(id, secret string, p directPlan) string {
	return fmt.Sprintf("%s%s:%s:%s:%s:%d", offlinePrefix, id, secret, p.Nonce, p.Password, p.Port)
}
func parseOffline(raw, self string) (string, string, directPlan, error) {
	parts := offlinePattern.FindStringSubmatch(strings.TrimPrefix(raw, offlinePrefix))
	if !strings.HasPrefix(raw, offlinePrefix) || parts == nil || parts[1] == self {
		return "", "", directPlan{}, errors.New("scan the other device's MAX Share hotspot QR")
	}
	port, _ := strconv.Atoi(parts[5])
	p := directPlan{parts[3], "DIRECT-MS-" + parts[3][:8], parts[4], false, port}
	if !p.valid() {
		return "", "", p, errors.New("invalid hotspot QR")
	}
	return parts[1], parts[2], p, nil
}

func (a *Engine) startOffline(peer string, p directPlan) (*directSession, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.stopOfflineLocked(); err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	s := &directSession{QR: true, Plan: p, Peer: peer, Started: time.Now(), stop: stop}
	if p.Host {
		s.Invitation = token(24)
	}
	a.info = Link{}
	a.direct = s
	go a.configure(ctx, s)
	return s, nil
}

func (a *Engine) stopOfflineLocked() error {
	for _, j := range a.cfg.Jobs {
		if j.running {
			return errors.New("pause the current transfer first")
		}
	}
	for _, j := range a.cfg.Outgoing {
		if j.State == "Transferring" || j.State == "Queued" {
			return errors.New("pause the current transfer first")
		}
	}
	if s := a.direct; s != nil {
		s.stop()
		a.direct = nil
	}
	return nil
}

func (a *Engine) qrAction(ctx context.Context, cmd string, in Input) (any, error) {
	if cmd == "qrStatus" || cmd == "qrStop" {
		a.mu.Lock()
		defer a.mu.Unlock()
		s := a.direct
		if cmd == "qrStop" && (s == nil || !s.QR) {
			return true, nil
		}
		if s == nil || !s.QR {
			return nil, errors.New("hotspot closed")
		}
		if cmd == "qrStop" {
			return true, a.stopOfflineLocked()
		}
		if s.Failure != "" {
			return nil, errors.New(s.Failure)
		}
		if s.Invitation != "" && time.Since(s.Started) >= 3*time.Minute {
			return nil, errors.New("QR expired. Restart Receive.")
		}
		return map[string]string{"peer": s.Peer}, nil
	}
	if runtime.GOOS != "android" && runtime.GOOS != "windows" {
		return nil, errors.New("use LAN on this platform")
	}
	host := cmd == "qrHost"
	var p directPlan
	var id, secret string
	var err error
	if host {
		nonce := token(16)
		p = directPlan{nonce, "DIRECT-MS-" + nonce[:8], token(16), true, a.port}
	} else {
		if runtime.GOOS != "android" {
			return nil, errors.New("show the PC hotspot QR and scan it with Android")
		}
		id, secret, p, err = parseOffline(in.Value, a.id)
		if err != nil {
			return nil, err
		}
		// Each request needs a fresh local nonce, even when retrying the same QR.
		p.Nonce = token(16)
	}
	s, err := a.startOffline(id, p)
	if err != nil {
		return nil, err
	}
	timeout := 95 * time.Second
	if host {
		timeout = 25 * time.Second
	}
	wait, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-wait.Done():
			return nil, errors.New("connection timed out. Retry or use LAN")
		case <-ticker.C:
		}
		a.mu.Lock()
		active, ready, fail, port, invite := a.direct == s, s.Ready, s.Failure, s.Proxy, s.Invitation
		a.mu.Unlock()
		if !active {
			return nil, errors.New("hotspot cancelled")
		}
		if fail != "" {
			return nil, errors.New(fail)
		}
		if !ready {
			continue
		}
		if host {
			png, e := qr.Encode(offlineCode(a.id, invite, p), qr.Medium, 480)
			return map[string]string{"code": offlineCode(a.id, invite, p), "image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)}, e
		}
		return a.pairOffline(wait, s, secret, port)
	}
}

// The loopback listener is an Android Network-bound tunnel to the DHCP gateway.
// Pin the remote TLS certificate from the QR before sending the single-use token.
func (a *Engine) pairOffline(ctx context.Context, s *directSession, secret string, port int) (Peer, error) {
	a.mu.Lock()
	name := a.cfg.Name
	a.mu.Unlock()
	p := Peer{ID: s.Peer, Addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	r, err := a.request(ctx, p, "/pair", nil, Pair{secret, name, a.port})
	if err != nil {
		return Peer{}, err
	}
	defer r.Body.Close()
	if err = json.NewDecoder(r.Body).Decode(&p.Name); err != nil {
		return Peer{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.direct != s || s.Failure != "" {
		return Peer{}, errors.New("connection changed. Scan again")
	}
	s.Addr = p.Addr
	// Never persist a transient local proxy port as a trusted device address.
	p.Addr = a.cfg.Peers[p.ID].Addr
	a.cfg.Peers[p.ID] = p
	return p, a.save()
}
