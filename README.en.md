<h1 align="center">PICOConnectProtector</h1>
<p align="center"><strong>Keep your desktop private while you stream</strong></p>
<p align="center"><a href="./README.md">简体中文</a> · <strong>English</strong></p>
<p align="center">
  <a href="https://github.com/MoeMion/PICOConnectProtector/releases/latest/download/PICOConnectProtector.exe"><strong>Download PICOConnectProtector.exe (Windows x64)</strong></a>
  · <a href="https://github.com/MoeMion/PICOConnectProtector/releases/latest">Latest release notes</a>
</p>

When you stream your desktop from the host PC to [PICO Space Pro](https://www.picoxr.com/cn/products/pico-space-pro) through PICO Connect, the app automatically covers the monitors you select.

![PICO Space Pro with two protected monitors](docs/space-pro.png)

The app **locks Windows before removing the covers** when the last desktop stream ends, the headset disconnects, or you quit the app while protection is active.

## Getting started

1. Place `PICOConnectProtector.exe` in a writable folder and double-click it.
2. Click **PICOConnectProtector** in the system tray. Use the switch next to each monitor to choose which screens to protect. The app remembers your choices.
3. Start desktop streaming from your headset. For a PICO virtual display, select **Extend these displays** in Windows display settings.

## Wake displays when streaming starts

**串流时唤醒显示器** (wake displays when streaming starts) is on by default. You can turn it off in Settings. The app checks the power state of the host PC’s physical displays. When the desktop is unlocked, it covers the selected monitors before waking the displays. When Windows is locked, it can wake the displays as PICO Connect prepares to capture the desktop.

If the headset cannot find the physical monitors after Remote Desktop disconnects, check the session ID of `PICO Connect.Remote Control.exe` in Task Manager’s **Details** tab. This capture process needs to run in the physical console session.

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
