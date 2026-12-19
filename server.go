package main

// Control Center: a small program on the home PC that shows and controls everything
// (the radio, the computer, the apps) from a phone or another computer.

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	appVersion = "1.1.0"
	updateRepo = "Vakajank-cy/control-center"
	port       = 8650
)

var assetRx = regexp.MustCompile(`(?i)^ControlCenter\.exe$`)

//go:embed ui/*
var uiFiles embed.FS

type Config struct {
	PassHash    string `json:"passHash"` // pbkdf2: salt:hash
	Alerts      bool   `json:"alerts"`
	AutoRestart bool   `json:"autoRestart"` // restart the radio by itself when it stops
	NtfyTopic   string `json:"ntfyTopic"`   // empty: take the radio's topic
	Lang        string `json:"lang"`
}

type Event struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
	Kind string    `json:"kind"` // info, warn, bad, good
}

type Server struct {
	mu       sync.Mutex
	cfg      Config
	sessions map[string]time.Time
	fails    []time.Time
	events   []Event
	radio    RadioInfo
	radioBad int // checks in a row where the radio did not answer
	lastPush map[string]time.Time
	releases map[string]GhRelease
	relAt    time.Time
	cpu      float64
}

func dataDir() string {
	if d := os.Getenv("CC_DATA"); d != "" {
		return d
	}
	if a := os.Getenv("APPDATA"); a != "" {
		return filepath.Join(a, "Control Center")
	}
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "control-center")
}

func (s *Server) load() {
	s.cfg = Config{Alerts: true, AutoRestart: true}
	if b, err := os.ReadFile(filepath.Join(dataDir(), "config.json")); err == nil {
		json.Unmarshal(b, &s.cfg)
	}
	s.sessions = map[string]time.Time{}
	s.lastPush = map[string]time.Time{}
	s.releases = map[string]GhRelease{}
	if b, err := os.ReadFile(filepath.Join(dataDir(), "sessions.json")); err == nil {
		json.Unmarshal(b, &s.sessions)
	}
}

func (s *Server) save() {
	os.MkdirAll(dataDir(), 0o700)
	b, _ := json.MarshalIndent(s.cfg, "", "  ")
	os.WriteFile(filepath.Join(dataDir(), "config.json"), b, 0o600)
	b, _ = json.Marshal(s.sessions)
	os.WriteFile(filepath.Join(dataDir(), "sessions.json"), b, 0o600)
}

func (s *Server) event(kind, text string) {
	s.mu.Lock()
	s.events = append([]Event{{At: time.Now(), Text: text, Kind: kind}}, s.events...)
	if len(s.events) > 60 {
		s.events = s.events[:60]
	}
	s.mu.Unlock()
}

// ---- passwords and sessions ----

func hashPass(p string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	k, _ := pbkdf2.Key(sha256.New, p, salt, 210000, 32)
	return hex.EncodeToString(salt) + ":" + hex.EncodeToString(k)
}

func checkPass(p, stored string) bool {
	parts := strings.SplitN(stored, ":", 2)
	if len(parts) != 2 {
		return false
	}
	salt, _ := hex.DecodeString(parts[0])
	want, _ := hex.DecodeString(parts[1])
	k, _ := pbkdf2.Key(sha256.New, p, salt, 210000, 32)
	return len(want) == 32 && subtle.ConstantTimeCompare(k, want) == 1
}

func sessionHash(tok string) string { h := sha256.Sum256([]byte(tok)); return hex.EncodeToString(h[:]) }

func (s *Server) authed(r *http.Request) bool {
	c, err := r.Cookie("cc_session")
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.sessions[sessionHash(c.Value)]
	return ok && time.Now().Before(exp)
}

func isLoopback(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ---- HTTP ----

func jsonOut(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(v)
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(uiFiles, "ui")
	files := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; img-src 'self' data:")
		files.ServeHTTP(w, r)
	})

	// first run: the password can only be chosen on the PC itself
	mux.HandleFunc("/api/setup", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		has := s.cfg.PassHash != ""
		s.mu.Unlock()
		if r.Method == http.MethodGet {
			jsonOut(w, 200, map[string]any{"needSetup": !has, "local": isLoopback(r), "version": appVersion})
			return
		}
		if has || !isLoopback(r) || r.Header.Get("X-CC") != "1" {
			jsonOut(w, 403, map[string]string{"error": "forbidden"})
			return
		}
		var req struct{ Password string }
		if readJSON(r, &req) != nil || len(req.Password) < 6 {
			jsonOut(w, 400, map[string]string{"error": "short"})
			return
		}
		s.mu.Lock()
		s.cfg.PassHash = hashPass(req.Password)
		s.save()
		s.mu.Unlock()
		s.login(w)
		jsonOut(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("X-CC") != "1" {
			jsonOut(w, 405, nil)
			return
		}
		s.mu.Lock()
		now := time.Now()
		keep := s.fails[:0]
		for _, f := range s.fails {
			if now.Sub(f) < 15*time.Minute {
				keep = append(keep, f)
			}
		}
		s.fails = keep
		tooMany := len(s.fails) >= 8
		hash := s.cfg.PassHash
		s.mu.Unlock()
		if tooMany {
			jsonOut(w, 429, map[string]string{"error": "wait"})
			return
		}
		var req struct{ Password string }
		readJSON(r, &req)
		time.Sleep(300 * time.Millisecond)
		if hash == "" || !checkPass(req.Password, hash) {
			s.mu.Lock()
			s.fails = append(s.fails, time.Now())
			s.mu.Unlock()
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			s.event("warn", "Wrong password from "+host)
			jsonOut(w, 401, map[string]string{"error": "wrong"})
			return
		}
		s.login(w)
		jsonOut(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/logout", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("cc_session"); err == nil {
			s.mu.Lock()
			delete(s.sessions, sessionHash(c.Value))
			s.save()
			s.mu.Unlock()
		}
		http.SetCookie(w, &http.Cookie{Name: "cc_session", Value: "", Path: "/", MaxAge: -1})
		jsonOut(w, 200, map[string]bool{"ok": true})
	})

	// everything below needs a signed-in browser; changes also need the X-CC header (other websites cannot send it)
	api := func(path string, change bool, f func(w http.ResponseWriter, r *http.Request)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if !s.authed(r) {
				jsonOut(w, 401, map[string]string{"error": "login"})
				return
			}
			if change && (r.Method != http.MethodPost || r.Header.Get("X-CC") != "1") {
				jsonOut(w, 403, map[string]string{"error": "forbidden"})
				return
			}
			f(w, r)
		})
	}
	api("/api/status", false, func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, s.status()) })
	api("/api/radio/restart", true, func(w http.ResponseWriter, r *http.Request) {
		if msg := s.restartRadio("by you"); msg != "" {
			jsonOut(w, 409, map[string]string{"error": msg})
			return
		}
		jsonOut(w, 200, map[string]bool{"ok": true})
	})
	api("/api/power", true, func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Action string }
		readJSON(r, &req)
		if err := power(req.Action); err != nil {
			jsonOut(w, 400, map[string]string{"error": err.Error()})
			return
		}
		s.event("info", "Computer: "+req.Action)
		jsonOut(w, 200, map[string]bool{"ok": true})
	})
	api("/api/app", true, func(w http.ResponseWriter, r *http.Request) {
		var req struct{ ID, Action string }
		readJSON(r, &req)
		if err := appAction(req.ID, req.Action); err != nil {
			jsonOut(w, 400, map[string]string{"error": err.Error()})
			return
		}
		s.event("info", fmt.Sprintf("%s: %s", req.ID, req.Action))
		jsonOut(w, 200, map[string]bool{"ok": true})
	})
	api("/api/settings", true, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Alerts, AutoRestart *bool
			NtfyTopic, Lang     *string
			OldPassword         string
			NewPassword         string
		}
		readJSON(r, &req)
		s.mu.Lock()
		defer s.mu.Unlock()
		if req.NewPassword != "" {
			if !checkPass(req.OldPassword, s.cfg.PassHash) {
				jsonOut(w, 401, map[string]string{"error": "wrong"})
				return
			}
			if len(req.NewPassword) < 6 {
				jsonOut(w, 400, map[string]string{"error": "short"})
				return
			}
			s.cfg.PassHash = hashPass(req.NewPassword)
			s.sessions = map[string]time.Time{} // sign out everywhere
		}
		if req.Alerts != nil {
			s.cfg.Alerts = *req.Alerts
		}
		if req.AutoRestart != nil {
			s.cfg.AutoRestart = *req.AutoRestart
		}
		if req.NtfyTopic != nil {
			s.cfg.NtfyTopic = strings.TrimSpace(*req.NtfyTopic)
		}
		if req.Lang != nil {
			s.cfg.Lang = *req.Lang
		}
		s.save()
		jsonOut(w, 200, map[string]bool{"ok": true})
	})
	api("/api/test-alert", true, func(w http.ResponseWriter, r *http.Request) {
		if err := s.push("test", "Control Center", "Test notification ✓", true); err != nil {
			jsonOut(w, 400, map[string]string{"error": err.Error()})
			return
		}
		jsonOut(w, 200, map[string]bool{"ok": true})
	})
	api("/api/update", true, func(w http.ResponseWriter, r *http.Request) {
		info := checkForUpdate(updateRepo, appVersion, assetRx)
		if !info.Newer || info.Asset == "" {
			jsonOut(w, 200, map[string]any{"newer": false})
			return
		}
		if runtime.GOOS != "windows" {
			jsonOut(w, 400, map[string]string{"error": "A new version is out: download it from https://github.com/" + updateRepo + "/releases/latest"})
			return
		}
		next, err := downloadUpdate(info.Asset, "ControlCenter.exe", nil)
		if err == nil {
			var self string
			if self, err = swapInUpdate(next); err == nil {
				jsonOut(w, 200, map[string]any{"newer": true, "ok": true})
				go func() { time.Sleep(500 * time.Millisecond); restartAfterUpdate(self, nil); os.Exit(0) }()
				return
			}
		}
		jsonOut(w, 500, map[string]string{"error": err.Error()})
	})
	api("/api/quit", true, func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, 200, map[string]bool{"ok": true})
		go func() { time.Sleep(300 * time.Millisecond); os.Exit(0) }()
	})
	return mux
}

func (s *Server) login(w http.ResponseWriter) {
	b := make([]byte, 32)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	s.mu.Lock()
	now := time.Now()
	for k, v := range s.sessions {
		if now.After(v) {
			delete(s.sessions, k)
		}
	}
	s.sessions[sessionHash(tok)] = now.Add(60 * 24 * time.Hour)
	s.save()
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "cc_session", Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 60 * 24 * 3600})
}

func (s *Server) status() map[string]any {
	s.mu.Lock()
	radio := s.radio
	events := append([]Event(nil), s.events...)
	cfg := s.cfg
	rel := map[string]GhRelease{}
	for k, v := range s.releases {
		rel[k] = v
	}
	cpu := s.cpu
	s.mu.Unlock()
	apps := listApps()
	for i := range apps {
		if r, ok := rel[apps[i].Repo]; ok {
			apps[i].Latest = r.Version
			apps[i].Newer = apps[i].Version != "" && newerVersion(r.Version, apps[i].Version)
		}
	}
	topic := cfg.NtfyTopic
	if topic == "" {
		topic = radioConfig().NtfyTopic
	}
	return map[string]any{
		"version": appVersion, "pc": pcInfo(cpu), "drives": listDrives(), "radio": radio, "apps": apps, "backup": lastBackup(),
		"events": events, "settings": map[string]any{"alerts": cfg.Alerts, "autoRestart": cfg.AutoRestart, "ntfyTopic": cfg.NtfyTopic, "topic": topic, "lang": cfg.Lang},
		"addresses": addresses(), "now": time.Now(),
	}
}

func addresses() []string {
	var out []string
	ifs, _ := net.InterfaceAddrs()
	for _, a := range ifs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() || ipn.IP.To4() == nil || ipn.IP.IsLinkLocalUnicast() {
			continue
		}
		out = append(out, fmt.Sprintf("http://%s:%d", ipn.IP, port))
	}
	return out
}
