import AppKit
import SwiftUI

/// The remote frame in the window, while IO is not local: another Pob's view,
/// or the straightened camera picture. Drawn to fit the content area on black,
/// and clickable the way the web UI's view page is — a click lands where it
/// lands on the picture, scaled back into the remote's own pixels and handed
/// to the Go core, which carries it out on the remote and writes it into the
/// macro while recording.
struct IOFrameView: NSViewRepresentable {
    let image: CGImage?
    let sourceSize: CGSize
    /// Told how wide the view is in device pixels whenever that changes, so
    /// the core sends frames no bigger than can be shown.
    let onWidth: (Int) -> Void
    let onInput: ([String: Any]) -> Void

    func makeNSView(context _: Context) -> IOFrameNSView {
        let view = IOFrameNSView()
        view.onWidth = onWidth
        view.onInput = onInput
        return view
    }

    func updateNSView(_ nsView: IOFrameNSView, context _: Context) {
        nsView.onWidth = onWidth
        nsView.onInput = onInput
        nsView.setFrame(image, sourceSize: sourceSize)
    }
}

final class IOFrameNSView: NSView {
    var onWidth: ((Int) -> Void)?
    var onInput: (([String: Any]) -> Void)?

    private var image: CGImage?
    private var sourceSize = CGSize.zero
    private var lastWidth = 0

    /// Where the mouse went down, in remote pixels, and whether it has since
    /// travelled far enough to be a drag rather than a click.
    private var pressStart: CGPoint?
    private var dragging = false
    private static let dragThreshold: CGFloat = 4

    /// Scroll is coalesced: a trackpad sends dozens of tiny deltas a second,
    /// and each would be a request to the remote.
    private var scrollDX: CGFloat = 0
    private var scrollDY: CGFloat = 0
    private var scrollAt: CGPoint?
    private var scrollTimer: Timer?

    override var isFlipped: Bool { true }
    override var acceptsFirstResponder: Bool { true }
    override func acceptsFirstMouse(for _: NSEvent?) -> Bool { true }

    override func resetCursorRects() {
        addCursorRect(bounds, cursor: .crosshair)
    }

    func setFrame(_ image: CGImage?, sourceSize: CGSize) {
        self.image = image
        self.sourceSize = sourceSize
        needsDisplay = true
    }

    override func layout() {
        super.layout()
        let scale = window?.backingScaleFactor ?? 2
        let width = Int(bounds.width * scale)
        if width > 0, width != lastWidth {
            lastWidth = width
            onWidth?(width)
        }
    }

    /// The box the picture is drawn in: as big as fits, centred.
    private var fitRect: CGRect {
        guard let image, image.width > 0, image.height > 0, bounds.width > 0, bounds.height > 0 else { return .zero }
        let aspect = CGFloat(image.width) / CGFloat(image.height)
        var w = bounds.width
        var h = w / aspect
        if h > bounds.height {
            h = bounds.height
            w = h * aspect
        }
        return CGRect(x: (bounds.width - w) / 2, y: (bounds.height - h) / 2, width: w, height: h)
    }

    override func draw(_: NSRect) {
        guard let ctx = NSGraphicsContext.current?.cgContext else { return }
        ctx.setFillColor(CGColor(gray: 0, alpha: 1))
        ctx.fill(bounds)
        guard let image else { return }
        let rect = fitRect
        // The view is flipped for the maths above; CoreGraphics draws images
        // the other way up, so flip back for the one call that cares.
        ctx.saveGState()
        ctx.translateBy(x: 0, y: bounds.height)
        ctx.scaleBy(x: 1, y: -1)
        ctx.interpolationQuality = .medium
        ctx.draw(image, in: CGRect(x: rect.minX, y: bounds.height - rect.maxY, width: rect.width, height: rect.height))
        ctx.restoreGState()
    }

    /// A point in the view, as a position in the remote's pixels — or nil off
    /// the picture.
    private func remotePoint(_ event: NSEvent) -> CGPoint? {
        let rect = fitRect
        guard !rect.isEmpty, sourceSize.width > 0, sourceSize.height > 0 else { return nil }
        let p = convert(event.locationInWindow, from: nil)
        guard rect.contains(p) else { return nil }
        return CGPoint(
            x: ((p.x - rect.minX) / rect.width * sourceSize.width).rounded(),
            y: ((p.y - rect.minY) / rect.height * sourceSize.height).rounded()
        )
    }

    private func send(_ params: [String: Any]) {
        onInput?(params)
    }

    // MARK: Mouse

    override func mouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        pressStart = remotePoint(event)
        dragging = false
    }

    override func mouseDragged(with event: NSEvent) {
        guard let start = pressStart, let p = remotePoint(event) else { return }
        if !dragging, hypot(p.x - start.x, p.y - start.y) >= Self.dragThreshold {
            dragging = true
        }
    }

    override func mouseUp(with event: NSEvent) {
        defer { pressStart = nil; dragging = false }
        guard let start = pressStart else { return }
        let end = remotePoint(event) ?? start
        if dragging {
            send(["action": "drag_to", "fromX": start.x, "fromY": start.y, "x": end.x, "y": end.y])
            return
        }
        // A double-click arrives as a second click with clickCount 2; the first
        // has already gone out as a click, which is what the machine saw too.
        send(["action": event.clickCount >= 2 ? "double_click" : "click", "x": end.x, "y": end.y])
    }

    override func rightMouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        guard let p = remotePoint(event) else { return }
        send(["action": "right_click", "x": p.x, "y": p.y])
    }

    override func scrollWheel(with event: NSEvent) {
        guard let p = remotePoint(event) else { return }
        // Lines from a wheel are worth a notch each — the Pob server's 40 px;
        // a trackpad's precise deltas are already pixels.
        let unit: CGFloat = event.hasPreciseScrollingDeltas ? 1 : 40
        scrollDX += event.scrollingDeltaX * unit
        // Up on the wheel is up on the screen; Pob counts down as positive.
        scrollDY -= event.scrollingDeltaY * unit
        scrollAt = p
        if scrollTimer == nil {
            scrollTimer = Timer.scheduledTimer(withTimeInterval: 0.08, repeats: false) { [weak self] _ in
                self?.flushScroll()
            }
        }
    }

    private func flushScroll() {
        scrollTimer = nil
        let dx = scrollDX.rounded()
        let dy = scrollDY.rounded()
        scrollDX = 0
        scrollDY = 0
        guard dx != 0 || dy != 0, let p = scrollAt else { return }
        send(["action": "scroll", "x": p.x, "y": p.y, "dx": dx, "dy": dy])
    }

    // MARK: Keyboard

    /// Keys go to the remote while the frame has focus: a character is typed,
    /// anything else — arrows, return, a shortcut — is pressed by name, in the
    /// vocabulary Pob's keyPress takes. The names are the ones MouseService
    /// resolves on the way back out, so a key pressed here on a Pob target is
    /// the same key there.
    /// A ⌘ shortcut is offered here before the menu bar sees it. While the
    /// frame has focus it belongs to the remote, so it is taken here: left to
    /// the Edit menu, ⌘C, ⌘V and the rest would stop at an item that has
    /// nothing to act on and never be sent.
    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        guard event.type == .keyDown, window?.firstResponder === self,
              event.modifierFlags.contains(.command) else {
            return super.performKeyEquivalent(with: event)
        }
        keyDown(with: event)
        return true
    }

    override func keyDown(with event: NSEvent) {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        var mods: [String] = []
        if flags.contains(.control) { mods.append("ctrl") }
        if flags.contains(.option) { mods.append("alt") }
        if flags.contains(.shift) { mods.append("shift") }
        if flags.contains(.command) { mods.append("cmd") }

        if let name = Self.keyNames[event.keyCode] {
            send(["action": "key", "key": (mods + [name]).joined(separator: "+")])
            return
        }
        let plain = flags.subtracting(.shift).isEmpty
        if plain, let text = event.characters, !text.isEmpty,
           text.unicodeScalars.allSatisfy({ $0.value >= 0x20 && $0.value != 0x7F })
        {
            send(["action": "type", "text": text])
            return
        }
        // A shortcut: the key as a letter, so cmd+c is cmd+c whatever shift did.
        if let letter = event.charactersIgnoringModifiers?.lowercased(), letter.count == 1 {
            send(["action": "key", "key": (mods + [letter]).joined(separator: "+")])
        }
    }

    /// Virtual key codes to Pob's key names — the keys that are not characters.
    private static let keyNames: [UInt16: String] = [
        0x24: "return", 0x4C: "return", 0x30: "tab", 0x31: "space",
        0x33: "backspace", 0x75: "forwarddelete", 0x35: "escape",
        0x7B: "left", 0x7C: "right", 0x7D: "down", 0x7E: "up",
        0x73: "home", 0x77: "end", 0x74: "pageup", 0x79: "pagedown",
        0x72: "insert", 0x39: "capslock",
        0x7A: "f1", 0x78: "f2", 0x63: "f3", 0x76: "f4", 0x60: "f5", 0x61: "f6",
        0x62: "f7", 0x64: "f8", 0x65: "f9", 0x6D: "f10", 0x67: "f11", 0x6F: "f12",
    ]
}
