<h1 align="center">PICO Connect Protector</h1>
<p align="center"><strong>Keep your desktop private while you stream</strong></p>
<p align="center"><a href="./README.md">简体中文</a> · <strong>English</strong></p>

Inside your headset, you’re catching up on email and editing a document. Anyone walking past your desk sees a sunset on one monitor and a moonlit valley on the other.

PICO Connect Protector is a Windows tray app for [PICO Space Pro](https://www.picoxr.com/cn/products/pico-space-pro). It covers your laptop screen and external monitors when you start streaming your desktop through PICO Connect. Your monitors stay connected, your windows stay in place, and you can keep using your keyboard and mouse.

![PICO Space Pro headset with two monitors showing blurred desktops and lock icons](docs/space-pro.png)

<p align="center"><sub>The blur and locks illustrate privacy mode. The actual covers are solid black by default, or you can choose your own images.</sub></p>

## Put on your headset and get to work

You can connect your headset and still arrange windows at your desk. **The covers appear when desktop streaming starts.** You don’t need to create a virtual display. If you stream several desktops, closing one stream leaves the covers in place.

When you end the last desktop stream or disconnect your headset, the app **locks Windows and waits for confirmation before removing the covers**. Your monitors then show the Windows lock screen.

## Pick a view for each monitor

![Settings preview with different images for two monitors, a customizable emergency shortcut, and a startup toggle](docs/settings.png)

The settings window is in Simplified Chinese. Under **物理屏遮罩** (monitor covers), find a display and click **选择图片** (choose image). Give each screen its own picture or leave any of them black.

The app stretches the entire picture to fill the screen. For the best fit, pick an image with the same aspect ratio as your display. The app saves a local copy, so you can move the original.

## Need your screens back?

Hold <kbd>Left Ctrl</kbd> + <kbd>Right Ctrl</kbd> together for **3 seconds** to uncover all monitors **without locking Windows**. Release either key early to cancel.

**Your desktop stays visible for the rest of this streaming session.** Windows won’t lock automatically when the session ends. Protection resumes the next time you start streaming.

No right Ctrl key? Click **修改** (change) beside **急救恢复** (emergency recovery) and save a different pair of keys. The foreground app also receives those keystrokes, so avoid combinations you use for other shortcuts.

## System requirements

| Component | Version |
| --- | --- |
| Operating system | Windows 10 x64 version 2004 (build 19041) or later, or Windows 11 x64 |
| Streaming client | PICO Connect **20.6.7** |
| Settings window | [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) |

[Wails 3 requires Windows 10 version 1909 or later](https://github.com/wailsapp/wails/issues/3759#issuecomment-4581401648). This app also uses a [Windows capture exclusion feature](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setwindowdisplayaffinity) introduced in Windows 10 version 2004 to keep the covers out of the stream.

## First run

If you downloaded the source code, [build the app](#build-from-source) first.

1. **Launch the app.** Place `PICOScreenProtector.exe` in a folder you can write to and double-click it. The app locates PICO Connect and its streaming logs automatically.
2. **Open settings.** Click **PICO互联隐私屏** in the Windows notification area. Check the monitor list and emergency shortcut. Enable **开机自启** to start the app at sign-in.
3. **Try a blank document.** Start desktop streaming from your headset. Before opening private content, check that the document is visible in the headset and covered on every physical screen.

Closing settings leaves the app running in the tray. Right-click the tray icon to quit. **Quitting while the covers are active also locks Windows.**

## Common questions

<details>
<summary>Why is one monitor still showing my desktop?</summary>

If a physical monitor mirrors a PICO virtual display, the app leaves that desktop visible and shows a warning. Choose **Extend these displays** in Windows display settings. Two physical monitors that mirror each other share one cover image.

</details>

<details>
<summary>What if I see the cover inside my headset?</summary>

Use the emergency shortcut to restore your view. The app asks Windows to exclude the covers from capture, but the result depends on the capture method. The covers let mouse input reach the windows underneath. The Windows secure desktop, exclusive full-screen apps, or other always-on-top windows can appear above them.

</details>

<details>
<summary>Does the app keep reading logs in the background?</summary>

While PICO Connect is closed, the app waits for a window creation event. Once it finds the streaming log, it checks the file size every half second and normally reads only new content. The emergency shortcut uses Windows keyboard events only while the covers are active.

Other PICO Connect versions may change the log format. If the client is still running but streaming statistics stop updating for 10 seconds, the app warns you and keeps the covers in place. Use the emergency shortcut if you need your monitors back.

</details>

<details>
<summary>Can I move my pictures and shortcut to another folder?</summary>

Move the executable, the `images` folder, and `rescue.json` together. If you enabled launch at sign-in, turn it off before moving the app and enable it again afterward.

</details>

## Build from source

Install Git and Go 1.26 on Windows x64. Follow the [Wails 3 installation guide](https://wails.io/quick-start/installation/) to add the directory where Go installs executables to your `PATH`. Run these commands in PowerShell.

```powershell
git clone https://github.com/MoeMion/PICOConnectProtector.git
Set-Location PICOConnectProtector
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
wails3 build
```

The output is `bin\PICOScreenProtector.exe`, with the settings page and icon embedded. To run the tests, use `go test ./...` in a Windows desktop session with access to the displays.

---

[MIT License](LICENSE) · [PICO Space Pro](https://www.picoxr.com/cn/products/pico-space-pro)
