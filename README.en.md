<h1 align="center">PICOConnectProtector</h1>
<p align="center"><strong>Keep your desktop private while you stream</strong></p>
<p align="center"><a href="./README.md">简体中文</a> · <strong>English</strong></p>
<p align="center">
  <a href="https://github.com/MoeMion/PICOConnectProtector/releases/latest/download/PICOConnectProtector.exe"><strong>Download PICOConnectProtector.exe (Windows x64)</strong></a>
  · <a href="https://github.com/MoeMion/PICOConnectProtector/releases/latest">Latest release notes</a>
</p>

[Build and test the experimental macOS app](macos/README.md#english)

When you stream your desktop from the host PC to [PICO Space Pro](https://www.picoxr.com/cn/products/pico-space-pro) through PICO Connect, the app automatically covers the monitors you select.

![PICO Space Pro with two protected monitors](docs/space-pro.png)

The app **locks Windows before removing the covers** when the last desktop stream ends, the headset disconnects, or you quit the app while protection is active.

## Getting started

1. Place `PICOConnectProtector.exe` in a writable folder and double-click it.
2. Click **PICOConnectProtector** in the system tray. Use the switch next to each monitor to choose which screens to protect. The app remembers your choices.
3. Start desktop streaming from your headset. For a PICO virtual display, select **Extend these displays** in Windows display settings.

## Check for updates

The app checks for the latest stable GitHub release at startup and once a day. Click the version number at the bottom left to check manually. When an update is available, click **新版本** (new version) to open its release page in your default browser. **GitHub** at the bottom right opens the project repository.

If the GitHub API is unavailable, the app checks the release through `gh-proxy.com` and `gh-proxy.org`.

## Wake displays when streaming starts

**串流时唤醒显示器** (wake displays when streaming starts) is off by default. Turn it on to wake sleeping monitors when streaming starts. If the desktop is unlocked, the app covers the selected monitors before waking them.

If PICO Connect is running when Remote Desktop disconnects, the app wakes sleeping monitors and checks the capture process. If needed, it restarts the idle PICO Connect client or its streaming service. The headset can display the Windows sign-in screen while the PC stays locked.

Approve the Windows prompt when you enable this setting. Programs running under your account can then start and stop the PICO streaming service. Turn the setting off and confirm the prompt to revoke the permissions this tool added.

## Choose an image for each monitor

Open **更换图片** (change image) and choose **本地图片** (local image), **纯黑** (black), **日辉** (Sunlight), **月影** (Moonlight), or **桌面壁纸** (the monitor’s current Windows wallpaper). The app saves a copy in the `images` folder beside the executable and stretches the image to fill that screen.

![PICOConnectProtector settings](docs/settings.png)

## Pause and resume protection

Click **关闭保护** (pause protection) or hold <kbd>Left Ctrl</kbd> + <kbd>Right Ctrl</kbd> together for **3 seconds** to uncover all monitors. Ending a stream while protection is paused leaves Windows unlocked.

Click **开启保护** (resume protection) to restore the covers during the same stream. Protection starts automatically with the next stream.

Click **修改** (change) beside **急救恢复** (emergency recovery) to choose a different pair of keys.

## System requirements

- Windows 10 x64 version 2004 (build 19041) or later, or Windows 11 x64
- PICO Connect 20.6.7
- [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)

## Build from source

Install Git and Go 1.26, then run these commands in PowerShell.

```powershell
git clone https://github.com/MoeMion/PICOConnectProtector.git
Set-Location PICOConnectProtector
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
wails3 build
```

The build produces `bin\PICOConnectProtector.exe`.

---

[MIT License](LICENSE)
