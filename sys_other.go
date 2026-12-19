//go:build !windows

package main

// Control Center on a Mac or Linux computer: the same page, with the computer's real
// processor, memory, disks, programs and power buttons.

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Drive struct {
	Root  string `json:"root"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
}

func isMac() bool { return runtime.GOOS == "darwin" }

func out(name string, args ...string) string {
	b, _ := exec.Command(name, args...).Output()
	return strings.TrimSpace(string(b))
}

func statDrive(root, label, kind string) (Drive, bool) {
	var s syscall.Statfs_t
	if syscall.Statfs(root, &s) != nil || s.Blocks == 0 {
		return Drive{}, false
	}
	return Drive{Root: root, Label: label, Kind: kind, Total: uint64(s.Blocks) * uint64(s.Bsize), Free: uint64(s.Bavail) * uint64(s.Bsize)}, true
}

// listDrives: the main disk plus USB sticks, external and network disks
func listDrives() []Drive {
	var list []Drive
	if d, ok := statDrive("/", "System", "fixed"); ok {
		list = append(list, d)
	}
	if isMac() {
		ents, _ := os.ReadDir("/Volumes")
		for _, e := range ents {
			p := filepath.Join("/Volumes", e.Name())
			if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink != 0 { // the system disk is a link here
				continue
			}
			if d, ok := statDrive(p, e.Name(), "usb"); ok {
				list = append(list, d)
			}
		}
		return list
	}
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return list
	}
	defer f.Close()
	seen := map[string]bool{"/": true}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		if len(fs) < 3 {
			continue
		}
		dev, mnt, typ := fs[0], strings.ReplaceAll(fs[1], `\040`, " "), fs[2]
		kind := ""
		switch {
		case typ == "nfs" || typ == "nfs4" || typ == "cifs" || typ == "smb3" || strings.HasPrefix(typ, "fuse.sshfs"):
			kind = "network"
		case strings.HasPrefix(dev, "/dev/") && (strings.HasPrefix(mnt, "/media/") || strings.HasPrefix(mnt, "/run/media/") || (strings.HasPrefix(mnt, "/mnt/") && strings.Count(mnt, "/") == 2)):
			kind = "usb"
		case strings.HasPrefix(dev, "/dev/") && (mnt == "/home" || strings.HasPrefix(mnt, "/data")):
			kind = "fixed"
		}
		if kind == "" || seen[mnt] {
			continue
		}
		seen[mnt] = true
		if d, ok := statDrive(mnt, filepath.Base(mnt), kind); ok {
			list = append(list, d)
		}
	}
	return list
}

// ---------------------------------------------------------------- processor
func cpuTimes() (idle, total uint64, ok bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	line := strings.SplitN(string(b), "\n", 2)[0]
	fs := strings.Fields(line)
	if len(fs) < 5 || fs[0] != "cpu" {
		return 0, 0, false
	}
	for i, v := range fs[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		total += n
		if i == 3 || i == 4 { // idle, iowait
			idle += n
		}
	}
	return idle, total, true
}

func cpuPercent(d time.Duration) float64 {
	if isMac() {
		// `top` takes two samples; the second line is the real one
		s := out("top", "-l", "2", "-n", "0", "-s", strconv.Itoa(int(d.Seconds()+0.5)))
		val := -1.0
		for _, l := range strings.Split(s, "\n") {
			if strings.HasPrefix(l, "CPU usage:") {
				for _, part := range strings.Split(strings.TrimPrefix(l, "CPU usage:"), ",") {
					part = strings.TrimSpace(part)
					if strings.HasSuffix(part, "idle") {
						if f, err := strconv.ParseFloat(strings.TrimSuffix(strings.Fields(part)[0], "%"), 64); err == nil {
							val = 100 - f
						}
					}
				}
			}
		}
		if val < 0 {
			return 0
		}
		return val
	}
	i1, t1, ok := cpuTimes()
	time.Sleep(d)
	i2, t2, ok2 := cpuTimes()
	if !ok || !ok2 || t2 <= t1 {
		return 0
	}
	return 100 * (1 - float64(i2-i1)/float64(t2-t1))
}

// ---------------------------------------------------------------- the computer
func osName() string {
	if isMac() {
		return strings.TrimSpace("macOS " + out("sw_vers", "-productVersion"))
	}
	b, _ := os.ReadFile("/etc/os-release")
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "PRETTY_NAME=") {
			return strings.Trim(strings.TrimPrefix(l, "PRETTY_NAME="), `"`)
		}
	}
	return "Linux"
}

func memory() (used, total uint64) {
	if isMac() {
		total, _ = strconv.ParseUint(out("sysctl", "-n", "hw.memsize"), 10, 64)
		page := uint64(4096)
		var free uint64
		for _, l := range strings.Split(out("vm_stat"), "\n") {
			if strings.Contains(l, "page size of") {
				for _, w := range strings.Fields(l) {
					if n, err := strconv.ParseUint(w, 10, 64); err == nil {
						page = n
					}
				}
			}
			for _, k := range []string{"Pages free:", "Pages inactive:", "Pages speculative:", "Pages purgeable:"} {
				if strings.HasPrefix(l, k) {
					n, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(l, k)), "."), 10, 64)
					free += n * page
				}
			}
		}
		if free > total {
			free = total
		}
		return total - free, total
	}
	b, _ := os.ReadFile("/proc/meminfo")
	var avail uint64
	for _, l := range strings.Split(string(b), "\n") {
		fs := strings.Fields(l)
		if len(fs) < 2 {
			continue
		}
		n, _ := strconv.ParseUint(fs[1], 10, 64)
		switch fs[0] {
		case "MemTotal:":
			total = n * 1024
		case "MemAvailable:":
			avail = n * 1024
		}
	}
	if avail > total {
		avail = total
	}
	return total - avail, total
}

func uptime() int64 {
	if isMac() {
		// { sec = 1734600000, usec = 0 } ...
		s := out("sysctl", "-n", "kern.boottime")
		if i := strings.Index(s, "sec = "); i >= 0 {
			f := strings.FieldsFunc(s[i+6:], func(r rune) bool { return r < '0' || r > '9' })
			if len(f) > 0 {
				if t, err := strconv.ParseInt(f[0], 10, 64); err == nil {
					return time.Now().Unix() - t
				}
			}
		}
		return 0
	}
	b, _ := os.ReadFile("/proc/uptime")
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return int64(v)
}

func battery() map[string]any {
	if isMac() {
		s := out("pmset", "-g", "batt")
		i := strings.Index(s, "%")
		if i < 0 {
			return nil
		}
		j := i
		for j > 0 && s[j-1] >= '0' && s[j-1] <= '9' {
			j--
		}
		p, _ := strconv.Atoi(s[j:i])
		return map[string]any{"percent": p, "plugged": strings.Contains(s, "AC Power")}
	}
	ents, _ := filepath.Glob("/sys/class/power_supply/BAT*")
	if len(ents) == 0 {
		return nil
	}
	c, _ := os.ReadFile(filepath.Join(ents[0], "capacity"))
	st, _ := os.ReadFile(filepath.Join(ents[0], "status"))
	p, _ := strconv.Atoi(strings.TrimSpace(string(c)))
	return map[string]any{"percent": p, "plugged": strings.TrimSpace(string(st)) != "Discharging"}
}

func pcInfo(cpu float64) map[string]any {
	n, _ := os.Hostname()
	used, total := memory()
	return map[string]any{"name": n, "os": osName(), "cpu": cpu, "memUsed": used, "memTotal": total, "uptime": uptime(), "battery": battery()}
}

// ---------------------------------------------------------------- programs
func procName(exe string) string { return lower(strings.TrimSuffix(filepath.Base(exe), ".exe")) }

func runningProcesses() map[string]bool {
	res := map[string]bool{}
	for _, l := range strings.Split(out("ps", "-A", "-o", "comm="), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		n := procName(l)
		res[n] = true
		res[n+".exe"] = true // the app list uses Windows names
	}
	return res
}

func processRunning(exe string) bool { return runningProcesses()[procName(exe)] }

func killProcess(exe string) error {
	if !processRunning(exe) {
		return nil
	}
	return exec.Command("pkill", "-x", strings.TrimSuffix(filepath.Base(exe), ".exe")).Run()
}

func startDetached(p, dir string, args ...string) error {
	var c *exec.Cmd
	if isMac() && strings.Contains(p, ".app/Contents/MacOS/") {
		app := p[:strings.Index(p, ".app/")+4]
		c = exec.Command("open", append([]string{"-a", app, "--args"}, args...)...)
	} else {
		c = exec.Command(p, args...)
	}
	c.Dir = dir
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

// otherPath finds an app on a Mac or Linux computer (see AppDef.Other)
func otherPath(a AppDef) string {
	home, _ := os.UserHomeDir()
	for _, pat := range a.Other {
		pat = strings.ReplaceAll(pat, "$HOME", home)
		m, _ := filepath.Glob(pat)
		for _, p := range m {
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
				return p
			}
		}
	}
	return ""
}

// The radio studio only runs on the Windows computer
func restartRadioProcess() error { return errors.New("Radio Studio runs on Windows only") }

// ---------------------------------------------------------------- power
func power(action string) error {
	if isMac() {
		script := map[string]string{
			"restart":  `tell application "System Events" to restart`,
			"shutdown": `tell application "System Events" to shut down`,
		}[action]
		switch action {
		case "restart", "shutdown":
			if powerTimer != nil {
				powerTimer.Stop()
			}
			powerTimer = time.AfterFunc(30*time.Second, func() { exec.Command("osascript", "-e", script).Run() })
			return nil
		case "cancel":
			if powerTimer != nil {
				powerTimer.Stop()
				powerTimer = nil
			}
			return nil
		case "lock":
			return exec.Command("pmset", "displaysleepnow").Run()
		case "sleep":
			go func() { time.Sleep(2 * time.Second); exec.Command("pmset", "sleepnow").Run() }()
			return nil
		}
		return errors.New("unknown action")
	}
	switch action {
	case "restart":
		return exec.Command("shutdown", "-r", "+1", "Control Center: restarting in 1 minute").Run()
	case "shutdown":
		return exec.Command("shutdown", "-h", "+1", "Control Center: shutting down in 1 minute").Run()
	case "cancel":
		return exec.Command("shutdown", "-c").Run()
	case "lock":
		if err := exec.Command("loginctl", "lock-session").Run(); err != nil {
			return exec.Command("xdg-screensaver", "lock").Run()
		}
		return nil
	case "sleep":
		go func() { time.Sleep(2 * time.Second); exec.Command("systemctl", "suspend").Run() }()
		return nil
	}
	return errors.New("unknown action")
}

// a Mac restart / shut down waits 30 s so it can still be cancelled
var powerTimer *time.Timer

// No "Apps & features" list here; versions come from the apps' own files when there are any
func installedVersions() map[string]string { return map[string]string{} }

// runAtLogin starts Control Center quietly when you sign in
func runAtLogin() {
	exe, err := os.Executable()
	if err != nil || strings.Contains(exe, "go-build") {
		return
	}
	home, _ := os.UserHomeDir()
	if isMac() {
		dir := filepath.Join(home, "Library", "LaunchAgents")
		os.MkdirAll(dir, 0o755)
		plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>com.vakajank.controlcenter</string>
<key>ProgramArguments</key><array><string>` + exe + `</string><string>--hidden</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>
`
		os.WriteFile(filepath.Join(dir, "com.vakajank.controlcenter.plist"), []byte(plist), 0o644)
		return
	}
	if ai := os.Getenv("APPIMAGE"); ai != "" {
		exe = ai
	}
	dir := filepath.Join(home, ".config", "autostart")
	os.MkdirAll(dir, 0o755)
	desktop := "[Desktop Entry]\nType=Application\nName=Control Center\nExec=\"" + exe + "\" --hidden\nX-GNOME-Autostart-enabled=true\n"
	os.WriteFile(filepath.Join(dir, "control-center.desktop"), []byte(desktop), 0o644)
}

func openBrowser(url string) {
	if isMac() {
		exec.Command("open", url).Start()
		return
	}
	exec.Command("xdg-open", url).Start()
}
