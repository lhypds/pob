import AppKit

/// The window's drop shadow, drawn by Pob instead of by the system so that it
/// stops at the frame's outer edge.
///
/// The system's shadow on a titled window comes with a hairline that lands just
/// inside the frame. On an ordinary window that is a rim around the window's
/// own content; on Pob it is a line down the left, right and bottom of a hole,
/// drawn over somebody else's desktop. There is no asking for one without the
/// other, so the system's shadow is off (see PobInstance.attach) and this child
/// window stands in for it: a shadow cast by the frame's shape, clipped to
/// everything that is *not* the frame.
///
/// It never takes a click and never becomes key. It sits above its parent
/// rather than below, which costs nothing — over the frame it is empty — and
/// keeps it out of the screenshots, which are taken of what lies below Pob.
final class OuterShadowWindow: NSWindow {
    /// How far the window reaches past the frame on every side: the blur and
    /// the offset together, with room to spare.
    static let margin: CGFloat = 48

    init() {
        super.init(contentRect: .zero, styleMask: [.borderless], backing: .buffered, defer: true)
        isOpaque = false
        backgroundColor = .clear
        hasShadow = false
        ignoresMouseEvents = true
        isReleasedWhenClosed = false
        isExcludedFromWindowsMenu = true
        isRestorable = false
        animationBehavior = .none
        contentView = OuterShadowView()
    }

    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }

    /// Wherever it is asked to be. AppKit keeps a window's top edge under the
    /// menu bar, and this one's top edge is a margin above its parent's: with
    /// Pob near the top of the screen the shadow was pushed down by what did
    /// not fit, and stayed that far off — its hole no longer on the frame, the
    /// shadow's edge across the bottom of the window — wherever Pob went next.
    override func constrainFrameRect(_ frameRect: NSRect, to _: NSScreen?) -> NSRect {
        frameRect
    }

    /// Puts the shadow around `parent` as it stands now. A child window follows
    /// its parent's moves by itself, but not its size.
    func fit(to parent: NSWindow) {
        let frame = parent.frame.insetBy(dx: -Self.margin, dy: -Self.margin)
        if self.frame != frame { setFrame(frame, display: true) }
        if self.parent !== parent { parent.addChildWindow(self, ordered: .above) }
    }

    func detach() {
        parent?.removeChildWindow(self)
        orderOut(nil)
    }
}

private final class OuterShadowView: NSView {
    override var isOpaque: Bool { false }

    override func draw(_: NSRect) {
        guard let ctx = NSGraphicsContext.current?.cgContext else { return }
        let hole = bounds.insetBy(dx: OuterShadowWindow.margin, dy: OuterShadowWindow.margin)
        guard hole.width > 0, hole.height > 0 else { return }

        // Everything but the frame. The hole follows the frame's rounded
        // corners, or the square corner of a plain rectangle would leave a
        // notch of bare desktop at each one. Its radius is a point *under* the
        // frame's: a hole a hair too big leaves a sliver nobody can see, and a
        // hole a hair too small puts shadow back inside the frame, which is the
        // one thing this window exists to prevent.
        let radius = Self.frameCornerRadius
        ctx.addRect(bounds)
        ctx.addPath(CGPath(roundedRect: hole, cornerWidth: radius - 1, cornerHeight: radius - 1, transform: nil))
        ctx.clip(using: .evenOdd)

        // The caster is the frame's shape, and is itself clipped away — only
        // what it throws outside is left.
        ctx.setShadow(offset: CGSize(width: 0, height: -10), blur: 28,
                      color: NSColor.black.withAlphaComponent(0.3).cgColor)
        ctx.setFillColor(NSColor.black.cgColor)
        ctx.addPath(CGPath(roundedRect: hole, cornerWidth: radius, cornerHeight: radius, transform: nil))
        ctx.fillPath()
    }

    /// The radius of a titled window's corners, which AppKit does not hand
    /// out. 13pt is measured off this window on macOS 26; 10pt is what windows
    /// had from Big Sur until then.
    private static var frameCornerRadius: CGFloat {
        if #available(macOS 26.0, *) { return 13 }
        return 10
    }
}
