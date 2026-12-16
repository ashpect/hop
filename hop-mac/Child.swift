import Foundation

// Runs "hop app", reads its events, keeps its log, and starts it again when it ends by itself.
@MainActor
final class Child {
    let binary: URL
    let logURL: URL
    var onEvent: (HopEvent) -> Void = { _ in }
    var onGaveUp: () -> Void = {}

    private var process: Process?
    private var stdin: Pipe?
    private var lines = EventLines()
    private var log: FileHandle?
    private var startedAt = Date()
    private var quickFailures = 0
    private var stopping = false

    init(binary: URL, logURL: URL) {
        self.binary = binary
        self.logURL = logURL
    }

    func start() {
        stopping = false
        let p = Process()
        p.executableURL = binary
        p.arguments = ["app"]
        var env = ProcessInfo.processInfo.environment
        if env["HOP_APP_DIR"] == nil, let res = Bundle.main.resourceURL {
            env["HOP_APP_DIR"] = res.appendingPathComponent("app").path
        }
        p.environment = env
        // The child ends when this pipe closes, so a crashed shell never leaves it behind.
        let input = Pipe(), output = Pipe(), errors = Pipe()
        p.standardInput = input
        p.standardOutput = output
        p.standardError = errors
        lines = EventLines()
        output.fileHandleForReading.readabilityHandler = { [weak self] h in
            let data = h.availableData
            if data.isEmpty { h.readabilityHandler = nil; return }
            onMain { self?.read(data) }
        }
        errors.fileHandleForReading.readabilityHandler = { [weak self] h in
            let data = h.availableData
            if data.isEmpty { h.readabilityHandler = nil; return }
            onMain { self?.writeLog(data) }
        }
        p.terminationHandler = { [weak self] ended in
            let status = ended.terminationStatus
            onMain { self?.ended(ended, status: status) }
        }
        do {
            try p.run()
        } catch {
            writeLog(Data("hop could not start \(binary.path): \(error.localizedDescription)\n".utf8))
            process = p
            ended(p, status: -1)
            return
        }
        process = p
        stdin = input
        startedAt = Date()
    }

    // SIGTERM, up to 5 seconds, then kill.
    func stop(_ done: @escaping @MainActor () -> Void) {
        stopping = true
        guard let p = process, p.isRunning else { done(); return }
        p.terminate()
        let pid = p.processIdentifier
        Task { @MainActor in
            for _ in 0..<50 where p.isRunning { try? await Task.sleep(nanoseconds: 100_000_000) }
            if p.isRunning { kill(pid, SIGKILL) }
            done()
        }
    }

    func retry() {
        quickFailures = 0
        if process?.isRunning != true { start() }
    }

    private func read(_ data: Data) {
        for e in lines.feed(data) { onEvent(e) }
    }

    private func ended(_ p: Process, status: Int32) {
        guard p === process else { return }
        try? stdin?.fileHandleForWriting.close()
        stdin = nil
        process = nil
        writeLog(Data("hop ended with status \(status)\n".utf8))
        if stopping { return }
        quickFailures = Date().timeIntervalSince(startedAt) < 30 ? quickFailures + 1 : 1
        if quickFailures >= 5 { onGaveUp(); return }
        let wait = 2.0 * pow(2, Double(quickFailures - 1))  // 2, 4, 8, 16 seconds
        Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(wait * 1e9))
            guard let self, !self.stopping, self.process == nil else { return }
            self.start()
        }
    }

    private func writeLog(_ data: Data) {
        let fm = FileManager.default
        if let size = (try? fm.attributesOfItem(atPath: logURL.path))?[.size] as? Int, size > 5 << 20 {
            try? log?.close()
            log = nil
            let old = logURL.appendingPathExtension("1")
            try? fm.removeItem(at: old)
            try? fm.moveItem(at: logURL, to: old)
        }
        if log == nil {
            try? fm.createDirectory(at: logURL.deletingLastPathComponent(), withIntermediateDirectories: true)
            if !fm.fileExists(atPath: logURL.path) { fm.createFile(atPath: logURL.path, contents: nil) }
            log = try? FileHandle(forWritingTo: logURL)
            _ = try? log?.seekToEnd()
        }
        try? log?.write(contentsOf: data)
    }
}

// In order, unlike separate Tasks: a line read after another is handled after it.
private func onMain(_ f: @escaping @MainActor () -> Void) {
    DispatchQueue.main.async { MainActor.assumeIsolated(f) }
}
