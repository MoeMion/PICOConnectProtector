import AppKit

func line(_ timestamp: String, kind: String = "kStreamingContentDesktop", stats: String = "[{},{}]") -> String {
    "[\(timestamp)] [PSS] [debug] [1|0x1]pico_connect_external.cpp:1 NotifyReceiveEvent: receive event UpdateDesktopStreamingStatisticsEvent, {...}, json_str= {\"content_type\":\"\(kind)\",\"video_stream_stats\":\(stats)}, this= 0x1"
}

let when = "2026-10-12 11:12:13.123"
let valid = line(when)
let r = StreamLog.parse(valid)!
precondition(r.streams == 2)
precondition(StreamLog.parse(line(when, kind: "other")) == nil)
precondition(StreamLog.parse(line(when, stats: "[]")) == nil)
precondition(StreamLog.parse(line("invalid")) == nil)
precondition(StreamLog.parse(String(valid.dropLast(18))) == nil)
var s = Session()
s.observe(r, now: r.time.addingTimeInterval(12))
precondition(!s.active)
s.observe(r, now: r.time.addingTimeInterval(-4))
precondition(!s.active)
s.observe(r, now: r.time)
precondition(s.active && !s.shouldCover(enabled: false))
s.pause(true)
s.observe(nil, now: r.time.addingTimeInterval(3))
precondition(s.active && !s.shouldCover(enabled: true))
s.observe(r, now: r.time.addingTimeInterval(5))
precondition(!s.active && !s.paused)
s.observe(.init(time: r.time.addingTimeInterval(6), streams: 1), now: r.time.addingTimeInterval(6))
precondition(s.shouldCover(enabled: true))
precondition(!Monitor.eligible("PICO Streaming Display 0"))
precondition(Monitor.eligible("Built-in Retina Display"))

let file = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
defer { try? FileManager.default.removeItem(at: file) }
try Data((String(repeating: "x", count: 140000) + "\n" + valid + "\n" + line(when, stats: "[{}]")).utf8).write(to: file)
let complete = try StreamLog.latest(file)
precondition(complete == r)
try Data((line(when, stats: "[{}]") + "\n").utf8).write(to: file, options: .atomic)
let rotated = try StreamLog.latest(file)
precondition(rotated?.streams == 1)
print("Session, parser, log rotation and display filter tests passed.")
if CommandLine.arguments.contains("--check") {
    let sample = try StreamLog.latest()
    var live = Session()
    live.observe(sample, now: Date())
    print("Desktop streams: \(live.count)")
    for m in Monitor.available() {
        let table = Ramp.read(m.number)
        print("Eligible display: builtIn=\(m.builtIn), samples=\(table?.red.count ?? 0), dark=\(table?.black == true)")
    }
}

// Fake ramps only. Neither the tests nor --check change any hardware settings.
let pair = [Monitor(id: "A", number: 1, name: "A", builtIn: true),
            Monitor(id: "B", number: 2, name: "B", builtIn: false)]
let normal = Ramp(red: [0, 1], green: [0, 1], blue: [0, 1])
let dark = Ramp(red: [0, 0], green: [0, 0], blue: [0, 0])
for failSecond in [true, false] {
    var tables: [UInt32: Ramp] = [1: normal, 2: normal]
    let result = DisplayWorker.withDarkDisplays(pair, readRamp: { tables[$0] }, matches: { _ in true },
        write: { original, id, hide in
            if hide && failSecond && id == 2 { return false }
            tables[id] = hide ? dark : original
            return true
        }) { refresh in
            precondition(!failSecond && tables.values.allSatisfy(\.black))
            tables[1] = normal
            precondition(refresh() && tables[1]!.black)
            return 0
        }
    precondition(result == (failSecond ? 2 : 0))
    precondition(tables.values.allSatisfy { !$0.black })
}
print("Simulated restore, reapply and partial failure rollback passed.")
