import Foundation

// The pure parts of the shell: what the child says, and what the shell lets through.
// Kept free of AppKit so "Hop --check" can test them before NSApplication starts.

enum HopEvent: Equatable {
    case door(URL)
    case state(String)
    case waiting(Int)

    // One line of the child's stdout. Anything that is not a known event is nil.
    init?(line: Data) {
        guard let obj = try? JSONSerialization.jsonObject(with: line) as? [String: Any],
              let name = obj["event"] as? String else { return nil }
        switch name {
        case "door":
            guard let s = obj["url"] as? String, let u = URL(string: s), u.scheme == "http",
                  u.host == "127.0.0.1" || u.host == "localhost", u.port != nil else { return nil }
            self = .door(u)
        case "state":
            guard let s = obj["state"] as? String else { return nil }
            self = .state(s)
        case "waiting":
            guard let n = obj["count"] as? Int, n >= 0 else { return nil }
            self = .waiting(n)
        default:
            return nil
        }
    }
}

// Splits the child's stdout into lines; a read may end in the middle of one.
struct EventLines {
    private var buffer = Data()

    mutating func feed(_ data: Data) -> [HopEvent] {
        buffer.append(data)
        var out: [HopEvent] = []
        while let nl = buffer.firstIndex(of: 0x0A) {
            let line = buffer.subdata(in: buffer.startIndex..<nl)
            buffer.removeSubrange(buffer.startIndex...nl)
            if let e = HopEvent(line: line) { out.append(e) }
        }
        if buffer.count > 1 << 20 { buffer.removeAll() }  // a line that never ends is junk
        return out
    }
}

// The same scheme, host and port as the door.
func sameOrigin(_ url: URL?, _ door: URL?) -> Bool {
    guard let url, let door else { return false }
    return url.scheme == door.scheme && url.host == door.host && url.port == door.port
}

// The address a page may ask the window to show: a path on the door, never another host.
func openTarget(_ path: Any?, door: URL?) -> URL? {
    guard let path = path as? String, path.hasPrefix("/"), !path.hasPrefix("//"),
          !path.contains("\\"), let door,
          let u = URL(string: path, relativeTo: door)?.absoluteURL, sameOrigin(u, door) else { return nil }
    return u
}

func menuTitle(_ waiting: Int) -> (title: String, label: String) {
    if waiting <= 0 { return ("hop.", "hop, nothing waiting on you") }
    return ("hop. " + (waiting > 99 ? "99+" : String(waiting)), "hop, \(waiting) waiting on you")
}

func clampHeight(_ h: Any?) -> Double? {
    guard let n = h as? Double, n.isFinite else { return nil }
    return min(600, max(80, n))
}

// What a page asks the shell through hopAsk, the handler with a reply. Anything else is refused.
enum Ask: Equatable {
    case login           // {"ask":"login"}: is Open at Login on, and can it be
    case setLogin(Bool)  // {"login":true} or {"login":false}
    case folder          // {"ask":"folder"}: the system's folder picker
    case update          // {"update":true}: Hop updates itself with the installer inside it, then quits

    init?(_ body: Any?) {
        guard let o = body as? [String: Any], o.count == 1 else { return nil }
        if let n = o["login"] as? NSNumber, CFGetTypeID(n) == CFBooleanGetTypeID() {  // true, not 1
            self = .setLogin(n.boolValue)
            return
        }
        if let n = o["update"] as? NSNumber, CFGetTypeID(n) == CFBooleanGetTypeID(), n.boolValue {  // true only
            self = .update
            return
        }
        switch o["ask"] as? String {
        case "login": self = .login
        case "folder": self = .folder
        default: return nil
        }
    }
}

// Update Hop (hop-mac/README.md, "Update Hop").
let couldNotUpdate = "Hop could not start the update."

// Why this Hop cannot update itself where it sits, or nil when it can: install.sh replaces <dir>/Hop.app.
func updateRefusal(inApplications: Bool, name: String, writable: Bool, dir: String) -> String? {
    if !inApplications { return "Move Hop to your Applications folder first, then update it." }
    if name != "Hop.app" { return "Rename this app to Hop, then update it." }
    if !writable { return "This account cannot change \(dir), so Hop cannot update itself there." }
    return nil
}

// The zoom of the window's page after one step in (+1) or out (-1), or back to actual size (0):
// whole tenths, from 50% to 300%.
func zoomAfter(_ zoom: Double, step: Int) -> Double {
    step == 0 ? 1 : min(max((zoom * 10).rounded() + Double(step), 5), 30) / 10
}

// The helper that updates Hop once this Hop has quit, run as /bin/sh -c updateScript hop-update
// <pid> <installer> <dir> <log>: $1 this Hop's pid, $2 the text of the installer inside this Hop, $3 the
// folder Hop sits in, $4 the log. $2 is the only code it runs, with open and the alert; the others are
// only data. It waits at most 60 seconds for Hop to quit.
let updateScript = #"""
n=0
while kill -0 "$1" 2>/dev/null; do
  n=$((n + 1))
  if [ "$n" -gt 120 ]; then echo "hop update: Hop did not quit, so nothing was changed"; exit 1; fi
  sleep 0.5
done
echo "hop update: Hop quit; its installer runs"
if ! HOP_INSTALL_DIR="$3" /bin/sh -c "$2" install.sh; then
  echo "hop update: the installer did not finish; the Hop that is there opens again"
  if [ -d "$3/Hop.app" ]; then open "$3/Hop.app"; fi
  osascript -e 'on run argv' -e 'display alert "Hop could not update itself." message ("The Hop you had is still there. What went wrong is in the log: " & item 1 of argv)' -e 'end run' "$4" >/dev/null 2>&1 || true
fi
"""#
