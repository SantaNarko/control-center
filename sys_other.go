//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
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

func listDrives() []Drive {
	var s syscall.Statfs_t
	if syscall.Statfs("/", &s) != nil {
		return nil
	}
	return []Drive{{Root: "/", Label: "root", Kind: "fixed", Total: s.Blocks * uint64(s.Bsize), Free: s.Bavail * uint64(s.Bsize)}}
}
func cpuPercent(d time.Duration) float64 { time.Sleep(d); return 12.5 }
func pcInfo(cpu float64) map[string]any {
	n, _ := os.Hostname()
	return map[string]any{"name": n, "os": "Linux (test)", "cpu": cpu, "memUsed": 3 << 30, "memTotal": 8 << 30, "uptime": 7265}
}
func runningProcesses() map[string]bool            { return map[string]bool{"radio studio.exe": true} }
func processRunning(exe string) bool               { return runningProcesses()[lower(exe)] }
func killProcess(exe string) error                 { return nil }
func startDetached(p, d string, a ...string) error { return exec.Command("true").Run() }
func restartRadioProcess() error                   { return nil }
func power(action string) error {
	if action == "" {
		return errors.New("unknown action")
	}
	return nil
}
func installedVersions() map[string]string { return map[string]string{"bridge": "1.2.0"} }
func runAtLogin()                          {}
func openBrowser(string)                   {}
