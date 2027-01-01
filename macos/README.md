# PICOConnectProtector for macOS

独立的 SwiftUI 菜单栏应用，面向 macOS 14 及以上版本。当前为实验版，界面使用简体中文。与 Windows 版分别构建，无需 Go、WebView2、头显应用或 USB 调试。

## 构建和试用

安装 Xcode 命令行工具后，在仓库根目录执行以下命令。构建脚本使用系统自带工具生成当前架构的本地签名应用。

```sh
./macos/build.sh test
./macos/build.sh
open bin/PICOConnectProtector.app
```

1. 在 Mac 上启动 PICO 互联，连接头显并开始桌面串流。首次打开时，自动保护与断开锁屏都关闭。内建屏默认选中，选择会按显示器 UUID 保存。程序排除镜像屏和名称以 PICO Streaming Display 开头的屏幕。请自行核对其他虚拟显示器。
2. **使用无敏感内容的桌面，点击「测试 3 秒」。** 确认旁人看不到实体屏内容、头显画面正常，且测试结束后颜色恢复。测试不会触发锁屏。若实体屏未变黑或头显也变黑，请保持自动保护关闭。系统报告写入成功也不能证明物理输出已变黑。更换显示器、系统、显示模式或色彩配置后请重新测试。
3. 确认测试效果后再开启自动保护。若已在串流，设置会立即生效。关闭设置窗口后可从菜单栏的眼睛图标重新打开。
4. 按 **Control + Option + Command + P** 恢复显示并暂停本次保护。可在菜单栏恢复保护，下次串流将再次启用。需要修改显示器时请先关闭自动保护。
5. 可选的断开锁屏使用系统的 Control + Command + Q 快捷键，需要允许辅助功能访问。保护期间串流结束或退出时，应用先请求锁屏，收到系统锁屏通知后再恢复显示。未收到通知时请手动锁屏或用紧急快捷键恢复。暂停保护和测试期间不会请求锁屏。

## 检测与边界

- 适配 PICO 互联 20.6.7 的 Mac SDK 日志格式。每半秒读取一次 `~/Library/Application Support/PICO Connect TMP/logs/pico_connect_sdk.log` 的末尾，最多 128 KiB。根据最新的非空桌面视频统计判断串流状态。首次检测前有延迟，连续 5 秒缺少新统计就判定为结束。日志关闭、格式变化或统计中断可能导致漏检或提前恢复、锁屏。应用不保存或上传日志。
- 使用 [Core Graphics 颜色表](https://developer.apple.com/documentation/coregraphics/cgsetdisplaytransferbytable(_:_:_:_:_:)) 控制各屏输出。显示器、HDR 和其他校色软件可能影响结果。黑色输出不能代替系统锁屏，也不阻止录屏、远程访问或本机输入。应用没有自定义图片、更新检查或 Windows 串流服务管理功能。
- 独立子进程在改动前保存各屏颜色表，正常停止、父进程退出或连续 4 秒没有心跳时尝试写回。热插拔、子进程被强制终止或硬件拒绝写入时，恢复可能失败。必要时重新连接显示器或重新登录。
- `./macos/build.sh test --check` 额外执行本机只读检查，输出串流路数与候选屏颜色表信息。普通测试仅用合成日志和模拟颜色表，不会遮屏或锁屏。

## English

This experimental, standalone macOS 14+ menu bar app has a Simplified Chinese UI. Run the commands above with Xcode Command Line Tools installed. The locally signed build targets the current architecture. No headset app or USB debugging is needed.

Choose a physical display and press **测试 3 秒** on a non-sensitive desktop. Verify that the monitor goes black, the headset stays usable and colors return after three seconds. Only then enable automatic protection. Gamma readback alone cannot verify physical privacy. Use **Control + Option + Command + P** to restore and pause. Optional lock on end uses Control + Command + Q and requires Accessibility access.

The app looks for desktop statistics in the local PICO Connect 20.6.7 SDK log. A five-second gap counts as stream end, so missing statistics may trigger an early restore or lock. Display hardware and HDR modes may ignore gamma changes. The worker attempts to restore saved tables on parent exit or heartbeat loss. This does not block physical input or screen recording. The Windows wallpaper, updater and service controls are outside the scope of this port.
