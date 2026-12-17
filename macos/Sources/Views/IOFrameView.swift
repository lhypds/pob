import AppKit
import SwiftUI

/// The remote frame in the window, while IO is not local: another Pob's view,
/// or the straightened camera picture. Drawn to fit the content area on black,
/// and clickable the way the web UI's view page is — a click lands where it
/// lands on the picture, scaled back into the remote's own pixels and handed
/// to the Go core, which carries it out on the remote and writes it into the
/// macro while recording.
///
/// With a relative mouse the window is a touchpad instead, the control page's:
/// dragging moves the remote's pointer by as much — scaled so that crossing the
/// picture crosses the remote's screen — a tap clicks wherever that pointer is,
/// and tapping then pressing again holds the button for a drag. The pointer to
/// watch is the remote's own, in the picture.
///
/// With the follow mouse the operator's own mouse is the remote's: over the
/// picture this side's pointer is hidden and the remote's is put wherever it
/// is, and a button goes down and up there as it does here — so a drag is
/// played as it is made.
struct IOFrameView: NSViewRepresentable {
    let image: CGImage?
    let sourceSize: CGSize
    let touchpad: Bool
    let follow: Bool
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
        nsView.touchpad = touchpad
        nsView.follow = follow
    }
}

final class IOFrameNSView: NSView {
    var onWidth: ((Int) -> Void)?
    var onInput: (([String: Any]) -> Void)?
    var touchpad = false {
        didSet {
            guard touchpad != oldValue else { return }
            endTouch()
            window?.invalidateCursorRects(for: self)
        }
    }
    var follow = false {
        didSet {
            guard follow != oldValue else { return }
            endTouch()
            lastFollowPoint = nil
            window?.invalidateCursorRects(for: self)
        }
    }

    // The follow mouse: where the remote's pointer was last put, and whether
    // its button is down for a press made here.
    private var lastFollowPoint: CGPoint?
    private var followHolding = false
    private var trackingArea: NSTrackingArea?
    /// No pointer at all: over the picture the remote's is the one to watch.
    private static let blankCursor = NSCursor(image: NSImage(size: NSSize(width: 1, height: 1)), hotSpot: .zero)

    // The touchpad's gesture — the control page's (server/public/pob.js),
    // played on a mouse: how far the press has travelled, a tap's click kept
    // back in case a second tap makes it a double-click or a drag, and whether
    // the remote's button is down for one.
    private var travelled = CGPoint.zero
    private var pendingClick: DispatchWorkItem?
    private var holding = false
    private var holdingSince = Date.distantPast
    /// What is under a whole remote pixel, owed to the next move.
    private var moveRest = CGPoint.zero
    private static let tapSlop: CGFloat = 6
    private static let doubleTapWindow: TimeInterval = 0.3

    private var image: CGImage?
    private var sourceSize = CGSize.zero
    private var lastWidth = 0

    /// Where the mouse went down, in remote pixels, and whether it has since
    /// travelled far enough to be a drag rather than a click.
    private var pressStart: CGPoint?
    private var dragging = false
    private static let dragThreshold: CGFloat = 4
    /// When the mouse went down, when it first moved off and when it last
    /// moved: the drag is played once let go, with the hold and the stay the
    /// person gave it, and written into a recording with them.
    private var pressedAt = Date.distantPast
    private var firstMovedAt: Date?
    private var lastMovedAt = Date.distantPast
    private var lastDragPoint: CGPoint?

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
        if follow {
            addCursorRect(bounds, cursor: .arrow)
            let rect = fitRect
            if !rect.isEmpty { addCursorRect(rect, cursor: Self.blankCursor) }
            return
        }
        addCursorRect(bounds, cursor: touchpad ? .arrow : .crosshair)
    }

    override func updateTrackingAreas() {
        if let trackingArea { removeTrackingArea(trackingArea) }
        let area = NSTrackingArea(rect: .zero,
                                  options: [.mouseMoved, .mouseEnteredAndExited, .activeAlways, .inVisibleRect],
                                  owner: self, userInfo: nil)
        addTrackingArea(area)
        trackingArea = area
        super.updateTrackingAreas()
    }

    /// The follow mouse: puts the remote's pointer where this one is over the
    /// picture, and hides this one there. Off the picture this one shows again
    /// and the remote's stays — unless the button is down, when it is kept to
    /// the picture's edge so a drag goes on to it.
    private func followTo(_ event: NSEvent) {
        let p = remotePoint(event, clamped: followHolding)
        if p == nil {
            NSCursor.arrow.set()
            return
        }
        Self.blankCursor.set()
        guard let p, p != lastFollowPoint else { return }
        lastFollowPoint = p
        send(["action": "follow", "x": p.x, "y": p.y])
    }

    override func mouseMoved(with event: NSEvent) {
        if follow { followTo(event) }
    }

    override func mouseExited(with event: NSEvent) {
        if follow, !followHolding { NSCursor.arrow.set() }
        super.mouseExited(with: event)
    }

    /// Remote pixels per point of mouse travel: the picture's scale, so
    /// crossing it crosses the remote's screen.
    private var touchpadScale: CGFloat {
        let rect = fitRect
        guard rect.width > 0, sourceSize.width > 0 else { return 1 }
        return sourceSize.width / rect.width
    }

    /// Sends a touchpad move, in whole remote pixels; the rest waits for the
    /// next one.
    private func moveBy(_ dx: CGFloat, _ dy: CGFloat) {
        let k = touchpadScale
        moveRest.x += dx * k
        moveRest.y += dy * k
        let sx = moveRest.x.rounded(.towardZero)
        let sy = moveRest.y.rounded(.towardZero)
        guard sx != 0 || sy != 0 else { return }
        moveRest.x -= sx
        moveRest.y -= sy
        send(["action": "move_by", "dx": sx, "dy": sy])
    }

    /// Lets go of whatever the touchpad holds: a held button is let go, or it
    /// would stay down on the remote, and a tap still waiting is dropped.
    private func endTouch() {
        if followHolding {
            followHolding = false
            send(["action": "release"])
        }
        pendingClick?.cancel()
        pendingClick = nil
        if holding {
            holding = false
            send(["action": "release"])
        }
        travelled = .zero
        moveRest = .zero
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil {
            endTouch()
            if let keyMonitor { NSEvent.removeMonitor(keyMonitor) }
            keyMonitor = nil
        }
        super.viewWillMove(toWindow: newWindow)
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard window != nil, keyMonitor == nil else { return }
        // Fullscreen and a hidden menu leave the window borderless, and a
        // borderless window never becomes key: its keys reach the app with no
        // window to go to, and would never get here. Taken on their way in
        // instead — only then, and only while no other window (the IO dialog,
        // a menu's) has the keys.
        keyMonitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown]) { [weak self] event in
            guard let self, let window = self.window, !window.styleMask.contains(.titled),
                  NSApp.keyWindow == nil || NSApp.keyWindow === window,
                  event.window == nil || event.window === window
            else { return event }
            self.keyDown(with: event)
            return nil
        }
    }

    private var keyMonitor: Any?

    func setFrame(_ image: CGImage?, sourceSize: CGSize) {
        let before = fitRect
        self.image = image
        self.sourceSize = sourceSize
        needsDisplay = true
        // The hidden pointer's rect is the picture's, which moves with its size.
        if follow, fitRect != before { window?.invalidateCursorRects(for: self) }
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
    /// the picture, unless clamped, when it is the nearest point on it.
    private func remotePoint(_ event: NSEvent, clamped: Bool = false) -> CGPoint? {
        let rect = fitRect
        guard !rect.isEmpty, sourceSize.width > 0, sourceSize.height > 0 else { return nil }
        var p = convert(event.locationInWindow, from: nil)
        if clamped {
            p.x = min(max(p.x, rect.minX), rect.maxX)
            p.y = min(max(p.y, rect.minY), rect.maxY)
        } else if !rect.contains(p) {
            return nil
        }
        return CGPoint(
            x: min(((p.x - rect.minX) / rect.width * sourceSize.width).rounded(), sourceSize.width - 1),
            y: min(((p.y - rect.minY) / rect.height * sourceSize.height).rounded(), sourceSize.height - 1)
        )
    }

    private func send(_ params: [String: Any]) {
        onInput?(params)
    }

    // MARK: Mouse

    override func mouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        // A borderless window's click does not bring the app forward on its
        // own, and the keys that follow go to the app in front.
        if !NSApp.isActive { NSApp.activate(ignoringOtherApps: true) }
        if follow {
            // The button goes down where the pointer is, which is first put
            // where this one is — a click that activated the window came
            // with no move before it.
            guard remotePoint(event) != nil, !followHolding else { return }
            followTo(event)
            followHolding = true
            send(["action": "press"])
            return
        }
        if touchpad {
            travelled = .zero
            moveRest = .zero
            // A press inside the double-tap window is the second half of a
            // double-tap: the click the first tap was owed becomes a press
            // held right away, so the grab is where the double-click was.
            if let click = pendingClick {
                click.cancel()
                pendingClick = nil
                holding = true
                holdingSince = Date()
                send(["action": "press"])
            }
            return
        }
        pressStart = remotePoint(event)
        dragging = false
        pressedAt = Date()
        firstMovedAt = nil
        lastDragPoint = pressStart
    }

    override func mouseDragged(with event: NSEvent) {
        if follow {
            followTo(event)
            return
        }
        if touchpad {
            travelled.x += event.deltaX
            travelled.y += event.deltaY
            // Wobble under a held, still-unmoved press is kept back: it may yet
            // end as a double-click, which the remote voids if the pointer
            // strays between the clicks.
            if holding, hypot(travelled.x, travelled.y) <= Self.tapSlop { return }
            moveBy(event.deltaX, event.deltaY)
            return
        }
        guard let start = pressStart, let p = remotePoint(event) else { return }
        if p != lastDragPoint {
            lastDragPoint = p
            lastMovedAt = Date()
            if firstMovedAt == nil { firstMovedAt = lastMovedAt }
        }
        if !dragging, hypot(p.x - start.x, p.y - start.y) >= Self.dragThreshold {
            dragging = true
        }
    }

    override func mouseUp(with event: NSEvent) {
        if follow {
            guard followHolding else { return }
            followTo(event)
            followHolding = false
            send(["action": "release"])
            if remotePoint(event) == nil { NSCursor.arrow.set() }
            return
        }
        if touchpad {
            let still = hypot(travelled.x, travelled.y) <= Self.tapSlop
            if holding {
                holding = false
                // Lifted quickly where it went down: a double-tap after all.
                // The button is still down, and the board lands a double-click
                // on a held button as up, down, up.
                let quick = Date().timeIntervalSince(holdingSince) < Self.doubleTapWindow
                send(["action": quick && still ? "double_click" : "release"])
                return
            }
            guard still else { return }
            // A tap: clicked once the double-tap window has passed without a
            // second one.
            let click = DispatchWorkItem { [weak self] in
                self?.pendingClick = nil
                self?.send(["action": "click"])
            }
            pendingClick = click
            DispatchQueue.main.asyncAfter(deadline: .now() + Self.doubleTapWindow, execute: click)
            return
        }
        defer { pressStart = nil; dragging = false }
        guard let start = pressStart else { return }
        let end = remotePoint(event) ?? start
        if dragging {
            let ms = { (from: Date, to: Date) in Int((to.timeIntervalSince(from) * 1000).rounded()) }
            send(["action": "drag_to", "fromX": start.x, "fromY": start.y, "x": end.x, "y": end.y,
                  "hold": ms(pressedAt, firstMovedAt ?? pressedAt), "stay": ms(lastMovedAt, Date())])
            return
        }
        // A double-click arrives as a second click with clickCount 2; the first
        // has already gone out as a click, which is what the machine saw too.
        send(["action": event.clickCount >= 2 ? "double_click" : "click", "x": end.x, "y": end.y])
    }

    override func rightMouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        if touchpad {
            send(["action": "right_click"])
            return
        }
        guard let p = remotePoint(event) else { return }
        send(["action": "right_click", "x": p.x, "y": p.y])
    }

    override func scrollWheel(with event: NSEvent) {
        // On the touchpad the scroll is wherever the remote's pointer is.
        let p = touchpad ? nil : remotePoint(event)
        guard touchpad || p != nil else { return }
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
        guard dx != 0 || dy != 0 else { return }
        if let p = scrollAt {
            send(["action": "scroll", "x": p.x, "y": p.y, "dx": dx, "dy": dy])
        } else {
            send(["action": "scroll", "dx": dx, "dy": dy])
        }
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
