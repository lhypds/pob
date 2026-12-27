import AppKit
import CoreGraphics

/// Tells the core when the person at the machine uses it.
///
/// Every Pob instance on a machine clicks with its one pointer and types into
/// its one focus, and so does the person sitting at it. They come first: the
/// core stops a macro that is operating the machine when they take it back,
/// and no instance starts operating until they have left it alone for a while
/// (`user_idle` in settings.json). This is where that starts — a
/// `user.input` notification for input Pob did not post.
///
/// What counts is a press: a mouse button, a key, a turn of the wheel. Moving
/// the pointer does not — a nudged mouse is not someone taking the machine
/// back, and the press that follows a move that was meant is on its way.
///
/// Global monitors see what goes to *other* applications, so pressing Pob's own
/// buttons says nothing here: starting a macro from the toolbar is not the
/// user getting in its way. They also see what Pob posts, and what another
/// instance posts, and those have to be left out or every instance would stop
/// at its own first click. An event that came from a device has no process
/// behind it; one that was posted carries the id of the process that posted it.
final class UserInputMonitor {
    private let report: () -> Void
    private var monitors: [Any] = []
    private var lastReport = Date.distantPast

    /// As often as the core is told. It writes a time down and compares it
    /// against seconds, so this only has to be well inside that.
    private static let reportEvery: TimeInterval = 0.25

    init(report: @escaping () -> Void) {
        self.report = report
    }

    deinit { stop() }

    func start() {
        guard monitors.isEmpty else { return }
        let presses: NSEvent.EventTypeMask = [.leftMouseDown, .rightMouseDown, .otherMouseDown, .scrollWheel]
        if let m = NSEvent.addGlobalMonitorForEvents(matching: presses, handler: { [weak self] event in
            self?.handle(event)
        }) {
            monitors.append(m)
        }
        // Keys arrive only once the app is trusted for Accessibility, which it
        // has to be before it can post a click at all.
        if let m = NSEvent.addGlobalMonitorForEvents(matching: .keyDown, handler: { [weak self] event in
            self?.handle(event)
        }) {
            monitors.append(m)
        }
    }

    func stop() {
        for m in monitors { NSEvent.removeMonitor(m) }
        monitors.removeAll()
    }

    private func handle(_ event: NSEvent) {
        guard Self.cameFromADevice(event) else { return }
        let now = Date()
        guard now.timeIntervalSince(lastReport) >= Self.reportEvery else { return }
        lastReport = now
        report()
    }

    /// Whether a person made this event rather than a program. A posted event
    /// names its poster — Pob, another Pob instance, any other automation —
    /// and a device's names nobody.
    static func cameFromADevice(_ event: NSEvent) -> Bool {
        guard let cg = event.cgEvent else { return true }
        return cg.getIntegerValueField(.eventSourceUnixProcessID) == 0
    }
}
