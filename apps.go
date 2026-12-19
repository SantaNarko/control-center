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
	Other   []string // where it can be on a Mac or Linux (globs allowed, $HOME expanded)
	RegName string   // name in "Apps & features", to read the installed version
	Args    []string
	NoStop  bool // never stopped from here (the radio has its own restart)
}

var knownApps = []AppDef{
	{ID: "radio", Name: "Radio Studio (10 FM)", Exe: "Radio Studio.exe", Paths: []string{`%USERPROFILE%\Documents\Radio Studio\Radio Studio.exe`}, Args: []string{"--hidden"}, NoStop: true},
	{ID: "10fm", Name: "10 FM player", Repo: "Vakajank-cy/10fm", Exe: "10FM.exe", Paths: []string{`%LOCALAPPDATA%\Programs\10FM\10FM.exe`}, Other: []string{"/Applications/10 FM.app/Contents/MacOS/*", "$HOME/Applications/10 FM.app/Contents/MacOS/*", "$HOME/Applications/10FM*.AppImage", "$HOME/Downloads/10FM*.AppImage", "/usr/bin/10fm", "/opt/10FM/10fm"}},
	{ID: "bridge", Name: "Bridge", Repo: "Vakajank-cy/bridge", Exe: "Bridge.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Bridge\Bridge.exe`}, Other: []string{"/Applications/Bridge.app/Contents/MacOS/*", "$HOME/Applications/Bridge.app/Contents/MacOS/*", "$HOME/Applications/Bridge*.AppImage", "$HOME/Downloads/Bridge*.AppImage", "/usr/bin/bridge", "/opt/Bridge/bridge"}, RegName: "Bridge"},
	{ID: "veil", Name: "Veil VPN", Repo: "Vakajank-cy/veil", Exe: "Veil.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Veil\Veil.exe`}, Other: []string{"/Applications/Veil.app/Contents/MacOS/*", "$HOME/Applications/Veil.app/Contents/MacOS/*", "$HOME/Applications/Veil*.AppImage", "$HOME/Downloads/Veil*.AppImage", "/usr/bin/veil", "/opt/Veil/veil"}, RegName: "Veil"},
	{ID: "veilserver", Name: "Veil Server", Repo: "Vakajank-cy/veil", Exe: "VeilServer.exe", Paths: []string{`%LOCALAPPDATA%\Programs\VeilServer\VeilServer.exe`}, Other: []string{"$HOME/Applications/VeilServer*.AppImage", "$HOME/Downloads/VeilServer*.AppImage", "/usr/bin/veilserver", "/opt/VeilServer/veilserver"}},
	{ID: "islet", Name: "Islet", Repo: "Vakajank-cy/Islet-WinIsland", Exe: "Islet.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Islet\Islet.exe`}},
	{ID: "keeper", Name: "Keeper", Repo: "Vakajank-cy/keeper", Exe: "Keeper.exe", Paths: []string{`D:\Claude projektai\Keeper\Keeper.exe`, `%LOCALAPPDATA%\Programs\Keeper\Keeper.exe`}, Other: []string{"/Applications/Keeper.app/Contents/MacOS/*", "$HOME/Applications/Keeper.app/Contents/MacOS/*", "$HOME/Applications/Keeper*.AppImage", "$HOME/Downloads/Keeper*.AppImage", "/usr/bin/keeper", "/opt/Keeper/keeper"}},
	{ID: "nova", Name: "Nova Studio", Repo: "Vakajank-cy/nova-studio", Exe: "Nova Studio.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Nova Studio\Nova Studio.exe`}, Other: []string{"/Applications/Nova Studio.app/Contents/MacOS/*", "$HOME/Applications/Nova Studio.app/Contents/MacOS/*", "$HOME/Applications/Nova*Studio*.AppImage", "$HOME/Downloads/Nova*Studio*.AppImage", "/usr/bin/nova-studio", "/opt/Nova*Studio/nova-studio"}, RegName: "Nova Studio"},
	{ID: "prism", Name: "Prism", Repo: "Vakajank-cy/prism", Exe: "Prism.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Prism\Prism.exe`}, Other: []string{"/Applications/Prism.app/Contents/MacOS/*", "$HOME/Applications/Prism.app/Contents/MacOS/*", "$HOME/Applications/Prism*.AppImage", "$HOME/Downloads/Prism*.AppImage", "/usr/bin/prism", "/opt/Prism/prism"}, RegName: "Prism"},
	{ID: "frameline", Name: "Frameline", Repo: "Vakajank-cy/frameline", Exe: "Frameline.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Frameline\Frameline.exe`}, Other: []string{"/Applications/Frameline.app/Contents/MacOS/*", "$HOME/Applications/Frameline.app/Contents/MacOS/*", "$HOME/Applications/Frameline*.AppImage", "$HOME/Downloads/Frameline*.AppImage", "/usr/bin/frameline", "/opt/Frameline/frameline"}, RegName: "Frameline"},
	{ID: "cadenza", Name: "Cadenza", Repo: "Vakajank-cy/cadenza", Exe: "Cadenza.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Cadenza\Cadenza.exe`}, Other: []string{"/Applications/Cadenza.app/Contents/MacOS/*", "$HOME/Applications/Cadenza.app/Contents/MacOS/*", "$HOME/Applications/Cadenza*.AppImage", "$HOME/Downloads/Cadenza*.AppImage", "/usr/bin/cadenza", "/opt/Cadenza/cadenza"}},
	{ID: "pigiau", Name: "Pigiau", Repo: "Vakajank-cy/pigiau", Exe: "Pigiau.exe", Paths: []string{`%LOCALAPPDATA%\Programs\Pigiau\Pigiau.exe`}, Other: []string{"/Applications/Pigiau.app/Contents/MacOS/*", "$HOME/Applications/Pigiau.app/Contents/MacOS/*", "$HOME/Applications/Pigiau*.AppImage", "$HOME/Downloads/Pigiau*.AppImage", "/usr/bin/pigiau", "/opt/Pigiau/pigiau"}, RegName: "Pigiau"},
	{ID: "room404", Name: "404 kambarys", Repo: "Vakajank-cy/room-404", Exe: "404 kambarys.exe", Paths: []string{`%LOCALAPPDATA%\Programs\404 kambarys\404 kambarys.exe`}, Other: []string{"/Applications/404 kambarys.app/Contents/MacOS/*", "$HOME/Applications/404 kambarys.app/Contents/MacOS/*", "$HOME/Applications/404*kambarys*.AppImage", "$HOME/Downloads/404*kambarys*.AppImage", "/usr/bin/404-kambarys", "/opt/404*kambarys/404-kambarys"}, RegName: "404 kambarys"},
	{ID: "ek", Name: "Europos Keliai", Repo: "Vakajank-cy/europos-keliai", Exe: "EuroposKeliai.exe", Paths: []string{`%LOCALAPPDATA%\Programs\EuroposKeliai\EuroposKeliai.exe`}, Other: []string{"/Applications/EuroposKeliai.app/Contents/MacOS/*", "$HOME/Applications/EuroposKeliai.app/Contents/MacOS/*", "$HOME/Applications/EuroposKeliai*.AppImage", "$HOME/Downloads/EuroposKeliai*.AppImage", "/usr/bin/europoskeliai", "/opt/EuroposKeliai/europoskeliai"}},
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
	if p := otherPath(a); p != "" {
		return p
	}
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
