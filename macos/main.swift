import SwiftUI

// Worker mode runs without creating the SwiftUI app or accessing the stream log.
let arguments = CommandLine.arguments
if arguments.count > 2 && ["--preview", "--cover"].contains(arguments[1]) {
    signal(SIGPIPE, SIG_IGN)
    exit(DisplayWorker.run(ids: Set(arguments.dropFirst(2)), preview: arguments[1] == "--preview"))
}

struct SettingsView: View {
    @ObservedObject var app: Protector

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            HStack(spacing: 12) {
                Image(systemName: app.covered ? "eye.slash.fill" : "display")
                    .font(.system(size: 25)).foregroundStyle(.tint)
                    .frame(width: 46, height: 46)
                    .background(.tint.opacity(0.10), in: RoundedRectangle(cornerRadius: 12))
                VStack(alignment: .leading, spacing: 4) {
                    Text("PICO 串流隐私屏").font(.title2.bold())
                    Text(app.title).foregroundStyle(.secondary)
                }
                Spacer()
                if app.busy {
                    Button("立即恢复") { app.restoreNow() }.buttonStyle(.borderedProminent)
                } else if app.session.paused {
                    Button("恢复保护") { app.resume() }.buttonStyle(.borderedProminent)
                }
            }
            VStack(alignment: .leading, spacing: 10) {
                Text("要遮黑的 Mac 显示器").font(.headline)
                if app.displays.isEmpty {
                    Text("未找到可单独控制的屏幕。请检查显示器镜像设置。")
                }
                ForEach(app.displays) { display in
                    HStack {
                        Image(systemName: display.builtIn ? "laptopcomputer" : "display")
                            .frame(width: 22).foregroundStyle(.secondary)
                        Text(display.name)
                        Spacer()
                        Toggle(display.name, isOn: Binding(
                            get: { app.selected.contains(display.id) },
                            set: { app.select(display.id, $0) }
                        )).labelsHidden().toggleStyle(.switch).disabled(app.enabled || app.busy)
                    }
                }
                Divider()
                Text("已排除 PICO 虚拟屏和镜像屏。关闭自动保护后可更改选择。")
                    .foregroundStyle(.secondary).font(.callout)
            }.padding(16).background(.background, in: RoundedRectangle(cornerRadius: 12))
            VStack(alignment: .leading, spacing: 10) {
                Toggle("桌面串流时自动遮黑所选屏幕", isOn: Binding(
                    get: { app.enabled }, set: { if $0 { app.confirm = true } else { app.setEnabled(false) } }
                )).disabled(!app.canTest && !app.enabled)
                Toggle("保护期间断开串流或退出时，先锁定 Mac", isOn: Binding(
                    get: { app.lockOnEnd }, set: app.setLock
                )).disabled(app.busy)
                Text("连续 5 秒未收到桌面统计会判断为断开。锁屏使用系统快捷键，需要辅助功能权限。")
                    .font(.callout).foregroundStyle(.secondary)
                if !app.error.isEmpty {
                    Label(app.error, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
                }
            }
            Divider()
            HStack {
                Button("测试 3 秒") { app.test() }.disabled(!app.canTest)
                Spacer()
                Text("紧急恢复").foregroundStyle(.secondary)
                Text("⌃ ⌥ ⌘ P").font(.body.monospaced().bold())
                    .padding(.horizontal, 9).padding(.vertical, 5)
                    .background(.quaternary, in: RoundedRectangle(cornerRadius: 6))
            }
            Text("先测试实体屏是否变黑、头显画面是否正常。不同设备的色彩输出可能不同，切勿仅凭应用状态判断隐私已受保护。")
                .font(.callout).foregroundStyle(.secondary)
        }
        .padding(22).frame(width: 475).fixedSize(horizontal: false, vertical: true)
        .alert("已确认 3 秒测试效果？", isPresented: $app.confirm) {
            Button("取消", role: .cancel) {}
            Button("确认开启") { app.setEnabled(true) }
        } message: {
            Text("若已在串流，所选屏幕将立即变黑。请确认头显画面正常，并记住 ⌃⌥⌘P 随时恢复。")
        }
    }
}

struct ProtectorApp: App {
    @NSApplicationDelegateAdaptor(Protector.self) var app
    @Environment(\.openWindow) var openWindow

    var body: some Scene {
        Window("PICOConnectProtector", id: "settings") {
            SettingsView(app: app)
        }.windowResizability(.contentSize)
        MenuBarExtra {
            Text(app.title)
            Button("打开串流隐私屏") {
                NSApp.activate(ignoringOtherApps: true)
                openWindow(id: "settings")
            }
            if app.busy {
                Button("立即恢复显示  ⌃⌥⌘P") { app.restoreNow() }
            } else if app.session.paused {
                Button("恢复本次保护") { app.resume() }
            }
            Divider()
            Button("退出 PICOConnectProtector") { NSApp.terminate(nil) }.keyboardShortcut("q")
        } label: {
            Image(systemName: app.covered ? "eye.slash.fill" : "eye.slash")
        }
    }
}

ProtectorApp.main()
