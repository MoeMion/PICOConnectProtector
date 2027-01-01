import AppKit

struct Monitor: Identifiable, Hashable {
    let id: String
    let number: CGDirectDisplayID
    let name: String
    let builtIn: Bool

    static func uuid(_ number: CGDirectDisplayID) -> String? {
        guard let value = CGDisplayCreateUUIDFromDisplayID(number)?.takeRetainedValue() else { return nil }
        return CFUUIDCreateString(nil, value) as String
    }

    static func eligible(_ name: String) -> Bool {
        !name.lowercased().hasPrefix("pico streaming display")
    }

    static func available() -> [Monitor] {
        NSScreen.screens.compactMap { screen in
            guard eligible(screen.localizedName),
                  let number = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? UInt32,
                  CGDisplayIsInMirrorSet(number) == 0, let id = uuid(number) else { return nil }
            return Monitor(id: id, number: number, name: screen.localizedName, builtIn: CGDisplayIsBuiltin(number) != 0)
        }
    }
}

struct Ramp {
    let red, green, blue: [Float]

    static func read(_ display: CGDirectDisplayID) -> Ramp? {
        let capacity = CGDisplayGammaTableCapacity(display)
        guard (2...65536).contains(capacity) else { return nil }
        var r = [Float](repeating: 0, count: Int(capacity)), g = r, b = r
        var count: UInt32 = 0
        guard CGGetDisplayTransferByTable(display, capacity, &r, &g, &b, &count) == .success,
              count > 1, count <= capacity else { return nil }
        return Ramp(red: Array(r.prefix(Int(count))), green: Array(g.prefix(Int(count))), blue: Array(b.prefix(Int(count))))
    }

    var black: Bool { [red, green, blue].allSatisfy { $0.allSatisfy { abs($0) < 0.001 } } }

    func apply(_ display: CGDirectDisplayID) -> Bool {
        CGSetDisplayTransferByTable(display, UInt32(red.count), red, green, blue) == .success
    }

    func darken(_ display: CGDirectDisplayID) -> Bool {
        let zero = [Float](repeating: 0, count: red.count)
        return Ramp(red: zero, green: zero, blue: zero).apply(display)
    }
}

/// The child takes its own backup *before* changing any display. It restores
/// on EOF (parent exit), missed heartbeats or the independent preview deadline.
enum DisplayWorker {
    static func run(ids: Set<String>, preview: Bool) -> Int32 {
        let monitors = Monitor.available().filter { ids.contains($0.id) }
        guard !ids.isEmpty, monitors.count == ids.count else { return 1 }
        guard isatty(STDIN_FILENO) == 0 else { return 1 }
        var begin: UInt8 = 0
        guard read(STDIN_FILENO, &begin, 1) == 1, begin == 1 else { return 1 }
        return withDarkDisplays(monitors, readRamp: Ramp.read, matches: {
            Monitor.uuid($0.number) == $0.id
        }, write: { ramp, id, dark in
            dark ? (CGDisplayIsInMirrorSet(id) == 0 && ramp.darken(id)) : ramp.apply(id)
        }) { refresh in
            waitForParent(preview: preview, refresh: refresh)
        }
    }

    static func withDarkDisplays(
        _ monitors: [Monitor],
        readRamp: @escaping (CGDirectDisplayID) -> Ramp?,
        matches: @escaping (Monitor) -> Bool,
        write: @escaping (Ramp, CGDirectDisplayID, Bool) -> Bool,
        body: (() -> Bool) -> Int32
    ) -> Int32 {
        var saved: [(Monitor, Ramp)] = []
        for display in monitors {
            guard matches(display), let ramp = readRamp(display.number), !ramp.black else { return 1 }
            saved.append((display, ramp))
        }

        var changed: [(Monitor, Ramp)] = []
        defer {
            for (display, ramp) in changed where matches(display) {
                if !write(ramp, display.number, false) { _ = write(ramp, display.number, false) }
            }
        }
        for (display, ramp) in saved {
            guard matches(display) else { return 3 }
            changed.append((display, ramp))
            guard write(ramp, display.number, true), readRamp(display.number)?.black == true else { return 2 }
        }
        return body {
            for (display, ramp) in saved {
                guard matches(display) else { return false }
                if readRamp(display.number)?.black != true {
                    guard write(ramp, display.number, true), readRamp(display.number)?.black == true else { return false }
                }
            }
            return true
        }
    }

    private static func waitForParent(preview: Bool, refresh: () -> Bool) -> Int32 {
        let start = ProcessInfo.processInfo.systemUptime
        print("ready")
        fflush(stdout)
        var input = pollfd(fd: STDIN_FILENO, events: Int16(POLLIN), revents: 0)
        while true {
            let remaining = 3 - (ProcessInfo.processInfo.systemUptime - start)
            if preview && remaining <= 0 { break }
            let timeout = preview ? Int32(max(1, remaining * 1000)) : 4000
            let result = poll(&input, 1, timeout)
            if result < 0 && errno == EINTR { continue }
            var byte: UInt8 = 0
            guard result > 0, read(STDIN_FILENO, &byte, 1) == 1, byte == 1 else { break }
            guard refresh() else { return 3 }
        }
        return 0
    }
}
