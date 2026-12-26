<h1 align="center">PICO互联隐私屏</h1>
<p align="center"><strong>保护您的串流隐私</strong></p>
<p align="center"><strong>简体中文</strong> · <a href="./README.en.md">English</a></p>

通过 PICO 互联将桌面串流到 [PICO Space Pro](https://www.picoxr.com/cn/products/pico-space-pro) 时，隐私屏自动遮住笔记本内屏和外接显示器。

![PICO Space Pro 与两台受保护的显示器](docs/space-pro.png)

最后一路桌面串流结束、头显断开或保护期间退出程序时，隐私屏会**先锁定 Windows，再移除遮罩**。

## 使用方法

1. 将 `PICOScreenProtector.exe` 放入可写目录，双击运行。
2. 点击系统托盘中的「PICO互联隐私屏」图标，设置遮罩图片、急救键和开机自启。
3. 在头显中开始桌面串流。使用 PICO 虚拟屏时，在 Windows 显示设置中选择「扩展这些显示器」。

## 为每块屏幕设置图片

在「物理屏遮罩」中找到显示器，点击「选择图片」。图片会保存到程序目录下的 `images` 文件夹，并拉伸铺满对应屏幕。未设置图片的屏幕显示纯黑。

![PICO互联隐私屏设置窗口](docs/settings.png)

## 急救恢复

同时按住 <kbd>左 Ctrl</kbd> + <kbd>右 Ctrl</kbd> **3 秒**，立即移除所有遮罩，取消本次串流结束时的自动锁屏。下次串流时自动恢复保护。

点击「急救恢复」旁的「修改」，可自定义两个按键。

## 运行环境

- Windows 10 x64 版本 2004（19041）及以上，或 Windows 11 x64
- PICO 互联 20.6.7
- [Microsoft Edge WebView2 运行时](https://developer.microsoft.com/microsoft-edge/webview2/)

## 从源码构建

安装 Git 和 Go 1.26 后，在 PowerShell 中运行以下命令。

```powershell
git clone https://github.com/MoeMion/PICOConnectProtector.git
Set-Location PICOConnectProtector
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
wails3 build
```

输出文件为 `bin\PICOScreenProtector.exe`。

---

[MIT 许可证](LICENSE)
