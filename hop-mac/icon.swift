import AppKit

// Draws the app icon into an iconset: "hop." in an italic serif on paper, the dot in the accent,
// in the rounded square of macOS. Usage: icon <out.iconset>
func rgb(_ hex: Int) -> NSColor {
    NSColor(srgbRed: CGFloat(hex >> 16 & 0xFF) / 255, green: CGFloat(hex >> 8 & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255, alpha: 1)
}

func draw(_ px: Int) -> Data {
    let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: px, pixelsHigh: px, bitsPerSample: 8,
                               samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
                               bytesPerRow: 0, bitsPerPixel: 0)!
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
    let s = CGFloat(px) / 1024
    // The macOS icon grid: an 824 square with rounded corners, inset 100 on a 1024 canvas.
    let square = NSRect(x: 100 * s, y: 100 * s, width: 824 * s, height: 824 * s)
    let shape = NSBezierPath(roundedRect: square, xRadius: 185 * s, yRadius: 185 * s)
    rgb(0xFBF7EF).setFill()
    shape.fill()
    rgb(0xE6DECD).setStroke()
    shape.lineWidth = max(1, 6 * s)
    shape.stroke()

    let size = 400 * s
    let serif = NSFont.systemFont(ofSize: size).fontDescriptor.withDesign(.serif)?.withSymbolicTraits(.italic)
    let font = serif.flatMap { NSFont(descriptor: $0, size: size) } ?? NSFont(name: "Georgia-Italic", size: size)!
    let text = NSMutableAttributedString(string: "hop", attributes: [.font: font, .foregroundColor: rgb(0x27211A)])
    text.append(NSAttributedString(string: ".", attributes: [.font: font, .foregroundColor: rgb(0xB04E26)]))
    let b = text.size()
    text.draw(at: NSPoint(x: square.midX - b.width / 2, y: square.midY - b.height / 2 + 20 * s))
    NSGraphicsContext.restoreGraphicsState()
    return rep.representation(using: .png, properties: [:])!
}

let out = URL(fileURLWithPath: CommandLine.arguments[1])
try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
for pt in [16, 32, 128, 256, 512] {
    try draw(pt).write(to: out.appendingPathComponent("icon_\(pt)x\(pt).png"))
    try draw(pt * 2).write(to: out.appendingPathComponent("icon_\(pt)x\(pt)@2x.png"))
}
