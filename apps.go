package main

import (
	"errors"
	"os"
	"path/filepath"
)

type AppDef struct {
	ID      string
	Name    string
	Repo    string
	Exe     string   // process name
	Paths   []string // where it can be, %LOCALAPPDATA% etc. are expanded
	RegName string   // name in "Apps & features", to read the installed version
	Args    []string
	NoStop  bool // never stopped from here (the radio has its own restart)
}

var knownApps = []AppDef{
	{ID: "radio", Name: "Radio Studio (10 FM)", Exe: "Radio Studio.exe", Paths: []string{`%USERPROFILE%\Documents\Radio Studio\Radio Studio.exe`}, Args: []string{"--hidden"}, NoStop: true},
	{ID: "10fm", Name: "10 FM player", Repo: "Vakajank-cy/10fm", Exe: "10FM.exe", Paths: []string{`%LOCALAPPDATA%\Programs\10FM\10FM.exe`}},
	{ID: "bridge", Name: "Bridge", Repo: "Vakajank-cy/bridge", Exe: "Bridge.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Bridge\Bridge.exe`}, RegName: "Bridge"},
	{ID: "veil", Name: "Veil VPN", Repo: "Vakajank-cy/veil", Exe: "Veil.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Veil\Veil.exe`}, RegName: "Veil"},
	{ID: "veilserver", Name: "Veil Server", Repo: "Vakajank-cy/veil", Exe: "VeilServer.exe", Paths: []string{`%LOCALAPPDATA%\Programs\VeilServer\VeilServer.exe`}},
	{ID: "islet", Name: "Islet", Repo: "Vakajank-cy/Islet-WinIsland", Exe: "Islet.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Islet\Islet.exe`}},
	{ID: "keeper", Name: "Keeper", Repo: "Vakajank-cy/keeper", Exe: "Keeper.exe", Paths: []string{`D:\Claude projektai\Keeper\Keeper.exe`, `%LOCALAPPDATA%\Programs\Keeper\Keeper.exe`}},
	{ID: "nova", Name: "Nova Studio", Repo: "Vakajank-cy/nova-studio", Exe: "Nova Studio.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Nova Studio\Nova Studio.exe`}, RegName: "Nova Studio"},
	{ID: "prism", Name: "Prism", Repo: "Vakajank-cy/prism", Exe: "Prism.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Prism\Prism.exe`}, RegName: "Prism"},
	{ID: "frameline", Name: "Frameline", Repo: "Vakajank-cy/frameline", Exe: "Frameline.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Frameline\Frameline.exe`}, RegName: "Frameline"},
	{ID: "cadenza", Name: "Cadenza", Repo: "Vakajank-cy/cadenza", Exe: "Cadenza.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Cadenza\Cadenza.exe`}},
	{ID: "pigiau", Name: "Pigiau", Repo: "Vakajank-cy/pigiau", Exe: "Pigiau.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Pigiau\Pigiau.exe`}, RegName: "Pigiau"},
	{ID: "room404", Name: "404 kambarys", Repo: "Vakajank-cy/room-404", Exe: "404 kambarys.exe", Paths: []string{`%LOCALAPPDATA%\Programs\404 kambarys\404 kambarys.exe`}, RegName: "404 kambarys"},
	{ID: "ek", Name: "Europos Keliai", Repo: "Vakajank-cy/europos-keliai", Exe: "EuroposKeliai.exe", Paths: []string{`%LOCALAPPDATA%\Programs\EuroposKeliai\EuroposKeliai.exe`}},
	{ID: "amber", Name: "Amber", Repo: "Vakajank-cy/amber", Exe: "Amber.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Amber\Amber.exe`}},
}

type AppState struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Repo      string `json:"repo"`
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Version   string `json:"version"`
	Latest    string `json:"latest"`
	Newer     bool   `json:"newer"`
	CanStop   bool   `json:"canStop"`
}

func (a AppDef) path() string {
	for _, p := range a.Paths {
		p = os.ExpandEnv(expandWin(p))
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// %VAR% -> ${VAR}
func expandWin(p string) string {
	out := []byte{}
	for i := 0; i < len(p); i++ {
		if p[i] == '%' {
			if j := indexFrom(p, '%', i+1); j > i {
				out = append(out, []byte("${"+p[i+1:j]+"}")...)
				i = j
				continue
			}
		}
		out = append(out, p[i])
	}
	return string(out)
}

func indexFrom(s string, c byte, from int) int {
	for i := from; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func listApps() []AppState {
	running := runningProcesses()
	reg := installedVersions()
	var out []AppState
	for _, a := range knownApps {
		p := a.path()
		st := AppState{ID: a.ID, Name: a.Name, Repo: a.Repo, Installed: p != "", Running: running[lower(a.Exe)], CanStop: !a.NoStop}
		if a.RegName != "" {
			st.Version = reg[lower(a.RegName)]
		}
		if !st.Installed && !st.Running {
			continue
		}
		out = append(out, st)
	}
	return out
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func findApp(id string) (AppDef, bool) {
	for _, a := range knownApps {
		if a.ID == id {
			return a, true
		}
	}
	return AppDef{}, false
}

func appAction(id, action string) error {
	a, ok := findApp(id)
	if !ok {
		return errors.New("unknown app")
	}
	switch action {
	case "start":
		p := a.path()
		if p == "" {
			return errors.New("not installed")
		}
		return startDetached(p, filepath.Dir(p), a.Args...)
	case "stop":
		if a.NoStop {
			return errors.New("use Restart radio")
		}
		return killProcess(a.Exe)
	}
	return errors.New("unknown action")
}
