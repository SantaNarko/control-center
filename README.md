<p align="center"><img src="icon.png" width="110" alt="Control Center icon"></p>
<h1 align="center">Control Center</h1>
<p align="center">See and control your home PC from your phone: the radio, the computer, the apps.</p>
<p align="center"><a href="https://github.com/Vakajank-cy/control-center/releases/latest"><b>Download ControlCenter.exe</b></a></p>

---

Control Center is a small program that runs quietly on the home PC (the one that runs the
[10 FM](https://github.com/Vakajank-cy/10fm) radio) and serves a page you can open on your phone or any computer.

## What it shows and does

| | |
|---|---|
| 📻 **Radio** | on air or not, what is playing, listeners, songs today, DJ sets. **Restart radio** (it refuses while the news is being prepared). |
| 🖥️ **Computer** | processor, memory, how long it has been on, battery, every disk with free space. |
| ⚡ **Power** | lock, sleep, restart, shut down (30 seconds to cancel), cancel. |
| 💾 **Backup** | when the last [Keeper](https://github.com/Vakajank-cy/keeper) backup ran and what it copied. |
| 🧩 **Apps** | which of my apps are installed and running, start or close them, and which have a newer version on GitHub. |
| 🔔 **Alerts** | if the radio stops for about a minute it is restarted automatically and your phone gets a notification (ntfy, the same topic as the radio). Also warns when a disk is almost full. |

The page works like an app on the phone: in the browser choose **Add to Home Screen**.

## Install

1. Download `ControlCenter.exe` and put it somewhere it can stay, e.g. `%LOCALAPPDATA%\Programs\ControlCenter`.
2. Run it on the PC. The page opens: choose a password (this can only be done on the PC itself).
3. Windows may ask whether to allow it on the network: choose **Private networks** so your phone can reach it.
4. On the phone open the address shown under **Settings** (same Wi-Fi), or the PC's Tailscale address with port `8650`.

Control Center starts by itself when you sign in to Windows. Settings are in `%APPDATA%\Control Center`.

### Mac and Linux

The same release has `Control-Center-x.y.z-mac-arm64.zip` (Apple chip) / `-mac-x64.zip` (Intel) and, for Linux, an `.AppImage` and `.deb` files (x64, and arm64 for a Raspberry Pi). Run it once: the page opens at `http://localhost:8650`, and from then on it starts by itself when you sign in. It shows the computer's processor, memory, disks and battery, starts and stops your apps, and can lock, sleep, restart or shut down the computer. Restarting Radio Studio is only on Windows, because the radio runs there.

## Security

- Every page and action needs the password; it is stored only as a PBKDF2-SHA256 hash.
- After 8 wrong passwords, signing in is blocked for 15 minutes.
- Actions need a special header and a SameSite cookie, so other websites cannot trigger them.
- The first password can only be set on the PC itself.
- It listens on your home network on port 8650. Do not forward that port on your router; use Tailscale to reach it from outside.

## Build

```bash
go test ./...
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w" -o ControlCenter.exe .
```

Go 1.24 and `golang.org/x/sys` (BSD). No other libraries.

## License

[MIT](LICENSE) © 2026 Vakaris Jonas Jankauskas
