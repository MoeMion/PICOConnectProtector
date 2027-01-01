import Foundation

/// PICO Connect 20.6.7 for macOS writes a different log from the Windows client.
/// Only inspect the newest complete desktop statistics record; never persist logs.
struct StreamLog {
    static let url = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Application Support/PICO Connect TMP/logs/pico_connect_sdk.log")

    private static let clock: DateFormatter = {
        let df = DateFormatter()
        df.locale = Locale(identifier: "en_US_POSIX")
        df.timeZone = .autoupdatingCurrent
        df.dateFormat = "yyyy-MM-dd HH:mm:ss.SSS"
        return df
    }()

    struct Record: Equatable {
        let time: Date
        let streams: Int
    }

    static func parse(_ line: String) -> Record? {
        guard line.hasPrefix("["), line.dropFirst(24).first == "]",
              let event = line.range(of: "NotifyReceiveEvent: receive event UpdateDesktopStreamingStatisticsEvent, "),
              let start = line[event.upperBound...].range(of: "json_str= ")?.upperBound,
              let end = line[start...].lastIndex(of: "}"),
              let time = clock.date(from: String(line.dropFirst().prefix(23))),
              let json = try? JSONSerialization.jsonObject(with: Data(line[start...end].utf8)) as? [String: Any],
              json["content_type"] as? String == "kStreamingContentDesktop",
              let streams = json["video_stream_stats"] as? [[String: Any]],
              !streams.isEmpty else { return nil }
        return Record(time: time, streams: streams.count)
    }

    static func latest(_ url: URL = url) throws -> Record? {
        let file = try FileHandle(forReadingFrom: url)
        defer { try? file.close() }
        let size = try file.seekToEnd()
        let length = min(128 * 1024, size)
        try file.seek(toOffset: size - length)
        guard let bytes = try file.read(upToCount: Int(length)) else { return nil }
        // A writer may be in the middle of the last line. A rotation may temporarily
        // leave no file. Reopening the bounded tail also handles truncation in place.
        for raw in bytes.split(separator: 10, omittingEmptySubsequences: false).dropLast().reversed() {
            if let record = parse(String(decoding: raw, as: UTF8.self)) { return record }
        }
        return nil
    }
}

struct Session {
    private(set) var count = 0
    private(set) var paused = false
    private var last: Date?
    var active: Bool { count > 0 }

    mutating func observe(_ record: StreamLog.Record?, now: Date) {
        if let record, (-1...2).contains(now.timeIntervalSince(record.time)),
           record.time > (last ?? .distantPast) {
            count = record.streams
            last = record.time
        }
        if let last, !(-1..<5).contains(now.timeIntervalSince(last)) {
            count = 0
            paused = false
            self.last = nil
        }
    }

    mutating func pause(_ value: Bool) { paused = active && value }
    func shouldCover(enabled: Bool) -> Bool { active && enabled && !paused }
}
