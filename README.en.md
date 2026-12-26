<h1 align="center">PICO Connect Protector</h1>
<p align="center"><strong>Keep your desktop private while you stream</strong></p>
<p align="center"><a href="./README.md">简体中文</a> · <strong>English</strong></p>

When you stream your desktop to [PICO Space Pro](https://www.picoxr.com/cn/products/pico-space-pro) through PICO Connect, the app automatically covers your laptop screen and external monitors.

![PICO Space Pro with two protected monitors](docs/space-pro.png)

The app **locks Windows before removing the covers** when the last desktop stream ends, the headset disconnects, or you quit the app while protection is active.

## Getting started

1. Place `PICOScreenProtector.exe` in a writable folder and double-click it.
2. Click **PICO互联隐私屏** in the system tray to set cover images, change the emergency shortcut, or enable launch at sign-in.
3. Start desktop streaming from your headset. For a PICO virtual display, select **Extend these displays** in Windows display settings.

## Choose an image for each monitor

Under **物理屏遮罩** (monitor covers), find a display and click **选择图片** (choose image). The app saves a copy in the `images` folder beside the executable and stretches the image to fill that screen. Monitors without an image display solid black.

![PICO Connect Protector settings](docs/settings.png)

## Emergency recovery

Hold <kbd>Left Ctrl</kbd> + <kbd>Right Ctrl</kbd> together for **3 seconds** to uncover all physical displays and disable automatic locking for this session. Protection resumes with the next stream.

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

The build produces `bin\PICOScreenProtector.exe`.

---

[MIT License](LICENSE)
