package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ---- the radio ----

type RadioInfo struct {
	Up        bool      `json:"up"`
	Checked   time.Time `json:"checked"`
	Station   string    `json:"station"`
	NowType   string    `json:"nowType"`
	Title     string    `json:"title"`
	Artist    string    `json:"artist"`
	Started   int64     `json:"started"`
	Duration  float64   `json:"duration"`
	Listeners int       `json:"listeners"`
	Live      bool      `json:"live"`
	LiveMode  string    `json:"liveMode"`
	NextNews  string    `json:"nextNews"`
	Played    int       `json:"played"`
	Running   bool      `json:"running"` // the Radio Studio program is running
	Port      int       `json:"port"`
	Public    string    `json:"public"`
}

type radioCfg struct {
	Port      int    `json:"port"`
	Station   string `json:"station"`
	NtfyTopic string `json:"ntfyTopic"`
	News      bool   `json:"news"`
	NewsFrom  int    `json:"newsFrom"`
	NewsTo    int    `json:"newsTo"`
}

func radioConfig() radioCfg {
	c := radioCfg{Port: 8800, News: true, NewsFrom: 7, NewsTo: 22}
	if a := os.Getenv("APPDATA"); a != "" {
		if b, err := os.ReadFile(filepath.Join(a, "Radio Studio", "config.json")); err == nil {
			json.Unmarshal(trimBOM(b), &c)
		}
	}
	if c.Port == 0 {
		c.Port = 8800
	}
	return c
}

func trimBOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

var client = &http.Client{Timeout: 6 * time.Second}

func readRadio() RadioInfo {
	c := radioConfig()
	ri := RadioInfo{Checked: time.Now(), Port: c.Port, Station: c.Station, Running: processRunning("Radio Studio.exe")}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/now", c.Port))
	if err != nil {
		return ri
	}
	defer resp.Body.Close()
	var d struct {
		Station string `json:"station"`
		OnAir   bool   `json:"onAir"`
		Now     struct {
			Type     string  `json:"type"`
			Title    string  `json:"title"`
			Artist   string  `json:"artist"`
			Started  int64   `json:"started"`
			Duration float64 `json:"duration"`
		} `json:"now"`
		Listeners int    `json:"listeners"`
		Live      bool   `json:"live"`
		LiveMode  string `json:"liveMode"`
		NextNews  any    `json:"nextNews"`
		Stats     struct {
			Played int `json:"played"`
		} `json:"stats"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&d) != nil {
		return ri
	}
	ri.Up = d.OnAir
	ri.Station, ri.NowType, ri.Title, ri.Artist = d.Station, d.Now.Type, d.Now.Title, d.Now.Artist
	ri.Started, ri.Duration, ri.Listeners, ri.Live, ri.LiveMode, ri.Played = d.Now.Started, d.Now.Duration, d.Listeners, d.Live, d.LiveMode, d.Stats.Played
	if d.NextNews != nil {
		ri.NextNews = fmt.Sprint(d.NextNews)
	}
	return ri
}

// newsSoon: the radio is preparing or playing the news (from :46 to :03 in news hours) – do not restart then
func newsSoon(t time.Time) bool {
	c := radioConfig()
	if !c.News {
		return false
	}
	m, h := t.Minute(), t.Hour()
	if m >= 46 {
		h = (h + 1) % 24
	} else if m >= 3 {
		return false
	}
	return h >= c.NewsFrom && h <= c.NewsTo
}

func (s *Server) restartRadio(why string) string {
	if why == "by you" && newsSoon(time.Now()) {
		return "news"
	}
	if err := restartRadioProcess(); err != nil {
		return err.Error()
	}
	s.event("info", "Radio restarted "+why)
	return ""
}

// ---- alerts (ntfy.sh, the same service the radio already uses) ----

func (s *Server) push(key, title, msg string, force bool) error {
	s.mu.Lock()
	topic := s.cfg.NtfyTopic
	on := s.cfg.Alerts
	last := s.lastPush[key]
	s.mu.Unlock()
	if topic == "" {
		topic = radioConfig().NtfyTopic
	}
	if topic == "" {
		return errors.New("no ntfy topic")
	}
	if !force && (!on || time.Since(last) < 30*time.Minute) {
		return nil
	}
	req, _ := http.NewRequest("POST", "https://ntfy.sh/"+topic, strings.NewReader(msg))
	req.Header.Set("Title", title)
	req.Header.Set("Tags", "satellite")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy: %s", resp.Status)
	}
	s.mu.Lock()
	s.lastPush[key] = time.Now()
	s.mu.Unlock()
	return nil
}

// watch runs all the time: radio every 20 s, the processor every 5 s, disks and releases now and then.
func (s *Server) watch() {
	go func() {
		for {
			c := cpuPercent(5 * time.Second)
			s.mu.Lock()
			s.cpu = c
			s.mu.Unlock()
		}
	}()
	tick := 0
	for {
		ri := readRadio()
		s.mu.Lock()
		was := s.radio.Up
		if ri.Up {
			s.radioBad = 0
		} else {
			s.radioBad++
		}
		bad, auto := s.radioBad, s.cfg.AutoRestart
		s.radio = ri
		s.mu.Unlock()
		if ri.Up && !was && tick > 0 {
			s.event("good", "Radio is on air")
		}
		if bad == 3 { // about a minute without an answer
			s.event("bad", "Radio is not answering")
			msg := "10 FM is off the air."
			if auto {
				if e := s.restartRadio("by Control Center (it had stopped)"); e == "" {
					msg += " Control Center restarted it."
				}
			}
			s.push("radio", "📻 Radio stopped", msg, false)
		}
		if bad == 12 { // still down after 4 minutes
			s.push("radio-long", "📻 Radio still off", "10 FM is still off the air after 4 minutes. Check the PC.", false)
		}
		if tick%15 == 0 { // every 5 minutes
			for _, d := range listDrives() {
				if d.Total > 20<<30 && d.Free < d.Total/20 {
					s.event("warn", fmt.Sprintf("Disk %s almost full: %s free", d.Root, human(int64(d.Free))))
					s.push("disk-"+d.Root, "💽 Disk almost full", fmt.Sprintf("Drive %s has only %s free.", d.Root, human(int64(d.Free))), false)
				}
			}
		}
		if tick%180 == 0 { // every hour
			go s.refreshReleases()
		}
		tick++
		time.Sleep(20 * time.Second)
	}
}

// ---- updates: the newest release of each app on GitHub ----

type GhRelease struct {
	Version string    `json:"version"`
	When    time.Time `json:"when"`
}

func (s *Server) refreshReleases() {
	for _, a := range knownApps {
		if a.Repo == "" {
			continue
		}
		req, _ := http.NewRequest("GET", "https://api.github.com/repos/"+a.Repo+"/releases/latest", nil)
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "ControlCenter/"+appVersion)
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		var d struct {
			Tag  string    `json:"tag_name"`
			When time.Time `json:"published_at"`
		}
		json.NewDecoder(resp.Body).Decode(&d)
		resp.Body.Close()
		if d.Tag != "" {
			s.mu.Lock()
			s.releases[a.Repo] = GhRelease{Version: strings.TrimPrefix(d.Tag, "v"), When: d.When}
			s.mu.Unlock()
		}
	}
}

func newerVersion(a, b string) bool {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// ---- the last Keeper backup ----

func lastBackup() map[string]any {
	a := os.Getenv("APPDATA")
	if a == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(a, "Keeper", "last-run.json"))
	if err != nil {
		return nil
	}
	var v map[string]any
	json.Unmarshal(b, &v)
	return v
}

func human(b int64) string {
	const k = 1024
	switch {
	case b >= k*k*k*k:
		return fmt.Sprintf("%.1f TB", float64(b)/(k*k*k*k))
	case b >= k*k*k:
		return fmt.Sprintf("%.1f GB", float64(b)/(k*k*k))
	case b >= k*k:
		return fmt.Sprintf("%.0f MB", float64(b)/(k*k))
	}
	return fmt.Sprintf("%d KB", b/k)
}
