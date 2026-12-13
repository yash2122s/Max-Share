package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Grant struct {
	Peer  string
	Until time.Time
	Token string
	Items map[string]string // itemKey -> absolute filesystem path or content:// URI
}

type bridgeInfo struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
}

func (a *Engine) storageBridge() (bridgeInfo, bool) {
	b, e := os.ReadFile(filepath.Join(a.dir, "storage-bridge"))
	if e != nil {
		return bridgeInfo{}, false
	}
	var info bridgeInfo
	if json.Unmarshal(b, &info) != nil || info.Port < 1 || info.Token == "" {
		return bridgeInfo{}, false
	}
	return info, true
}

var bridgeClient = &http.Client{
	Timeout: 10 * time.Minute,
	Transport: &http.Transport{
		MaxIdleConnsPerHost: 8,
		WriteBufferSize:     1 << 20,
		ReadBufferSize:      1 << 20,
	},
}

func (a *Engine) bridgeRequest(method, route string, q url.Values) (*http.Response, error) {
	info, ok := a.storageBridge()
	if !ok {
		return nil, errors.New("Android storage bridge unavailable")
	}
	u := fmt.Sprintf("http://127.0.0.1:%d%s?%s", info.Port, route, q.Encode())
	req, e := http.NewRequest(method, u, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Bearer "+info.Token)
	resp, e := bridgeClient.Do(req)
	if e != nil {
		return nil, e
	}
	if resp.StatusCode != 200 {
		defer resp.Body.Close()
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, errors.New(strings.TrimSpace(string(msg)))
	}
	return resp, nil
}

func (a *Engine) registerGrant(rawPaths []string, peer string) ([]string, error) {
	if len(rawPaths) == 0 {
		return nil, errors.New("select at least one file or folder")
	}
	tok := token(16)
	g := &Grant{Peer: peer, Until: time.Now().Add(24 * time.Hour), Token: tok, Items: map[string]string{}}
	out := make([]string, 0, len(rawPaths))
	for i, raw := range rawPaths {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		// Relative paths inside Share continue to work directly.
		if !filepath.IsAbs(raw) && !strings.HasPrefix(raw, "content://") {
			if !pathOK(raw) || raw == "." {
				return nil, fmt.Errorf("invalid path: %s", raw)
			}
			out = append(out, raw)
			continue
		}
		baseName := filepath.Base(raw)
		if strings.HasPrefix(raw, "content://") {
			baseName = fmt.Sprintf("item-%d", i+1)
			if resp, e := a.bridgeRequest("GET", "/meta", url.Values{"uri": {raw}}); e == nil {
				var m struct {
					Name string `json:"name"`
				}
				if json.NewDecoder(resp.Body).Decode(&m) == nil && m.Name != "" {
					baseName = m.Name
				}
				resp.Body.Close()
			}
		}
		baseName = strings.ReplaceAll(baseName, "/", "_")
		baseName = strings.ReplaceAll(baseName, "\\", "_")
		if baseName == "" || baseName == "." || baseName == ".." {
			baseName = fmt.Sprintf("item-%d", i+1)
		}
		key := fmt.Sprintf("%d-%s", i, baseName)
		g.Items[key] = raw
		out = append(out, path.Join("grant", tok, key))
	}
	if len(g.Items) > 0 {
		a.mu.Lock()
		if a.grants == nil {
			a.grants = map[string]*Grant{}
		}
		for k, old := range a.grants {
			if time.Now().After(old.Until) {
				delete(a.grants, k)
			}
		}
		a.grants[tok] = g
		if e := a.save(); e != nil {
			delete(a.grants, tok)
			a.mu.Unlock()
			return nil, e
		}
		a.mu.Unlock()
	}
	if len(out) == 0 {
		return nil, errors.New("select at least one file or folder")
	}
	return out, nil
}

func (a *Engine) resolveGrant(s, peer string) (target string, rel string, ok bool) {
	parts := strings.SplitN(s, "/", 4)
	if len(parts) < 3 || parts[0] != "grant" {
		return "", "", false
	}
	tok, key := parts[1], parts[2]
	a.mu.Lock()
	g := a.grants[tok]
	a.mu.Unlock()
	if g == nil || g.Peer != peer || time.Now().After(g.Until) {
		return "", "", false
	}
	t, exists := g.Items[key]
	if !exists {
		return "", "", false
	}
	if len(parts) == 4 {
		rel = parts[3]
	}
	return t, rel, true
}

func (a *Engine) serveGranted(w http.ResponseWriter, r *http.Request, s string) {
	target, rel, ok := a.resolveGrant(s, fingerprint(r.TLS.PeerCertificates[0].Raw))
	if !ok {
		http.Error(w, "grant expired or unknown", 404)
		return
	}
	if strings.HasPrefix(target, "content://") {
		a.serveBridge(w, r, target, rel)
		return
	}
	// Local filesystem path (absolute)
	full := target
	if rel != "" {
		if !pathOK(rel) {
			http.Error(w, "invalid path", 400)
			return
		}
		root, e := os.OpenRoot(target)
		if e != nil {
			http.Error(w, "folder unavailable", 503)
			return
		}
		defer root.Close()
		switch r.URL.Path {
		case "/list":
			ls, e := entries(root, rel)
			if e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
			reply(w, ls)
			return
		case "/meta", "/read", "/hash":
			f, e := root.Open(rel)
			if e != nil {
				http.Error(w, e.Error(), 404)
				return
			}
			defer f.Close()
			serveOpenFile(w, r, f)
			return
		}
	}
	info, e := os.Stat(full)
	if e != nil {
		http.Error(w, e.Error(), 404)
		return
	}
	if info.IsDir() {
		if r.URL.Path == "/meta" {
			reply(w, Meta{0, true, info.ModTime().UnixNano()})
			return
		}
		if r.URL.Path == "/list" {
			root, e := os.OpenRoot(full)
			if e != nil {
				http.Error(w, e.Error(), 503)
				return
			}
			defer root.Close()
			ls, e := entries(root, ".")
			if e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
			reply(w, ls)
			return
		}
		http.Error(w, "directory", 400)
		return
	}
	f, e := os.Open(full)
	if e != nil {
		http.Error(w, e.Error(), 404)
		return
	}
	defer f.Close()
	serveOpenFile(w, r, f)
}

func serveOpenFile(w http.ResponseWriter, r *http.Request, f *os.File) {
	i, e := f.Stat()
	if e != nil || (!i.IsDir() && !i.Mode().IsRegular()) {
		http.Error(w, "unsupported file", 400)
		return
	}
	switch r.URL.Path {
	case "/meta":
		reply(w, Meta{i.Size(), i.IsDir(), i.ModTime().UnixNano()})
	case "/hash":
		if !i.Mode().IsRegular() {
			http.Error(w, "directory", 400)
			return
		}
		h := sha256.New()
		if _, e := io.Copy(h, f); e != nil {
			http.Error(w, e.Error(), 500)
			return
		}
		reply(w, hex.EncodeToString(h.Sum(nil)))
	case "/read":
		if i.IsDir() {
			http.Error(w, "directory", 400)
			return
		}
		if e = serveChunk(w, r, f, i.Size()); e != nil {
			http.Error(w, e.Error(), 400)
		}
	}
}

func (a *Engine) serveBridge(w http.ResponseWriter, r *http.Request, uri, rel string) {
	q := url.Values{"uri": {uri}}
	if rel != "" {
		q.Set("rel", rel)
	}
	switch r.URL.Path {
	case "/meta":
		resp, e := a.bridgeRequest("GET", "/meta", q)
		if e != nil {
			http.Error(w, e.Error(), 502)
			return
		}
		defer resp.Body.Close()
		var m Meta
		if json.NewDecoder(resp.Body).Decode(&m) != nil {
			http.Error(w, "invalid bridge meta", 502)
			return
		}
		reply(w, m)
	case "/list":
		resp, e := a.bridgeRequest("GET", "/list", q)
		if e != nil {
			http.Error(w, e.Error(), 502)
			return
		}
		defer resp.Body.Close()
		var ls []Entry
		if json.NewDecoder(resp.Body).Decode(&ls) != nil {
			http.Error(w, "invalid bridge list", 502)
			return
		}
		reply(w, ls)
	case "/hash":
		resp, e := a.bridgeRequest("GET", "/hash", q)
		if e != nil {
			http.Error(w, e.Error(), 502)
			return
		}
		defer resp.Body.Close()
		var sum string
		if json.NewDecoder(resp.Body).Decode(&sum) != nil {
			http.Error(w, "invalid bridge hash", 502)
			return
		}
		reply(w, sum)
	case "/read":
		q.Set("offset", r.URL.Query().Get("offset"))
		q.Set("n", r.URL.Query().Get("n"))
		resp, e := a.bridgeRequest("GET", "/read", q)
		if e != nil {
			http.Error(w, e.Error(), 502)
			return
		}
		defer resp.Body.Close()
		if resp.ContentLength >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
		}
		bp := transferBufPool.Get().(*[]byte)
		buf := *bp
		defer transferBufPool.Put(bp)
		io.CopyBuffer(w, source(w, resp.Body), buf)
	}
}

type LocalItem struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Dir      bool   `json:"dir"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	Category string `json:"category"`
}

func fileCategory(name string, dir bool) string {
	if dir {
		return "folder"
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic", ".bmp", ".svg", ".raw", ".dng":
		return "photos"
	case ".mp4", ".mkv", ".mov", ".avi", ".webm", ".m4v", ".3gp", ".ts":
		return "videos"
	case ".mp3", ".aac", ".flac", ".wav", ".ogg", ".m4a", ".opus":
		return "music"
	case ".apk", ".apks", ".xapk", ".exe", ".msi":
		return "apps"
	case ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".txt", ".md", ".csv", ".json", ".zip", ".rar", ".7z":
		return "documents"
	default:
		return "other"
	}
}

func (a *Engine) localBrowse(in Input) (any, error) {
	home, _ := os.UserHomeDir()
	type rootItem struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	roots := []rootItem{}
	if runtime.GOOS == "windows" {
		for _, sub := range []string{"Downloads", "Documents", "Pictures", "Videos", "Music", "Desktop"} {
			p := filepath.Join(home, sub)
			if st, e := os.Stat(p); e == nil && st.IsDir() {
				roots = append(roots, rootItem{Name: sub, Path: p})
			}
		}
		for c := 'C'; c <= 'Z'; c++ {
			drv := fmt.Sprintf("%c:\\", c)
			if _, e := os.Stat(drv); e == nil {
				roots = append(roots, rootItem{Name: fmt.Sprintf("Drive %c:", c), Path: drv})
			}
		}
	} else {
		roots = append(roots, rootItem{Name: "Shared", Path: a.cfg.Share})
		if home != "" {
			roots = append(roots, rootItem{Name: "Home", Path: home})
		}
	}

	target := strings.TrimSpace(in.Path)
	if target == "" || target == "." {
		if len(roots) > 0 {
			target = roots[0].Path
		} else {
			target = a.cfg.Share
		}
	}
	ls, e := os.ReadDir(target)
	if e != nil {
		return map[string]any{"roots": roots, "path": target, "items": []LocalItem{}, "error": "Cannot access this location: " + e.Error()}, nil
	}
	q := strings.ToLower(strings.TrimSpace(in.Value))
	cat := strings.ToLower(strings.TrimSpace(in.Action))
	items := make([]LocalItem, 0, len(ls))
	for _, entry := range ls {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		info, ie := entry.Info()
		if ie != nil {
			continue
		}
		isDir := entry.IsDir()
		c := fileCategory(name, isDir)
		if cat != "" && cat != "all" && !isDir && c != cat {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(name), q) {
			continue
		}
		items = append(items, LocalItem{
			Name:     name,
			Path:     filepath.Join(target, name),
			Dir:      isDir,
			Size:     info.Size(),
			Modified: info.ModTime().UnixMilli(),
			Category: c,
		})
	}
	sortMode := strings.ToLower(strings.TrimSpace(in.ID))
	sort.Slice(items, func(i, j int) bool {
		if items[i].Dir != items[j].Dir {
			return items[i].Dir
		}
		switch sortMode {
		case "size":
			return items[i].Size > items[j].Size
		case "date":
			return items[i].Modified > items[j].Modified
		case "type":
			if items[i].Category != items[j].Category {
				return items[i].Category < items[j].Category
			}
			return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
		default:
			return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
		}
	})
	return map[string]any{"roots": roots, "path": target, "items": items}, nil
}
