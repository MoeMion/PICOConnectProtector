import AppKit
import Carbon.HIToolbox
import SwiftUI

private let rescue = Notification.Name("PICOConnectProtector.restore")
private let locked = Notification.Name("com.apple.screenIsLocked")
private let unlocked = Notification.Name("com.apple.screenIsUnlocked")

@MainActor
final class Protector: NSObject, ObservableObject, NSApplicationDelegate {
    @Published private(set) var displays = [Monitor]()
    @Published private(set) var selected = Set<String>()
    @Published private(set) var session = Session()
    @Published private(set) var enabled = false
    @Published private(set) var lockOnEnd = false
    @Published private(set) var logAvailable = false
    @Published private(set) var preview = false
    @Published private(set) var covered = false
    @Published private(set) var waitingForLock = false
    @Published private(set) var error = ""
    @Published var confirm = false

    private var child: Process?
    private var heartbeat: FileHandle?
    private var hotkey: EventHotKeyRef?
    private var screenLocked = false
    private var quitting = false
    private var timer: Timer?
    private var targets: Set<String> { Set(displays.map(\.id)).intersection(selected) }
    var busy: Bool { child != nil || waitingForLock }
    var canTest: Bool { timer != nil && !busy && !enabled && !targets.isEmpty }
    var title: String {
        if waitingForLock { return "等待系统锁屏" }
        if preview { return "正在测试 · 3 秒后自动还原" }
        if covered { return "已发送遮屏设置" }
        if session.paused { return "本次保护已暂停" }
        if !logAvailable { return "等待 PICO 互联日志" }
        if session.active { return "正在串流 · \(session.count) 路桌面" }
        return enabled ? "等待串流开始" : "自动保护已关闭"
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        signal(SIGPIPE, SIG_IGN)
        let defaults = UserDefaults.standard
        displays = Monitor.available()
        selected = Set(defaults.stringArray(forKey: "displays") ?? displays.filter(\.builtIn).map(\.id))
        enabled = defaults.bool(forKey: "enabled")
        lockOnEnd = defaults.bool(forKey: "lock")
        let center = DistributedNotificationCenter.default()
        center.addObserver(self, selector: #selector(lockChanged), name: locked, object: nil)
        center.addObserver(self, selector: #selector(lockChanged), name: unlocked, object: nil)
        NotificationCenter.default.addObserver(self, selector: #selector(restoreNow), name: rescue, object: nil)
        var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
        let installed = InstallEventHandler(GetApplicationEventTarget(), { _, event, _ in
            var key = EventHotKeyID()
            guard GetEventParameter(event, EventParamName(kEventParamDirectObject), EventParamType(typeEventHotKeyID),
                                    nil, MemoryLayout<EventHotKeyID>.size, nil, &key) == noErr,
                  key.signature == 0x5049434F else { return OSStatus(eventNotHandledErr) }
            NotificationCenter.default.post(name: rescue, object: nil)
            return noErr
        }, 1, &spec, nil, nil)
        guard installed == noErr else { fail("无法注册紧急恢复快捷键。请重新启动应用。"); return }
        timer = Timer(timeInterval: 0.5, target: self, selector: #selector(tick), userInfo: nil, repeats: true)
        RunLoop.main.add(timer!, forMode: .common)
        tick()
    }

    func select(_ id: String, _ on: Bool) {
        guard !enabled && !busy else { return }
        if on { selected.insert(id) } else { selected.remove(id) }
        UserDefaults.standard.set(Array(selected), forKey: "displays")
    }

    func setLock(_ on: Bool) {
        if on && !CGPreflightPostEventAccess() {
            _ = CGRequestPostEventAccess()
            error = "请在系统设置的「隐私与安全性 → 辅助功能」允许此应用，再开启断开锁屏。"
            return
        }
        lockOnEnd = on
        UserDefaults.standard.set(on, forKey: "lock")
        error = ""
    }

    func setEnabled(_ on: Bool) {
        guard !on || !targets.isEmpty else { return }
        enabled = on
        UserDefaults.standard.set(on, forKey: "enabled")
        session.pause(false)
        error = ""
        if !on { stop() }
        tick()
    }

    @objc func restoreNow() {
        let testing = preview
        if !testing { session.pause(true) }
        error = ""
        stop()
        if quitting { NSApp.reply(toApplicationShouldTerminate: true) }
    }

    func resume() {
        session.pause(false)
        error = ""
        tick()
    }

    func test() {
        if canTest { start(test: true) }
    }

    private func start(test: Bool) {
        guard child == nil, !targets.isEmpty, let exe = Bundle.main.executableURL else { return }
        let key = EventHotKeyID(signature: 0x5049434F, id: 1)
        guard RegisterEventHotKey(UInt32(kVK_ANSI_P), UInt32(controlKey | optionKey | cmdKey), key,
                                  GetApplicationEventTarget(), 0, &hotkey) == noErr else {
            fail("恢复快捷键 ⌃⌥⌘P 已被占用，未启动遮屏。")
            return
        }
        error = ""
        let process = Process(), input = Pipe(), output = Pipe()
        process.executableURL = exe
        process.arguments = [test ? "--preview" : "--cover"] + targets.sorted()
        process.standardInput = input
        process.standardOutput = output
        do { try process.run() }
        catch { fail("无法启动屏幕保护进程。"); return }
        child = process
        preview = test
        heartbeat = input.fileHandleForWriting
        do { try heartbeat?.write(contentsOf: Data([1])) }
        catch { fail("无法连接保护进程。"); return }
        // Wait for the worker's handshake without blocking the menu or hotkey.
        DispatchQueue.global().async {
            let ready = output.fileHandleForReading.availableData == Data("ready\n".utf8)
            DispatchQueue.main.async { [weak self] in
                guard let self, self.child === process else { return }
                if ready { self.covered = true }
                else { self.fail("此显示器无法应用黑色输出，已停止。") }
            }
            process.waitUntilExit()
            DispatchQueue.main.async { [weak self] in
                guard let self, self.child === process else { return }
                if test && process.terminationStatus == 0 { self.stop() }
                else { self.fail("遮屏已中断。请检查显示器设置并重新测试。") }
            }
        }
    }

    private func fail(_ message: String) {
        error = message
        if quitting { quitting = false; NSApp.reply(toApplicationShouldTerminate: false) }
        enabled = false
        UserDefaults.standard.set(false, forKey: "enabled")
        stop()
    }

    private func stop() {
        waitingForLock = false
        try? heartbeat?.close()
        heartbeat = nil
        child = nil
        preview = false
        covered = false
        if let hotkey { UnregisterEventHotKey(hotkey) }
        hotkey = nil
    }

    @objc private func lockChanged(_ note: Notification) {
        screenLocked = note.name == locked
        if screenLocked && waitingForLock {
            stop()
            if quitting { NSApp.reply(toApplicationShouldTerminate: true) }
        }
    }

    private func finish() {
        guard !waitingForLock else { return }
        guard lockOnEnd && !screenLocked && !preview else { stop(); return }
        waitingForLock = true
        guard CGPreflightPostEventAccess(),
              let down = CGEvent(keyboardEventSource: nil, virtualKey: CGKeyCode(kVK_ANSI_Q), keyDown: true),
              let up = CGEvent(keyboardEventSource: nil, virtualKey: CGKeyCode(kVK_ANSI_Q), keyDown: false) else {
            error = "未能请求锁屏。请按 ⌃⌘Q 手动锁屏，或按 ⌃⌥⌘P 恢复显示。"
            return
        }
        for event in [down, up] {
            event.flags = [.maskCommand, .maskControl]
            event.post(tap: .cghidEventTap)
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) { [weak self] in
            guard let self, self.waitingForLock else { return }
            self.error = "未收到锁屏确认，仍在遮屏。请按 ⌃⌘Q 或用 ⌃⌥⌘P 恢复显示。"
        }
    }

    @objc private func tick() {
        do {
            let record = try StreamLog.latest()
            logAvailable = true
            session.observe(record, now: Date())
        } catch {
            logAvailable = false
            session.observe(nil, now: Date())
        }
        let current = Monitor.available()
        if Set(current) != Set(displays) {
            let original = Set(displays.filter { selected.contains($0.id) })
            displays = current
            if busy && original != Set(current.filter { selected.contains($0.id) }) {
                fail("显示器配置已改变，已停止保护。请重新选择并测试。")
            }
        }
        if let heartbeat {
            do { try heartbeat.write(contentsOf: Data([1])) }
            catch { if !preview { fail("保护进程已停止。请重新测试。") } }
        }
        guard !preview && !waitingForLock && !quitting else { return }
        if session.shouldCover(enabled: enabled) {
            if child == nil && !screenLocked { start(test: false) }
        } else if child != nil { finish() }
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if child != nil { finish() }
        if waitingForLock { quitting = true; return .terminateLater }
        return .terminateNow
    }

    func applicationWillTerminate(_ note: Notification) {
        timer?.invalidate()
        stop()
    }
}
