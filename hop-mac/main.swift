import AppKit
import WebKit

// "Hop --check" tests the pure parts and exits; "Hop --check <stand-in>" also runs the child
// handling against a stand-in script. Neither opens a window.
@MainActor func check() -> Never {
    var failed: [String] = []
    func expect(_ ok: Bool, _ what: String) { if !ok { failed.append(what) } }

    var lines = EventLines()
    let door = URL(string: "http://127.0.0.1:5000/open?k=abc")!
    expect(lines.feed(Data(#"{"event":"door","url":"http://127.0.0.1:5000/open?k=abc"}"#.utf8)).isEmpty, "a partial line waits")
    expect(lines.feed(Data("\n{\"event\":\"sta".utf8)) == [.door(door)], "the door event")
    expect(lines.feed(Data("te\",\"state\":\"running\"}\n{\"event\":\"waiting\",\"count\":3}\n".utf8))
        == [.state("running"), .waiting(3)], "two events across reads")
    expect(lines.feed(Data("{\"event\":\"later\",\"x\":1}\nnot json\n{}\n[1]\n\n".utf8)).isEmpty, "unknown events and junk")
    expect(lines.feed(Data(#"{"event":"door","url":"https://example.com/"}"# .utf8 + Data("\n".utf8))).isEmpty, "a door off this Mac")
    expect(lines.feed(Data(#"{"event":"waiting","count":-1}"#.utf8 + Data("\n".utf8))).isEmpty, "a count below zero")
    expect(lines.feed(Data(#"{"event":"waiting","count":0}"#.utf8 + Data("\n".utf8))) == [.waiting(0)], "a count of zero")

    expect(openTarget("/people", door: door)?.absoluteString == "http://127.0.0.1:5000/people", "a path opens")
    expect(openTarget("/", door: door) != nil, "the root opens")
    expect(openTarget("/?waiting=agents", door: door)?.absoluteString == "http://127.0.0.1:5000/?waiting=agents", "a query opens")
    for bad: Any in ["//evil.com/x", "/\\evil.com", "https://evil.com/", "people", "", 5, "javascript:alert(1)"] {
        expect(openTarget(bad, door: door) == nil, "refuses \(bad)")
    }
    expect(openTarget("/x", door: nil) == nil, "nothing before the door")

    expect(sameOrigin(URL(string: "http://127.0.0.1:5000/menu"), door), "the door's origin")
    expect(!sameOrigin(URL(string: "http://127.0.0.1:5001/"), door), "another port")
    expect(!sameOrigin(URL(string: "http://localhost:5000/"), door), "another host name")
    expect(!sameOrigin(URL(string: "https://127.0.0.1:5000/"), door), "another scheme")

    expect(menuTitle(0) == ("hop.", "hop, nothing waiting on you"), "title for 0")
    expect(menuTitle(3) == ("hop. 3", "hop, 3 waiting on you"), "title for 3")
    expect(menuTitle(120) == ("hop. 99+", "hop, 120 waiting on you"), "title for 120")
    expect(clampHeight(10.0) == 80 && clampHeight(900.0) == 600 && clampHeight(300.0) == 300 && clampHeight("x") == nil,
           "the popover height")

    func ask(_ json: String) -> Ask? { Ask(try? JSONSerialization.jsonObject(with: Data(json.utf8), options: .fragmentsAllowed)) }
    expect(ask(#"{"ask":"login"}"#) == .login, "asks login")
    expect(ask(#"{"ask":"folder"}"#) == .folder, "asks folder")
    expect(ask(#"{"login":true}"#) == .setLogin(true) && ask(#"{"login":false}"#) == .setLogin(false), "sets login")
    expect(ask(#"{"update":true}"#) == .update, "asks update")
    for bad in [#"{"login":1}"#, #"{"login":"true"}"#, #"{"ask":"other"}"#, #"{"ask":5}"#, #"{"ask":"login","login":true}"#,
                #"{"open":"/"}"#, "{}", "[]", #""login""#, "null", #"{"update":false}"#, #"{"update":1}"#,
                #"{"update":"true"}"#, #"{"update":true,"ask":"login"}"#] {
        expect(ask(bad) == nil, "refuses \(bad)")
    }
    failed += checkAsk(door: door)

    expect(zoomAfter(1, step: 1) == 1.1 && zoomAfter(1.1, step: -1) == 1 && zoomAfter(2.4, step: 0) == 1, "zoom in, out and actual size")
    expect(zoomAfter(0.5, step: -1) == 0.5 && zoomAfter(3, step: 1) == 3 && zoomAfter(1.04, step: 1) == 1.1, "zoom stays in whole tenths from 50% to 300%")

    expect(updateRefusal(inApplications: false, name: "Hop.app", writable: true, dir: "/Users/maya/Downloads")
        == "Move Hop to your Applications folder first, then update it.", "an update outside Applications")
    expect(updateRefusal(inApplications: true, name: "Hop 2.app", writable: true, dir: "/Applications")
        == "Rename this app to Hop, then update it.", "an update of a Hop with another name")
    expect(updateRefusal(inApplications: true, name: "Hop.app", writable: false, dir: "/Applications")
        == "This account cannot change /Applications, so Hop cannot update itself there.", "an update where this account cannot write")
    expect(updateRefusal(inApplications: true, name: "Hop.app", writable: true, dir: "/Applications") == nil, "an update from Applications")
    expect(Bundle.main.url(forResource: "install", withExtension: "sh") != nil, "install.sh is inside the app")
    failed += checkUpdateScript()

    if CommandLine.arguments.count > 2 { failed += checkChild(URL(fileURLWithPath: CommandLine.arguments[2]).standardizedFileURL) }

    if failed.isEmpty { checkQuit() }
    print("hop check: failed: " + failed.joined(separator: "; "))
    exit(1)
}

// The update's quit, for real, as the check's last step: Hop's own terminate with a child that runs.
// "hop check: ok" is said once the child has stopped and Hop goes. A quit that hangs (one asked from a
// Task holds the main queue that the wait for the child runs on) fails the check after 20 seconds.
@MainActor func checkQuit() -> Never {
    let stand = FileManager.default.temporaryDirectory.appendingPathComponent("hop-check-\(getpid())-child")
    try? "#!/bin/sh\nexec sleep 60\n".write(to: stand, atomically: true, encoding: .utf8)
    try? FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: stand.path)
    let shell = AppDelegate(binary: stand, logURL: URL(fileURLWithPath: "/dev/null"))
    NSApplication.shared.delegate = shell
    shell.child.start()
    let pid = shell.child.process?.processIdentifier ?? 0
    let end = NotificationCenter.default.addObserver(forName: NSApplication.willTerminateNotification, object: nil, queue: nil) { _ in
        try? FileManager.default.removeItem(at: stand)
        if pid > 0 && kill(pid, 0) != 0 {
            print("hop check: ok")
        } else {
            print("hop check: failed: Hop quit for its update before its child had stopped")
            exit(1)
        }
    }
    DispatchQueue.global().asyncAfter(deadline: .now() + 20) {  // off the main queue: a hung quit holds it
        try? FileManager.default.removeItem(at: stand)
        if pid > 0 { kill(pid, SIGKILL) }
        print("hop check: failed: Hop did not quit for its update")
        exit(1)
    }
    shell.quitSoon()
    RunLoop.main.run()
    print("hop check: failed: the quit for the update never ran (\(end))")
    exit(1)
}

// A page asks through hopAsk, with no window: the door's page gets its answer, a question it may not
// ask and a page of another origin get an error. Only the reading question: the others change things.
@MainActor func checkAsk(door: URL) -> [String] {
    let shell = AppDelegate(binary: URL(fileURLWithPath: "/nonexistent"), logURL: URL(fileURLWithPath: "/dev/null"))
    shell.door = door
    let config = shell.webConfig()
    func ask(from page: String, _ m: String) -> Result<Any, any Error>? {
        let view = WKWebView(frame: .zero, configuration: config)
        view.loadHTMLString("<p>hop</p>", baseURL: URL(string: page))
        let deadline = Date().addingTimeInterval(10)
        while (view.isLoading || view.url?.absoluteString != page) && Date() < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }
        var out: Result<Any, any Error>?
        view.callAsyncJavaScript("return await window.webkit.messageHandlers.hopAsk.postMessage(\(m))",
                                 in: nil, in: .page) { out = $0 }
        while out == nil && Date() < deadline { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
        return out
    }
    var failed: [String] = []
    let r = ask(from: "http://127.0.0.1:5000/settings", #"{ask: "login"}"#)
    if case .success(let a as [String: Any]) = r, a["on"] is Bool, a["can"] is Bool, a["version"] is String, a.count == 3 {
    } else {
        failed.append("hopAsk login from the door: \(String(describing: r))")
    }
    for (page, m) in [("http://127.0.0.1:5000/settings", #"{ask: "nothing"}"#), ("http://127.0.0.1:5001/", #"{ask: "login"}"#),
                      ("http://127.0.0.1:5001/", "{update: true}")] {
        if case .failure = ask(from: page, m) {} else { failed.append("hopAsk answered \(m) from \(page)") }
    }
    return failed
}

// The update's helper (updateScript) with a stand-in installer, a stand-in open and a stand-in alert, in
// a folder whose name holds spaces, a quote and $HOME: it waits for the pid, runs the installer with
// HOP_INSTALL_DIR, and only when the installer fails opens the Hop that is there and shows the alert with
// the log's path. Its output is read, not printed. Nothing real is updated, opened or shown.
@MainActor func checkUpdateScript() -> [String] {
    let fm = FileManager.default
    let root = fm.temporaryDirectory.appendingPathComponent("hop check \(getpid()) it's $HOME")
    defer { try? fm.removeItem(at: root) }
    let bin = root.appendingPathComponent("bin")
    try? fm.createDirectory(at: bin, withIntermediateDirectories: true)
    for (name, file) in [("open", "OPENED"), ("osascript", "ALERTED")] {  // each keeps its last argument
        let f = bin.appendingPathComponent(name)
        try? "#!/bin/sh\nfor a in \"$@\"; do last=$a; done\nprintf '%s' \"$last\" > \"$\(file)\"\n"
            .write(to: f, atomically: true, encoding: .utf8)
        try? fm.setAttributes([.posixPermissions: 0o755], ofItemAtPath: f.path)
    }
    let log = root.appendingPathComponent("the log").path
    var failed: [String] = []
    for ok in [true, false] {
        let apps = root.appendingPathComponent("Apps \(ok)"), said = root.appendingPathComponent("said \(ok)")
        let opened = root.appendingPathComponent("opened \(ok)"), alerted = root.appendingPathComponent("alerted \(ok)")
        try? fm.createDirectory(at: apps.appendingPathComponent("Hop.app"), withIntermediateDirectories: true)
        // The installer, played: it says where it was told to install, or "early" while the pid still runs.
        let installer = """
            if kill -0 "$WAITED" 2>/dev/null; then echo early > "$SAID"; else printf '%s' "$HOP_INSTALL_DIR" > "$SAID"; fi
            exit \(ok ? 0 : 3)
            """
        let hop = Process()  // plays this Hop, which quits a moment later
        hop.executableURL = URL(fileURLWithPath: "/bin/sleep")
        hop.arguments = ["0.3"]
        let helper = Process(), out = Pipe()
        helper.executableURL = URL(fileURLWithPath: "/bin/sh")
        helper.standardOutput = out
        helper.standardError = out
        do {
            try hop.run()
            let pid = String(hop.processIdentifier)
            helper.arguments = ["-c", updateScript, "hop-update", pid, installer, apps.path, log]
            helper.environment = ["PATH": bin.path + ":/usr/bin:/bin", "WAITED": pid, "SAID": said.path,
                                  "OPENED": opened.path, "ALERTED": alerted.path]
            try helper.run()
        } catch {
            failed.append("the update's helper did not run: \(error)")
            continue
        }
        let lines = String(decoding: out.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
        helper.waitUntilExit()
        let s = try? String(contentsOf: said, encoding: .utf8), o = try? String(contentsOf: opened, encoding: .utf8)
        let a = try? String(contentsOf: alerted, encoding: .utf8)
        if s != apps.path { failed.append("the update's installer (ok \(ok)) was told \(String(describing: s))") }
        if ok ? o != nil : o != apps.appendingPathComponent("Hop.app").path {
            failed.append("the update's helper opened \(String(describing: o)) (ok \(ok))")
        }
        if ok ? a != nil : a != log { failed.append("the update's alert named \(String(describing: a)) (ok \(ok))") }
        let want = "hop update: Hop quit; its installer runs\n"
            + (ok ? "" : "hop update: the installer did not finish; the Hop that is there opens again\n")
        if lines != want { failed.append("the update's helper said \(lines.debugDescription) (ok \(ok))") }
    }
    return failed
}

// Runs the stand-in as the child: its events arrive, it is started again when it ends, and stop ends it.
@MainActor func checkChild(_ binary: URL) -> [String] {
    let log = FileManager.default.temporaryDirectory.appendingPathComponent("hop-check-\(getpid()).log")
    let child = Child(binary: binary, logURL: log)
    var events: [HopEvent] = []
    child.onEvent = { events.append($0) }
    child.start()
    let deadline = Date().addingTimeInterval(8)
    while Date() < deadline && events.filter({ if case .door = $0 { true } else { false } }).count < 2 {
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
    }
    var stopped = false
    child.stop { stopped = true }
    while !stopped { RunLoop.main.run(until: Date().addingTimeInterval(0.1)) }
    var failed: [String] = []
    let doors = events.filter { if case .door = $0 { true } else { false } }.count
    if doors < 2 { failed.append("the stand-in child was not started again (events: \(events))") }
    if !events.contains(.state("running")) || !events.contains(.waiting(2)) { failed.append("the stand-in's events: \(events)") }
    if (try? String(contentsOf: log, encoding: .utf8))?.contains("stand-in log line") != true {
        failed.append("stderr did not reach the log")
    }
    try? FileManager.default.removeItem(at: log)
    return failed
}

if CommandLine.arguments.dropFirst().first == "--check" { MainActor.assumeIsolated { check() } }

MainActor.assumeIsolated {
    let res = Bundle.main.resourceURL ?? URL(fileURLWithPath: ".")
    let env = ProcessInfo.processInfo.environment
    let log = env["HOP_LOG"].map { URL(fileURLWithPath: $0) }
        ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Logs/Hop/hop.log")
    let app = NSApplication.shared
    let delegate = AppDelegate(binary: res.appendingPathComponent("hop"), logURL: log)
    app.delegate = delegate
    app.setActivationPolicy(.regular)
    app.run()
}
