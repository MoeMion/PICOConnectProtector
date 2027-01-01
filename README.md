<h1 align="center">PICOConnectProtector</h1>
<p align="center"><strong>保护您的串流隐私</strong></p>
<p align="center"><strong>简体中文</strong> · <a href="./README.en.md">English</a></p>
<p align="center">
  <a href="https://github.com/MoeMion/PICOConnectProtector/releases/latest/download/PICOConnectProtector.exe"><strong>下载 PICOConnectProtector.exe（Windows x64）</strong></a>
  · <a href="https://github.com/MoeMion/PICOConnectProtector/releases/latest">最新版发布说明</a>
</p>

[macOS 实验版的构建与测试说明](macos/README.md)

通过 PICO 互联将主机桌面串流到 [PICO Space Pro](https://www.picoxr.com/cn/products/pico-space-pro) 时，隐私屏会自动遮住您选中的显示器。

![PICO Space Pro 与两台受保护的显示器](docs/space-pro.png)

最后一路桌面串流结束、头显断开或保护期间退出程序时，隐私屏会**先锁定 Windows，再移除遮罩**。

## 使用方法

1. 将 `PICOConnectProtector.exe` 放入可写目录，双击运行。
2. 点击系统托盘中的「PICOConnectProtector」，用每块显示器右侧的开关选择要保护的屏幕。程序会记住您的选择。
3. 在头显中开始桌面串流。使用 PICO 虚拟屏时，在 Windows 显示设置中选择「扩展这些显示器」。

## 检查更新

程序启动时和此后每天自动检查一次 GitHub 正式版。点击左下角的版本号可手动检查。发现更新时，点击「新版本」即可在默认浏览器中打开对应的发布页面。右下角的「GitHub」直达项目主页。

GitHub 接口不可用时，程序会通过 `gh-proxy.com` 和 `gh-proxy.org` 查询版本。

## 串流时唤醒显示器

「串流时唤醒显示器」默认关闭。开启后，串流时会唤醒休眠中的显示器。桌面已解锁时，程序先遮盖选中的屏幕，再唤醒显示器。

断开远程桌面时，如果 PICO 互联正在运行，程序会提前唤醒休眠中的物理屏幕，并检查采集进程。需要恢复时，程序会在空闲时重启 PICO 互联或其串流服务。头显可显示主机的 Windows 登录界面，主机保持锁定。

开启时按 Windows 提示确认授权，当前账户下的程序即可启动和停止 PICO 串流服务。关闭时确认撤销本工具添加的权限。

## 为每块屏幕设置图片

打开「更换图片」菜单，选择「本地图片」「纯黑」「日辉」「月影」或「桌面壁纸」。选择「桌面壁纸」会读取这块显示器当前的壁纸。图片保存在程序目录下的 `images` 文件夹，拉伸铺满对应屏幕。

![PICOConnectProtector 设置窗口](docs/settings.png)

## 暂停与恢复保护

串流时点击「关闭保护」，或同时按住 <kbd>左 Ctrl</kbd> + <kbd>右 Ctrl</kbd> **3 秒**，立即移除所有遮罩。暂停期间结束串流不会锁屏。

点击「开启保护」即可在本次串流中恢复保护。下次串流时自动开启。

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

输出文件为 `bin\PICOConnectProtector.exe`。

---

[MIT 许可证](LICENSE)
