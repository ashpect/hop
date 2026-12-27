import AppKit
import ServiceManagement
import WebKit

let paper = NSColor(srgbRed: 0xFB / 255, green: 0xF7 / 255, blue: 0xEF / 255, alpha: 1)
let ink = NSColor(srgbRed: 0x27 / 255, green: 0x21 / 255, blue: 0x1A / 255, alpha: 1)
// The title bar follows the Mac: ink in dark mode, paper in light. Never white.
let bar = NSColor(name: nil) { $0.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? ink : paper }

// The window with the rooms, the menu bar item with its popover, and the child behind both.
@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, WKNavigationDelegate,
    WKUIDelegate, WKScriptMessageHandler, WKScriptMessageHandlerWithReply, NSMenuItemValidation
{
    let child: Child
    let logURL: URL
    var door: URL?
    var state = ""
    var keyReady = false  // the window's page has put the door key in localStorage

    var window: NSWindow!
    var web: WKWebView!
    var menuWeb: WKWebView!
    var popover = NSPopover()
    var status: NSStatusItem!
    var failure: NSView?
    let page = NSView()  // under the title bar: paper and light whatever the Mac's mode, as the app's pages are

    init(binary: URL, logURL: URL) {
        child = Child(binary: binary, logURL: logURL)
        self.logURL = logURL
    }

    func applicationDidFinishLaunching(_ note: Notification) {
        // One Hop: a second copy (the one in the disk image, say) shows the first and goes.
        if let id = Bundle.main.bundleIdentifier,
           let first = NSRunningApplication.runningApplications(withBundleIdentifier: id).first(where: { $0 != .current })
        {
            first.activate()
            exit(0)
        }
        NSApp.mainMenu = mainMenu()
        makeWindow()
        makeStatusItem()
        child.onEvent = { [weak self] in self?.handle($0) }
        child.onGaveUp = { [weak self] in self?.showFailure() }
        child.start()
        window.makeKeyAndOrderFront(nil)
        NSApp.activate()
    }

    func applicationShouldHandleReopen(_ app: NSApplication, hasVisibleWindows: Bool) -> Bool {
        showWindow(nil)
        return true
    }

    func applicationShouldTerminate(_ app: NSApplication) -> NSApplication.TerminateReply {
        child.stop { NSApp.reply(toApplicationShouldTerminate: true) }
        return .terminateLater
    }

    // MARK: the child's events

    func handle(_ e: HopEvent) {
        switch e {
        case .door(let url):  // a new child: nothing of the one before holds
            door = url
            keyReady = false
            state = ""
            showCount(0)
            hideFailure()
            web.load(URLRequest(url: url))
        case .state(let s):
            let changed = s != state
            state = s
            hideFailure()
            if s != "running" { popover.close() }
            if keyReady {
                // Running again after Change server or a move of the hop folder: the page goes on by itself.
                if changed { load(web, "/") }
                load(menuWeb, "/menu")
            }
            if s == "running" { openAtLoginOnce() }
        case .waiting(let n):
            showCount(n)
            // A web view that does not show stops asking by itself, so both are told to ask now.
            for view in [web, menuWeb] {
                view?.evaluateJavaScript("window.dispatchEvent(new Event('hop:waiting'))", completionHandler: nil)
            }
        }
    }

    func showCount(_ n: Int) {
        let t = menuTitle(n)
        status.button?.attributedTitle = trayTitle(t.title)
        status.button?.setAccessibilityLabel(t.label)
    }

    func load(_ view: WKWebView, _ path: String) {
        if let u = openTarget(path, door: door) { view.load(URLRequest(url: u)) }
    }

    // MARK: the window

    func makeWindow() {
        window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1180, height: 800),
            styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        window.title = "Hop"
        window.minSize = NSSize(width: 900, height: 600)
        window.titlebarAppearsTransparent = true  // so the bar is the window's own colour
        window.backgroundColor = bar
        page.wantsLayer = true
        page.layer?.backgroundColor = paper.cgColor
        page.appearance = NSAppearance(named: .aqua)
        window.contentView = page
        window.isReleasedWhenClosed = false
        window.delegate = self
        window.center()
        window.setFrameAutosaveName("HopWindow")

        // One store for both views, so the door key the window's page keeps is the popover's too.
        let config = webConfig()
        web = WKWebView(frame: .zero, configuration: config)
        web.allowsBackForwardNavigationGestures = true
        web.underPageBackgroundColor = paper
        web.isHidden = true  // until the first page is drawn, the paper shows, not white
        let kept = UserDefaults.standard.double(forKey: zoomKey)  // 0 when never set
        if kept > 0 { web.pageZoom = min(max(kept, 0.5), 3) }
        web.navigationDelegate = self
        web.uiDelegate = self
        show(web)

        menuWeb = WKWebView(frame: NSRect(x: 0, y: 0, width: 460, height: 120), configuration: config)
        menuWeb.underPageBackgroundColor = paper
        menuWeb.navigationDelegate = self
        menuWeb.uiDelegate = self
        let vc = NSViewController()
        vc.view = menuWeb
        popover.contentViewController = vc
        popover.contentSize = NSSize(width: 460, height: 120)
        popover.behavior = .transient
        popover.appearance = NSAppearance(named: .aqua)
    }

    func webConfig() -> WKWebViewConfiguration {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.userContentController.add(self, name: "hop")
        config.userContentController.addScriptMessageHandler(self, contentWorld: .page, name: "hopAsk")
        return config
    }

    func show(_ view: NSView) {
        page.subviews.forEach { $0.removeFromSuperview() }
        view.translatesAutoresizingMaskIntoConstraints = false
        page.addSubview(view)
        NSLayoutConstraint.activate([
            view.leadingAnchor.constraint(equalTo: page.leadingAnchor), view.trailingAnchor.constraint(equalTo: page.trailingAnchor),
            view.topAnchor.constraint(equalTo: page.topAnchor), view.bottomAnchor.constraint(equalTo: page.bottomAnchor),
        ])
    }

    @objc func showWindow(_ sender: Any?) {
        NSApp.activate()
        window.makeKeyAndOrderFront(nil)
    }

    func showFailure() {
        let text = NSTextField(wrappingLabelWithString:
            "Hop could not start.\nIt tried five times. What went wrong is in the log:\n\(logURL.path)")
        text.alignment = .center
        text.isSelectable = true
        text.textColor = ink
        let button = NSButton(title: "Try again", target: self, action: #selector(tryAgain))
        let stack = NSStackView(views: [text, button])
        stack.orientation = .vertical
        stack.spacing = 16
        stack.edgeInsets = NSEdgeInsets(top: 40, left: 40, bottom: 40, right: 40)
        failure = stack
        show(stack)
        showCount(0)
        showWindow(nil)
    }

    func hideFailure() {
        guard failure != nil else { return }
        failure = nil
        show(web)
    }

    @objc func tryAgain() {
        hideFailure()
        child.retry()
    }

    // MARK: navigation: the door only; the web opens in the browser

    func webView(_ view: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void)
    {
        let url = action.request.url
        if sameOrigin(url, door) && action.targetFrame != nil {
            decisionHandler(.allow)
            return
        }
        // Back to a page of a child that has ended: its address is gone, also for the browser.
        if action.navigationType != .backForward, let url, url.scheme == "http" || url.scheme == "https" {
            NSWorkspace.shared.open(url)
        }
        decisionHandler(.cancel)
    }

    func webView(_ view: WKWebView, createWebViewWith config: WKWebViewConfiguration,
                 for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView?
    {
        if let url = action.request.url, url.scheme == "http" || url.scheme == "https" {
            NSWorkspace.shared.open(url)
        }
        return nil
    }

    func webView(_ view: WKWebView, didFinish nav: WKNavigation!) {
        guard view === web else { return }
        web.isHidden = false
        if !keyReady && sameOrigin(web.url, door) && web.url?.path != "/open" {
            keyReady = true
            load(menuWeb, "/menu")
        }
    }

    func webView(_ view: WKWebView, didFailProvisionalNavigation nav: WKNavigation!, withError error: Error) {
        retryLoad(view, error)
    }

    func webView(_ view: WKWebView, didFail nav: WKNavigation!, withError error: Error) {
        retryLoad(view, error)
    }

    func retryLoad(_ view: WKWebView, _ error: Error) {
        if (error as NSError).code == NSURLErrorCancelled { return }
        let was = door
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 1_000_000_000)
            guard was == self.door, let door = self.door else { return }
            if view === self.web && !self.keyReady {
                self.web.load(URLRequest(url: door))
            } else {
                self.load(view, view === self.web ? (self.web.url?.path ?? "/") : "/menu")
            }
        }
    }

    func webViewWebContentProcessDidTerminate(_ view: WKWebView) {
        view.reload()
    }

    // MARK: the bridge (window.webkit.messageHandlers.hop)

    // Only the main frame of a page of the door is heard.
    func fromDoor(_ message: WKScriptMessage) -> Bool {
        let o = message.frameInfo.securityOrigin
        guard message.frameInfo.isMainFrame, let door else { return false }
        return o.protocol == door.scheme && o.host == door.host && o.port == (door.port ?? 0)
    }

    func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
        guard fromDoor(message), let body = message.body as? [String: Any] else { return }
        if let u = openTarget(body["open"], door: door) {
            popover.close()
            if failure == nil { web.load(URLRequest(url: u)) }
            showWindow(nil)
        }
        if let h = clampHeight(body["height"]) {
            popover.contentSize = NSSize(width: 460, height: h)
        }
    }

    // MARK: questions with an answer (window.webkit.messageHandlers.hopAsk, a promise in the page)

    func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping @MainActor @Sendable (Any?, String?) -> Void)
    {
        guard fromDoor(message), let ask = Ask(message.body) else {
            replyHandler(nil, "Hop cannot answer that.")
            return
        }
        switch ask {
        case .login:
            replyHandler(loginNow(), nil)
        case .setLogin(let on):
            setLogin(on)
            replyHandler(loginNow(), nil)
        case .folder:
            let panel = NSOpenPanel()
            panel.canChooseDirectories = true
            panel.canChooseFiles = false
            panel.allowsMultipleSelection = false
            panel.canCreateDirectories = true
            panel.prompt = "Choose"
            popover.close()
            showWindow(nil)
            panel.beginSheetModal(for: window) { r in
                if r == .OK, let u = panel.url {
                    replyHandler(["path": u.path], nil)
                } else {
                    replyHandler(["path": NSNull()], nil)
                }
            }
        case .update:
            replyHandler(startUpdate(), nil)
        }
    }

    // MARK: the menu bar item

    func makeStatusItem() {
        status = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        showCount(0)
        status.button?.target = self
        status.button?.action = #selector(statusClicked)
        status.button?.sendAction(on: [.leftMouseUp, .rightMouseUp])
    }

    func trayTitle(_ s: String) -> NSAttributedString {
        // No colour is set, so the menu bar draws it in its own ink, light or dark.
        let size = NSFont.systemFontSize(for: .regular) + 1
        let serif = NSFont.systemFont(ofSize: size).fontDescriptor.withDesign(.serif)?
            .withSymbolicTraits(.italic)
        let font = serif.flatMap { NSFont(descriptor: $0, size: size) } ?? NSFont.systemFont(ofSize: size)
        let out = NSMutableAttributedString(string: s, attributes: [.font: font])
        if s.count > 4 {
            out.addAttribute(.font, value: NSFont.monospacedDigitSystemFont(ofSize: size - 1, weight: .medium),
                             range: NSRange(location: 4, length: s.count - 4))
        }
        return out
    }

    @objc func statusClicked(_ sender: NSStatusBarButton) {
        if NSApp.currentEvent?.type == .rightMouseUp || NSApp.currentEvent?.modifierFlags.contains(.control) == true {
            popover.close()
            status.menu = trayMenu()
            sender.performClick(nil)
            status.menu = nil
            return
        }
        // Its window, not isShown, which can still say true after a close.
        if popover.contentViewController?.view.window?.isVisible == true {
            popover.close()
        } else if state == "running" && keyReady {
            popover.show(relativeTo: sender.bounds, of: sender, preferredEdge: .minY)
            let panel = popover.contentViewController?.view.window
            // Else it opens on Hop's own Space, unseen, when another app is in full screen.
            panel?.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
            panel?.orderFrontRegardless()
            panel?.makeKey()
        } else {
            showWindow(nil)
        }
    }

    func trayMenu() -> NSMenu {
        let m = NSMenu()
        m.addItem(withTitle: "Open Hop", action: #selector(showWindow), keyEquivalent: "")
        m.addItem(withTitle: "Open at Login", action: #selector(toggleLogin), keyEquivalent: "")
        m.addItem(.separator())
        m.addItem(withTitle: "Quit Hop", action: #selector(NSApplication.terminate), keyEquivalent: "")
        return m
    }

    // MARK: Open at Login

    var inApplications: Bool {
        let path = Bundle.main.bundleURL.deletingLastPathComponent().standardizedFileURL.path
        return path == "/Applications"
            || path == FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Applications").path
    }

    func openAtLoginOnce() {
        let done = "openAtLoginOffered"
        guard inApplications, !UserDefaults.standard.bool(forKey: done) else { return }
        UserDefaults.standard.set(true, forKey: done)  // the owner's "off" stays off after this
        try? SMAppService.mainApp.register()
    }

    @objc func toggleLogin() {
        setLogin(SMAppService.mainApp.status != .enabled)
    }

    // On only from an Applications folder, as the menu item; off always.
    func setLogin(_ on: Bool) {
        let app = SMAppService.mainApp
        do {
            if on && inApplications { try app.register() }
            if !on { try app.unregister() }
        } catch {
            NSLog("Open at Login: %@", error.localizedDescription)
        }
    }

    func loginNow() -> [String: Any] {
        ["on": SMAppService.mainApp.status == .enabled, "can": inApplications,
         "version": Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""]
    }

    // Read each time a menu opens, so the tick follows a change made in System Settings.
    func validateMenuItem(_ item: NSMenuItem) -> Bool {
        guard item.action == #selector(toggleLogin) else { return true }
        item.title = inApplications ? "Open at Login" : "Open at Login (move Hop to Applications first)"
        item.state = SMAppService.mainApp.status == .enabled ? .on : .off
        return inApplications
    }

    // MARK: Update Hop (hop-mac/README.md, "Update Hop")

    var updating = false  // one start only: a second ask answers that it started

    // The installer inside this Hop (build.sh puts install.sh there) replaces it once it has quit. Its
    // text is read now and handed to the helper: the app's own folder is about to be replaced, and a copy
    // in a file could be changed by another program before it runs. Never an installer that was downloaded.
    func startUpdate() -> [String: Any] {
        if updating { return ["started": true] }
        let app = Bundle.main.bundleURL
        let dir = app.deletingLastPathComponent().standardizedFileURL.path
        if let why = updateRefusal(inApplications: inApplications, name: app.lastPathComponent,
                                   writable: FileManager.default.isWritableFile(atPath: dir), dir: dir) {
            child.writeLog(Data("hop update: refused: \(why)\n".utf8))
            return ["started": false, "message": why]
        }
        do {
            guard let installer = Bundle.main.url(forResource: "install", withExtension: "sh") else {
                throw CocoaError(.fileNoSuchFile)
            }
            let text = try String(contentsOf: installer, encoding: .utf8)
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/bin/sh")
            p.arguments = ["-c", updateScript, "hop-update", String(getpid()), text, dir, logURL.path]
            // Its own environment: the system's PATH, never one the shell was started with.
            p.environment = ["PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "HOME": NSHomeDirectory(), "TMPDIR": NSTemporaryDirectory()]
            let fd = open(logURL.path, O_WRONLY | O_APPEND | O_CREAT, 0o644)  // appends, so the lines of Hop's quit stay
            let log = fd >= 0 ? FileHandle(fileDescriptor: fd, closeOnDealloc: true) : FileHandle.nullDevice
            p.standardInput = FileHandle.nullDevice
            p.standardOutput = log
            p.standardError = log
            try p.run()
        } catch {
            child.writeLog(Data("hop update: could not start: \(error.localizedDescription)\n".utf8))
            return ["started": false, "message": couldNotUpdate]
        }
        updating = true
        child.writeLog(Data("hop update: Hop quits, then the installer inside it updates the Hop in \(dir)\n".utf8))
        quitSoon()
        return ["started": true]
    }

    // The normal quit, a moment later so the page shows "Updating…" first: the child stops as on Quit
    // Hop. A run loop timer, never a Task or the main queue: terminate waits inside itself for the child
    // to stop (applicationShouldTerminate), and that wait's own steps run on the main queue, which a
    // Task that called terminate would hold for good. Hop 1.0.221 to 1.0.231 hung there on "Updating…".
    func quitSoon() {
        NSApp.perform(#selector(NSApplication.terminate(_:)), with: nil, afterDelay: 1.5)
    }

    // MARK: zoom (the View menu): the window's page, kept for the next start; never the popover

    let zoomKey = "PageZoom"
    @objc func zoomIn() { zoom(step: 1) }
    @objc func zoomOut() { zoom(step: -1) }
    @objc func zoomActual() { zoom(step: 0) }
    func zoom(step: Int) {
        web.pageZoom = zoomAfter(web.pageZoom, step: step)
        UserDefaults.standard.set(Double(web.pageZoom), forKey: zoomKey)
    }

    // MARK: the main menu

    func mainMenu() -> NSMenu {
        let bar = NSMenu()
        func sub(_ title: String, _ items: [NSMenuItem]) -> NSMenu {
            let m = NSMenu(title: title)
            items.forEach(m.addItem)
            let holder = NSMenuItem()
            holder.submenu = m
            bar.addItem(holder)
            return m
        }
        func item(_ t: String, _ a: Selector?, _ k: String = "", _ mods: NSEvent.ModifierFlags = .command) -> NSMenuItem {
            let i = NSMenuItem(title: t, action: a, keyEquivalent: k)
            i.keyEquivalentModifierMask = mods
            return i
        }
        _ = sub("Hop", [
            item("About Hop", #selector(NSApplication.orderFrontStandardAboutPanel(_:))),
            .separator(),
            item("Open at Login", #selector(toggleLogin)),
            .separator(),
            item("Hide Hop", #selector(NSApplication.hide(_:)), "h"),
            item("Quit Hop", #selector(NSApplication.terminate(_:)), "q"),
        ])
        _ = sub("Edit", [
            item("Undo", Selector(("undo:")), "z"),
            item("Redo", Selector(("redo:")), "z", [.command, .shift]),
            .separator(),
            item("Cut", #selector(NSText.cut(_:)), "x"),
            item("Copy", #selector(NSText.copy(_:)), "c"),
            item("Paste", #selector(NSText.paste(_:)), "v"),
            item("Select All", #selector(NSText.selectAll(_:)), "a"),
        ])
        let plainPlus = item("Zoom In", #selector(zoomIn), "=")  // Command and = with no Shift, as browsers take it
        plainPlus.isHidden = true
        plainPlus.allowsKeyEquivalentWhenHidden = true
        _ = sub("View", [
            item("Reload", #selector(reloadPage), "r"),
            item("Back", #selector(goBack), "["),
            item("Forward", #selector(goForward), "]"),
            .separator(),
            item("Actual Size", #selector(zoomActual)),  // no key: Command 0 is Open Hop
            item("Zoom In", #selector(zoomIn), "+"),
            plainPlus,
            item("Zoom Out", #selector(zoomOut), "-"),
        ])
        let win = sub("Window", [
            item("Minimize", #selector(NSWindow.performMiniaturize(_:)), "m"),
            item("Close", #selector(NSWindow.performClose(_:)), "w"),
            .separator(),
            item("Open Hop", #selector(showWindow), "0"),
        ])
        NSApp.windowsMenu = win
        return bar
    }

    @objc func reloadPage() { if failure == nil { web.reload() } }
    @objc func goBack() { web.goBack() }
    @objc func goForward() { web.goForward() }
}
