<h1 align="center">PICO互联隐私屏</h1>
<p align="center"><strong>保护您的串流隐私</strong></p>
<p align="center"><strong>简体中文</strong> · <a href="./README.en.md">English</a></p>

您在头显里读邮件、改文档。身旁的人望向桌上的两台显示器，一台映着落日，另一台是月光下的山谷。

这是为 [PICO Space Pro](https://www.picoxr.com/cn/products/pico-space-pro) 桌面串流设计的 Windows 小工具。通过 PICO 互联打开电脑桌面时，它会自动遮住笔记本内屏和外接显示器。您照常使用键盘和鼠标，窗口也留在熟悉的位置。

![PICO Space Pro 头显与两台显示器，屏幕中的桌面经过高斯模糊，中央各有一把锁](docs/space-pro.png)

<p align="center"><sub>图中的锁和高斯模糊用来示意隐私保护。实际遮罩默认为纯黑，也可以换成您自己的图片。</sub></p>

## 戴上头显，照常工作

连接头显后，您还可以在电脑上整理窗口。**开始桌面串流时，隐私屏才会自动开启。** 无需手动关闭显示器，也不用额外创建虚拟屏。几块屏幕一起串流，关掉其中一路，其余桌面仍受保护。

准备离开时，结束全部桌面串流或断开头显即可。隐私屏会**先锁定 Windows，确认锁屏后再撤下遮罩**。电脑屏幕恢复显示时，您看到的是 Windows 锁屏界面。

## 给每块屏幕挑一幅风景

![软件主界面模拟图。两块显示器分别选用落日和月夜图片，下方可修改急救键和开机自启设置](docs/settings.png)

在「物理屏遮罩」里找到对应的显示器，点击「选择图片」。您可以像图中这样搭配两幅风景，也可以让笔记本内屏保持纯黑，只给外接屏换一张图。

图片会完整拉伸铺满屏幕。选一张和屏幕宽高比相同的图片，风景就不会变形。保存后，程序会留一份副本，原图可以移走。

## 想回到电脑前继续用？

默认同时按住 <kbd>左 Ctrl</kbd> + <kbd>右 Ctrl</kbd> **3 秒**，所有物理屏都会恢复显示，**不会锁屏**。中途松开任意一个键就能取消。

急救恢复后，**本次串流的剩余时间里，桌面会一直可见**，结束时也不会自动锁屏。下次开始串流，隐私屏会重新开启。

键盘没有右 Ctrl？点击「急救恢复」旁的「修改」，选两个顺手的键，保存后立即生效。前台应用也会收到按键，请避开常用操作和系统快捷键。

## 运行环境

| 项目 | 版本 |
| --- | --- |
| 操作系统 | Windows 10 x64 版本 2004（内部版本 19041）及以上，或 Windows 11 x64 |
| 串流客户端 | PICO 互联 **20.6.7** |
| 设置界面 | [Microsoft Edge WebView2 运行时](https://developer.microsoft.com/microsoft-edge/webview2/) |

[Wails 3 的最低要求](https://github.com/wailsapp/wails/issues/3759#issuecomment-4581401648)是 Windows 10 版本 1909。隐私屏还需要 Windows 在采集桌面时排除遮罩，这项[系统功能](https://learn.microsoft.com/zh-cn/windows/win32/api/winuser/nf-winuser-setwindowdisplayaffinity)从 Windows 10 版本 2004 开始提供。

## 第一次使用

如果您下载的是源码，请先按下方的[构建步骤](#从源码构建)生成程序。

1. **启动程序。** 把 `PICOScreenProtector.exe` 放在可写入的文件夹里，双击运行。程序会自动查找 PICO 互联和串流日志，无需填写路径。
2. **打开托盘设置。** 点击任务栏通知区域的「PICO互联隐私屏」图标，确认显示器列表和急救组合键。想让它随登录自动运行，可以打开「开机自启」。
3. **试一次串流。** 先打开一个空白文档，再从头显开始桌面串流。确认头显里能看到文档，桌上的每块屏幕都已遮住，再打开私人内容。

关闭设置窗口后，隐私屏会留在托盘里。右键点击托盘图标可完全退出。**保护期间退出程序也会锁屏。**

## 您可能想知道

<details>
<summary>有一块显示器还露着桌面，怎么处理？</summary>

如果 PICO 虚拟屏和这块显示器正在复制同一桌面，工具会保留该画面并提示异常。请在 Windows 显示设置里选择「扩展这些显示器」。两块物理屏互相复制时，共用一张遮罩图片。

</details>

<details>
<summary>头显里也看到了遮罩，怎么恢复？</summary>

先用急救组合键恢复画面。工具会请求 Windows 在采集时排除遮罩，实际效果取决于采集方式。遮罩覆盖普通桌面，鼠标仍能操作下方窗口。系统安全桌面、独占全屏应用或其他置顶窗口可能出现在遮罩上方。

</details>

<details>
<summary>后台运行时，工具会一直读日志吗？</summary>

PICO 互联未运行时，工具等待窗口创建通知。找到串流日志后，每半秒检查一次文件大小，平时只读取新增内容。急救组合键仅在保护期间监听，按下和松开都由 Windows 通知。

其他版本的 PICO 互联可能采用不同的日志格式。客户端仍在运行但连续 10 秒没有更新串流统计时，程序会提示异常并保留遮罩。需要查看物理屏时，可以使用急救组合键。

</details>

<details>
<summary>换个文件夹，图片和快捷键能一起带走吗？</summary>

可以。把程序、存放图片的 `images` 文件夹和保存组合键的 `rescue.json` 一起移动即可。若已开启「开机自启」，请在移动前关闭，移动后重新开启。

</details>

## 从源码构建

在 Windows x64 上安装 Git 和 Go 1.26，按 [Wails 3 安装指南](https://wails.io/quick-start/installation/)将 Go 安装命令行工具的目录加入 `PATH`。在 PowerShell 中运行以下命令。

```powershell
git clone https://github.com/MoeMion/PICOConnectProtector.git
Set-Location PICOConnectProtector
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
wails3 build
```

程序生成在 `bin\PICOScreenProtector.exe`，已包含设置界面和图标。要运行测试，请在可访问显示器的 Windows 桌面会话中执行 `go test ./...`。

---

[MIT 许可证](LICENSE) · [PICO Space Pro 产品介绍](https://www.picoxr.com/cn/products/pico-space-pro)
