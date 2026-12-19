package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	user32           = windows.NewLazySystemDLL("user32.dll")
	powrprof         = windows.NewLazySystemDLL("powrprof.dll")
	pGetSystemTimes  = kernel32.NewProc("GetSystemTimes")
	pGlobalMemStatus = kernel32.NewProc("GlobalMemoryStatusEx")
	pGetTickCount64  = kernel32.NewProc("GetTickCount64")
	pLockWorkStation = user32.NewProc("LockWorkStation")
	pSetSuspendState = powrprof.NewProc("SetSuspendState")
)

type Drive struct {
	Root  string `json:"root"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
}

func listDrives() []Drive {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out []Drive
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := fmt.Sprintf("%c:\\", 'A'+i)
		rp, _ := windows.UTF16PtrFromString(root)
		kind := map[uint32]string{windows.DRIVE_FIXED: "fixed", windows.DRIVE_REMOVABLE: "usb", windows.DRIVE_REMOTE: "network"}[windows.GetDriveType(rp)]
		if kind == "" {
			continue
		}
		var free, total, all uint64
		if windows.GetDiskFreeSpaceEx(rp, &free, &total, &all) != nil {
			continue
		}
		label := make([]uint16, 261)
		windows.GetVolumeInformation(rp, &label[0], uint32(len(label)), nil, nil, nil, nil, 0)
		out = append(out, Drive{Root: root, Label: windows.UTF16ToString(label), Kind: kind, Total: total, Free: free})
	}
	return out
}

type fileTime struct{ Low, High uint32 }

func (f fileTime) u() uint64 { return uint64(f.High)<<32 | uint64(f.Low) }

func cpuPercent(d time.Duration) float64 {
	var i1, k1, u1, i2, k2, u2 fileTime
	pGetSystemTimes.Call(uintptr(unsafe.Pointer(&i1)), uintptr(unsafe.Pointer(&k1)), uintptr(unsafe.Pointer(&u1)))
	time.Sleep(d)
	pGetSystemTimes.Call(uintptr(unsafe.Pointer(&i2)), uintptr(unsafe.Pointer(&k2)), uintptr(unsafe.Pointer(&u2)))
	idle := float64(i2.u() - i1.u())
	total := float64((k2.u() - k1.u()) + (u2.u() - u1.u())) // kernel time includes idle time
	if total <= 0 {
		return 0
	}
	return (1 - idle/total) * 100
}

type memStatus struct {
	Length, MemoryLoad                               uint32
	TotalPhys, AvailPhys, TotalPage, AvailPage       uint64
	TotalVirtual, AvailVirtual, AvailExtendedVirtual uint64
}

func pcInfo(cpu float64) map[string]any {
	m := memStatus{}
	m.Length = uint32(unsafe.Sizeof(m))
	pGlobalMemStatus.Call(uintptr(unsafe.Pointer(&m)))
	up, _, _ := pGetTickCount64.Call()
	name, _ := os.Hostname()
	ver := ""
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE); err == nil {
		p, _, _ := k.GetStringValue("ProductName")
		d, _, _ := k.GetStringValue("DisplayVersion")
		b, _, _ := k.GetStringValue("CurrentBuildNumber")
		if b >= "22000" {
			p = strings.Replace(p, "Windows 10", "Windows 11", 1)
		}
		ver = strings.TrimSpace(p + " " + d)
		k.Close()
	}
	return map[string]any{"name": name, "os": ver, "cpu": cpu, "memUsed": m.TotalPhys - m.AvailPhys, "memTotal": m.TotalPhys,
		"uptime": int64(up) / 1000, "battery": battery()}
}

type powerStatus struct {
	ACLine, BatteryFlag, BatteryLife, SystemStatus uint8
	LifeTime, FullLifeTime                         uint32
}

func battery() map[string]any {
	var ps powerStatus
	if r, _, _ := kernel32.NewProc("GetSystemPowerStatus").Call(uintptr(unsafe.Pointer(&ps))); r == 0 || ps.BatteryFlag == 128 || ps.BatteryLife == 255 {
		return nil
	}
	return map[string]any{"percent": ps.BatteryLife, "plugged": ps.ACLine == 1}
}

func runningProcesses() map[string]bool {
	out := map[string]bool{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out[lower(windows.UTF16ToString(e.ExeFile[:]))] = true
	}
	return out
}

func processRunning(exe string) bool { return runningProcesses()[lower(exe)] }

func hidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

func killProcess(exe string) error {
	if !processRunning(exe) {
		return nil
	}
	return hidden("taskkill.exe", "/IM", exe, "/T", "/F").Run()
}

func startDetached(path, dir string, args ...string) error {
	c := exec.Command(path, args...)
	c.Dir = dir
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	if err := c.Start(); err != nil {
		return err
	}
	c.Process.Release()
	return nil
}

func restartRadioProcess() error {
	a, _ := findApp("radio")
	p := a.path()
	if p == "" {
		return errors.New("Radio Studio not found")
	}
	hidden("taskkill.exe", "/IM", "Radio Studio.exe", "/T", "/F").Run()
	time.Sleep(3 * time.Second)
	return startDetached(p, filepath.Dir(p), "--hidden")
}

func power(action string) error {
	switch action {
	case "restart":
		return hidden("shutdown.exe", "/r", "/t", "30", "/c", "Control Center: restarting in 30 seconds").Run()
	case "shutdown":
		return hidden("shutdown.exe", "/s", "/t", "30", "/c", "Control Center: shutting down in 30 seconds").Run()
	case "cancel":
		return hidden("shutdown.exe", "/a").Run()
	case "lock":
		r, _, err := pLockWorkStation.Call()
		if r == 0 {
			return err
		}
		return nil
	case "sleep":
		go func() { time.Sleep(2 * time.Second); pSetSuspendState.Call(0, 0, 0) }()
		return nil
	}
	return errors.New("unknown action")
}

// installedVersions: "Apps & features" names -> versions ("Bridge 1.2.1" -> "1.2.1")
func installedVersions() map[string]string {
	out := map[string]string{}
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			sk, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Uninstall\`+n, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			dn, _, _ := sk.GetStringValue("DisplayName")
			dv, _, _ := sk.GetStringValue("DisplayVersion")
			sk.Close()
			if dn == "" || dv == "" {
				continue
			}
			base := strings.TrimSpace(strings.TrimSuffix(dn, " "+dv))
			out[lower(base)] = dv
		}
	}
	return out
}

// runAtLogin makes Windows start Control Center (quietly) when you sign in.
func runAtLogin() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return
	}
	k.SetStringValue("Control Center", `"`+exe+`" --hidden`)
	k.Close()
}

func openBrowser(url string) { hidden("rundll32.exe", "url.dll,FileProtocolHandler", url).Start() }

// otherPath is only used on a Mac or Linux computer
func otherPath(a AppDef) string { return "" }
