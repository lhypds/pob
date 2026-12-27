import AppKit
import Combine

/// The running Pob instance: its ~/.pob/<instance>/ directory, the machine's
/// settings.json, Go core child process and virtual cursor. Created by
/// ContentView as a @StateObject, so its lifetime is the window's lifetime —
/// closing the window releases the instance, which stops its pob-core.
final class PobInstance: NSObject, ObservableObject {
    /// The live instance (weak), for the app-wide mouse-move monitors
    /// (click-through) and shutdown on app termination. A table rather than a
    /// single reference because SwiftUI can hold a replaced @StateObject
    /// briefly, and a stale one must not be the one the monitors drive.
    private static let registry = NSHashTable<PobInstance>.weakObjects()
    static var all: [PobInstance] { registry.allObjects }

    let settings: SettingsService
    let mouse: MouseService
    let bridge: CoreBridge
    let recorder: UserMacroRecorder
    /// Tells the core when the person at the machine uses it; started with
    /// the core it reports to.
    private var userInput: UserInputMonitor?
    let carry: CarryService

    private(set) weak var window: NSWindow?
    private var clickThroughEnabled = false
    /// Whether the window shows a remote frame (IO in pob or hardware mode):
    /// a picture to click on, with nothing behind it to pass a click to.
    private var showsRemote = false
    private var clickThroughPoll: Timer?
    /// True while MouseService is posting an automation burst at the app below,
    /// during which the click-through decision below is suspended — see
    /// setAutomationPassThrough.
    private var automationPassThrough = false
    private var windowObservers: [NSObjectProtocol] = []

    /// Whether the window is covering the whole display right now. Starts as
    /// the run was asked for (AppOptions.fullscreen) and follows the toolbar's
    /// Fullscreen button and the dot from there — see setFullscreen.
    private(set) var isFullscreen = AppOptions.fullscreen

    override init() {
        let settings = SettingsService()
        let mouse = MouseService()
        self.settings = settings
        self.mouse = mouse
        bridge = CoreBridge(settings: settings, mouse: mouse)
        recorder = UserMacroRecorder(settings: settings)
        carry = CarryService()
        super.init()
        PobInstance.registry.add(self)

        // SwiftUI builds this scene before the app delegate can refuse a
        // second launch, so the refusal has to be honoured here too: without
        // the machine's instance lock, starting a core would leave a
        // pob-core, a control port and a claim on the server port behind for
        // the few moments before the app quits.
        guard SettingsService.holdsInstanceLock else { return }
        bridge.start()
        let monitor = UserInputMonitor { [weak bridge] in bridge?.userInput() }
        monitor.start()
        userInput = monitor
    }

    deinit {
        clickThroughPoll?.invalidate()
        for observer in windowObservers {
            NotificationCenter.default.removeObserver(observer)
        }
        bridge.stop()
    }

    func shutdown() {
        userInput?.stop()
        clickThroughPoll?.invalidate()
        clickThroughPoll = nil
        carry.setEnabled(false)
        bridge.stop()
    }

    // MARK: - Window

    /// Called once the SwiftUI window hosting this instance's ContentView
    /// exists: applies the overlay styling (previously done by AppDelegate
    /// for the single window) and restores the saved frame from this
    /// instance's instance.json.
    func attach(window: NSWindow) {
        guard self.window !== window else { return }
        self.window = window
        mouse.window = window
        bridge.window = window
        recorder.window = window
        mouse.holdClickThrough = { [weak self] posting in
            self?.setAutomationPassThrough(posting)
        }

        window.isOpaque = false
        window.backgroundColor = NSColor.clear
        window.titlebarAppearsTransparent = false
        window.titleVisibility = .hidden
        window.title = "Pob \(AppDelegate.version)"
        window.toolbarStyle = .unifiedCompact
        window.titlebarSeparatorStyle = .none
        installTitlebarBacking(on: window)
        hideFrameBackground(on: window)
        // The system's shadow is off, with the menu showing or not. On a titled
        // window it is also where the hairline just inside the frame comes
        // from, and down the left, right and bottom edges that line is a border
        // drawn around a hole: it frames the desktop underneath as if it were
        // Pob's own content. The shadow outside the frame is drawn by Pob
        // instead — see OuterShadowWindow and updateOuterShadow.
        window.hasShadow = false

        if isFullscreen {
            applyFullscreenStyle(to: window)
        } else {
            window.styleMask.insert(.resizable)
            window.styleMask.insert(.miniaturizable)
            window.styleMask.insert(.closable)
            window.level = .floating
        }
        window.ignoresMouseEvents = false
        // Without this the window never receives mouseMoved while it is key,
        // so the local monitor below could not keep the click-through state
        // current over the window's own live areas.
        window.acceptsMouseMovedEvents = true
        // macOS remembers the app's window set at quit (per bundle id) and
        // recreates it on the next launch. Opt out: always start with exactly
        // one window, whatever the last run left behind.
        window.isRestorable = false

        if isFullscreen {
            window.setFrame(fullscreenFrame(for: window), display: true)
        } else if let savedFrame = settings.getWindowFrame() {
            window.setFrame(savedFrame, display: true)
        } else {
            window.setFrame(startingFrame(for: window), display: true)
            window.center()
        }

        // After the frame is restored, so the first drag is measured from where
        // the window actually starts rather than from wherever SwiftUI first
        // put it. A fullscreen window is never dragged — there is no titlebar
        // to take hold of — so nothing is carried under it until it leaves
        // fullscreen, which attaches it then.
        if !isFullscreen {
            carry.attach(window: window)
        }

        // Observe rather than replace window.delegate: the delegate belongs
        // to SwiftUI's WindowGroup scene bookkeeping, and stealing it makes
        // SwiftUI lose track of its windows and open spurious extra ones on
        // app activation.
        let nc = NotificationCenter.default
        for observer in windowObservers {
            nc.removeObserver(observer)
        }
        windowObservers = [
            nc.addObserver(forName: NSWindow.didMoveNotification, object: window, queue: .main) { [weak self] _ in
                // First: the window below is carried by the frame's delta, and
                // saving or remapping in front of it only widens the gap
                // between the frame and what it is holding.
                self?.carry.windowDidMove()
                self?.saveWindowFrame()
                self?.bridge.windowGeometryChanged()
                // A child window follows its parent on its own; this is for
                // the one time it does not, so a shadow that slipped is put
                // back by the next move rather than left where it is.
                self?.updateOuterShadow()
            },
            // The frame restyles itself as the window takes and gives up key,
            // which is exactly when the line under the toolbar shows.
            nc.addObserver(forName: NSWindow.didBecomeKeyNotification, object: window, queue: .main) { [weak self] _ in
                self?.hideFrameBackground(on: window)
            },
            nc.addObserver(forName: NSWindow.didResignKeyNotification, object: window, queue: .main) { [weak self] _ in
                self?.hideFrameBackground(on: window)
            },
            nc.addObserver(forName: NSWindow.didResizeNotification, object: window, queue: .main) { [weak self] _ in
                self?.updateOuterShadow()
            },
            nc.addObserver(forName: NSWindow.didEndLiveResizeNotification, object: window, queue: .main) { [weak self] _ in
                self?.saveWindowFrame()
                self?.bridge.windowGeometryChanged()
            },
            // SwiftUI can keep the window's scene state (and thus this
            // object) alive after close, so stop the Go core explicitly
            // rather than relying on deinit.
            nc.addObserver(forName: NSWindow.willCloseNotification, object: window, queue: .main) { [weak self] _ in
                self?.outerShadow.detach()
                self?.shutdown()
            },
        ]
        updateOuterShadow()

        // Seed the pixel→screen mapping and the box the cursor is held inside
        // from the window as it stands, so both are right before the first
        // screenshot rather than only after it.
        bridge.windowGeometryChanged()

        window.standardWindowButton(.closeButton)?.isEnabled = true
        window.standardWindowButton(.miniaturizeButton)?.isEnabled = true
        window.standardWindowButton(.zoomButton)?.isEnabled = true

        // The lock comes back with the frame. The view owns it from here on —
        // it is applied again as the window is attached because the window can
        // arrive after the view has already read the saved state, and a window
        // restored to a locked instance must not be resizable in between. Last,
        // so it is the same order the view's own lock takes: the window set up
        // first, then held to its size.
        //
        // Nothing to apply in fullscreen: the frame is the display, and it is
        // already held there by having no way to move or resize it.
        if !isFullscreen, settings.getWindowLocked() {
            window.styleMask.remove(.resizable)
            carry.setEnabled(true)
        }

        updateClickThroughPolling()
        updateIgnoresMouseEvents()
    }

    // MARK: - Shadow

    private let outerShadow = OuterShadowWindow()

    /// Shows Pob's own shadow around the frame, or takes it away: there is one
    /// while the window has a titlebar, and none with the menu hidden or in
    /// fullscreen, where nothing of Pob's is meant to be on the screen.
    private func updateOuterShadow() {
        guard let window else { return }
        if isMenuHidden || isFullscreen {
            outerShadow.detach()
        } else {
            outerShadow.fit(to: window)
        }
    }

    // MARK: - Fullscreen

    /// The fullscreen overlay: the whole display, with nothing of Pob's own
    /// drawn on it.
    ///
    /// Borderless rather than a titlebar hidden by other means, because the
    /// titlebar is also what `contentLayoutRect` is measured against — the area
    /// a screenshot covers, and the box the virtual cursor lives in. With no
    /// titlebar at all the window's content *is* the display, which is what a
    /// fullscreen Pob is for. The toolbar is kept aside rather than dropped,
    /// for the same reason a hidden menu keeps it: AppKit takes it off a window
    /// that stops being titled, and SwiftUI never puts it back.
    ///
    /// The level clears the menu bar (`.mainMenu`, 24) and the Dock (20), so
    /// "the whole display" includes the two strips a zoomed window leaves
    /// alone. It joins every Space and stays out of macOS's own full-screen
    /// mode, which would put it on a Space of its own with nothing underneath.
    private func applyFullscreenStyle(to window: NSWindow) {
        if let toolbar = window.toolbar { hiddenToolbar = toolbar }
        window.styleMask = [.borderless]
        window.toolbar = nil
        window.isMovable = false
        window.level = NSWindow.Level(rawValue: NSWindow.Level.mainMenu.rawValue + 1)
        window.collectionBehavior = [.canJoinAllSpaces, .stationary, .fullScreenNone]
        window.hasShadow = false
    }

    /// Where the window stood before it went fullscreen, to put it back there.
    /// Nil for a run that started fullscreen — the saved frame stands in.
    private var windowedFrame: NSRect?

    /// Takes the window to the whole display and back — the toolbar's
    /// Fullscreen button one way, the dot the other.
    ///
    /// Written to instance.json as it changes, so the next launch comes back
    /// fullscreen or not as this one was left. The frame saved is still the
    /// windowed one, so leaving fullscreen then lands where the window was.
    func setFullscreen(_ on: Bool) {
        guard let window, on != isFullscreen else { return }
        settings.saveFullscreen(on)
        // The menu has to be back first: a hidden menu is already borderless
        // and holding the toolbar, and the two would both claim to restore it.
        if on, isMenuHidden { setMenuHidden(false) }

        if on {
            windowedFrame = window.frame
            isFullscreen = true
            carry.setEnabled(false)
            applyFullscreenStyle(to: window)
            window.setFrame(fullscreenFrame(for: window), display: true)
        } else {
            isFullscreen = false
            let frame = windowedFrame ?? settings.getWindowFrame()
            windowedFrame = nil
            restoreTitlebar(on: window)
            window.styleMask.insert(.resizable)
            window.isMovable = true
            window.level = .floating
            window.collectionBehavior = []
            if let frame {
                window.setFrame(frame, display: true)
            } else {
                window.setFrame(startingFrame(for: window), display: true)
                window.center()
            }
            carry.attach(window: window)
        }

        window.isOpaque = false
        window.backgroundColor = NSColor.clear
        window.hasShadow = false
        window.invalidateShadow()
        updateOuterShadow()

        bridge.windowGeometryChanged()
        updateClickThroughPolling()
        updateIgnoresMouseEvents()
    }

    /// The display the window came up on, whole: `frame` rather than
    /// `visibleFrame`, which stops short of the menu bar and the Dock.
    private func fullscreenFrame(for window: NSWindow) -> NSRect {
        let screen = window.screen ?? NSScreen.main ?? NSScreen.screens.first
        return screen?.frame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
    }

    /// What a brand new instance opens at, before it has a frame of its own.
    ///
    /// 1024×768 rather than something smaller, because the frame is the screen
    /// as far as a macro is concerned: every coordinate a macro holds is a
    /// position inside it, and a frame that has to be dragged bigger before the
    /// first macro is recorded is a frame whose coordinates were all written
    /// against a size nobody meant. It is also exactly the microVM's screen
    /// (see vm/msb/run.sh), so an instance recorded here is an instance that
    /// fits when the same ~/.pob is copied into the guest.
    ///
    /// The same size on all three shells — the Windows and X11 halves are in
    /// win/src/App.xaml.cs and linux-x11/src/main.c.
    private static let startingSize = NSSize(width: 1024, height: 768)

    /// That size, less whatever of it this display has not got. A default big
    /// enough to hang off the screen would be a window with its titlebar out of
    /// reach on the machines that can least afford it.
    private func startingFrame(for window: NSWindow) -> NSRect {
        let screen = window.screen ?? NSScreen.main ?? NSScreen.screens.first
        let room = screen?.visibleFrame.size ?? Self.startingSize
        return NSRect(x: 0, y: 0,
                      width: min(Self.startingSize.width, room.width),
                      height: min(Self.startingSize.height, room.height))
    }

    // MARK: - Hidden menu

    /// Where the dot a hidden menu leaves behind sits, and how big it is —
    /// shared by the view that draws it (ContentView) and the click-through
    /// decision that has to keep those pixels live. Its center is `inset` from
    /// the content's top-right corner; `hit` is the box that takes the click,
    /// which is a good deal wider than the dot — it is small on purpose, and
    /// the window is dragged by it as well as pressed.
    enum MenuDot {
        static let inset: CGFloat = 14
        /// Fullscreen over a hardware frame: the webcam is on, and macOS draws
        /// its green camera-in-use dot over the display's top-right corner.
        /// Nudged down and left a touch so that dot covers this one whole,
        /// rather than the corner wearing two dots side by side. Nothing else
        /// reads this position: a remote fullscreen window takes every click.
        static let cameraInset: CGFloat = 16
        static let diameter: CGFloat = 5
        static let hit: CGFloat = 20
    }

    private(set) var isMenuHidden = false

    /// The titlebar the window was wearing when the menu went away: what the
    /// frame gives up on the way out and takes back on the way in.
    private var hiddenTitlebarHeight: CGFloat = 0

    /// The toolbar itself, held for as long as the menu is hidden.
    ///
    /// AppKit takes the toolbar off a window the moment it stops being titled —
    /// `window.toolbar` is nil on the other side of the flip — and SwiftUI does
    /// not put its own back. Without this, what comes back with the titlebar is
    /// an empty strip, and every button on it is gone for the rest of the run.
    private var hiddenToolbar: NSToolbar?

    /// Takes the titlebar off the window — toolbar, title and window buttons
    /// with it — and puts it back.
    ///
    /// The frame gives up exactly the titlebar it was wearing, so the content
    /// stands over the same pixels it did a moment before: the content is what a
    /// screenshot is of and what every click is aimed through, and a macro
    /// recorded before the menu went away still lands where it was aimed.
    ///
    /// The mode belongs to the run rather than to the instance — nothing is
    /// written to instance.json, so the next launch comes up with its toolbar.
    /// A window that opened with nothing on it but a dot would be a window whose
    /// only way back was a dot nobody was told about.
    func setMenuHidden(_ hidden: Bool) {
        guard let window, !isFullscreen, hidden != isMenuHidden else { return }
        isMenuHidden = hidden

        if hidden {
            let contentInScreen = window.convertToScreen(window.contentLayoutRect)
            hiddenTitlebarHeight = window.frame.height - contentInScreen.height
            hiddenToolbar = window.toolbar
            // Not resizable: a borderless window has no frame to take hold of,
            // so an edge kept live would be an edge that swallows the clicks
            // meant for the application below and resizes nothing. The lock's
            // half of the mask comes back with the titlebar — the view's
            // updateWindowLock runs again the moment this returns.
            window.styleMask = [.borderless]
            window.setFrame(contentInScreen, display: true)
        } else {
            var frame = window.frame
            frame.size.height += hiddenTitlebarHeight
            restoreTitlebar(on: window)
            // Last: the frame is only right once the titlebar it makes room for
            // is the one that will be there.
            window.setFrame(frame, display: true)
        }

        // AppKit rebuilds the theme frame when styleMask changes. Keep its
        // backing transparent on both sides of that rebuild, or the same 20%
        // overlay color is composited over a different window background and
        // visibly changes when the menu is hidden or restored.
        window.isOpaque = false
        window.backgroundColor = NSColor.clear

        // The window's own drop shadow, off for as long as the menu is — this
        // is what made the wash go darker the moment the menu was hidden.
        //
        // A titled window's shadow belongs to its frame and is drawn around it,
        // so none of it lands on what the frame holds. Take the frame away and
        // the shadow is taken from the window's alpha instead, and drawn behind
        // the whole window — behind a content area that is 20% gray over
        // nothing, which lets most of it through. Same wash, same application
        // underneath, and both read as having gone darker. Measured against a
        // white window: hiding the menu cost the content area about 3% of its
        // brightness, and switching the shadow off with it leaves the two
        // sides identical.
        //
        // The X11 shell asks its compositor for the same thing and for the same
        // reason — see disable_compositor_shadow in linux-x11/src/main.c. An
        // overlay that is a hole punched over somebody else's desktop has no
        // business casting a shadow into the hole.
        //
        // The system's shadow is off with the menu showing too (see
        // attach(window:)), so this only has to hold it off across the
        // styleMask change; what comes and goes with the menu is Pob's own
        // shadow, which is drawn outside the frame and nowhere else.
        window.hasShadow = false
        window.invalidateShadow()
        updateOuterShadow()

        // The frame moved even though the content did not, and the two are
        // measured against each other everywhere downstream.
        bridge.windowGeometryChanged()
        updateIgnoresMouseEvents()
    }

    /// Puts back the titlebar a hidden menu or fullscreen took off. A titlebar
    /// rebuilt from a styleMask comes back with none of the styling
    /// attach(window:) gave the first one — the toolbar least of all, which is
    /// why it was kept.
    private func restoreTitlebar(on window: NSWindow) {
        window.styleMask = [.titled, .closable, .miniaturizable]
        window.titlebarAppearsTransparent = false
        window.titleVisibility = .hidden
        window.title = "Pob \(AppDelegate.version)"
        window.toolbar = hiddenToolbar
        hiddenToolbar = nil
        window.toolbarStyle = .unifiedCompact
        window.toolbar?.isVisible = true
        window.titlebarSeparatorStyle = .none
        installTitlebarBacking(on: window)
        hideFrameBackground(on: window)
    }

    /// Gives the titlebar a solid fill of its own.
    ///
    /// A titlebar has no colour: what shows in it is the window's background,
    /// and this window's background is clear, because the content below has to
    /// be a hole onto the desktop. Left at that, the toolbar is a strip of glass
    /// with whatever is behind the window showing through its buttons. Only the
    /// content is meant to be seen through, so the strip gets the fill an
    /// ordinary window would have had there.
    ///
    /// The titlebar is rebuilt whenever the styleMask is — a hidden menu and
    /// fullscreen both take it off — so this is asked for again each time it
    /// comes back, and does nothing when the fill is already in place.
    private func installTitlebarBacking(on window: NSWindow) {
        guard let titlebar = window.standardWindowButton(.closeButton)?.superview,
              !titlebar.subviews.contains(where: { $0 is TitlebarBackingView }) else { return }
        let backing = TitlebarBackingView(frame: titlebar.bounds)
        backing.autoresizingMask = [.width, .height]
        titlebar.addSubview(backing, positioned: .below, relativeTo: nil)
    }

    /// Takes away the line under the toolbar.
    ///
    /// `titlebarSeparatorStyle = .none` is the documented way to ask, and is
    /// asked, but it is not where this line comes from: while the window is key
    /// the frame's own background layer draws a hairline and a soft edge just
    /// below the titlebar, onto the top of the content. Over a window's own
    /// content that is a divider; here it is one more border on the hole. The
    /// layer has nothing else to show — the window's background is clear — so
    /// it is hidden whole. It is found by its class name because AppKit gives
    /// it no other handle, and when a future AppKit names it differently this
    /// does nothing and the line is simply back.
    ///
    /// That is one of two. The other is the titlebar's own: while the window is
    /// key AppKit hangs a one-point strip off the bottom of the titlebar's
    /// container — a hairline and a soft edge again, `.none` notwithstanding —
    /// and takes it away when key goes. It is why the line turned up the moment
    /// the window was dragged: taking hold of the titlebar is what makes the
    /// window key. The strip sits just *below* the container's bounds, so the
    /// container is clipped to them, and the strip has nowhere to be drawn
    /// whenever AppKit puts it back. Nothing else of the titlebar reaches
    /// outside its own strip.
    private func hideFrameBackground(on window: NSWindow) {
        if let container = window.standardWindowButton(.closeButton)?.superview?.superview,
           container !== window.contentView?.superview {
            if #available(macOS 14.0, *) {
                // By key: the macOS 13 SDK (Command Line Tools 14.3) does not
                // declare NSView.clipsToBounds, though the property is there.
                container.setValue(true, forKey: "clipsToBounds")
            } else {
                container.layer?.masksToBounds = true
            }
        }
        guard let layers = window.contentView?.superview?.layer?.sublayers else { return }
        for layer in layers where String(describing: type(of: layer)) == "CUIWindowFrameLayer" {
            layer.isHidden = true
        }
    }

    /// The dot's hit box in screen coordinates. With the menu hidden the frame
    /// *is* the content, so the box hangs off the frame's own top-right corner.
    private func menuDotRectInScreen(for frame: NSRect) -> NSRect {
        let hit = MenuDot.hit
        return NSRect(x: frame.maxX - MenuDot.inset - hit / 2,
                      y: frame.maxY - MenuDot.inset - hit / 2,
                      width: hit, height: hit)
    }

    // MARK: - Click-through

    /// Width of the window-edge band kept live while click-through is on, so
    /// the frame can still be grabbed to resize. The band reaches the same
    /// distance outside the frame, where macOS puts the rest of its own resize
    /// region.
    private static let resizeBorder: CGFloat = 6

    /// How often the pointer position is re-read while click-through is on.
    /// Short enough that the edge band is live by the time a pointer that just
    /// entered it can press a button.
    private static let clickThroughPollInterval: TimeInterval = 0.05

    /// Called by the view whenever isExecuting or isTargeting changes.
    func setClickThrough(_ enabled: Bool, remote: Bool = false) {
        clickThroughEnabled = enabled
        showsRemote = remote
        updateClickThroughPolling()
        updateIgnoresMouseEvents()
    }

    /// The app-wide mouseMoved monitors have a blind spot: while Pob is the
    /// focused app and the pointer is over the part of its own window that
    /// clicks pass through, the move reaches neither Pob (its window ignores
    /// it) nor the app below (which is not the active one), so neither monitor
    /// fires. Whatever ignoresMouseEvents was when the pointer entered then
    /// sticks — which is why a focused window could no longer be grabbed by
    /// its edge to resize. Poll for as long as click-through is on to cover it.
    private func updateClickThroughPolling() {
        // Fullscreen always polls: everything passes through there but the dot,
        // and the dot has the same blind spot the edges do.
        let wanted = window != nil && (clickThroughEnabled || (isFullscreen && !showsRemote))
        guard wanted != (clickThroughPoll != nil) else { return }

        guard wanted else {
            clickThroughPoll?.invalidate()
            clickThroughPoll = nil
            return
        }

        let timer = Timer(timeInterval: Self.clickThroughPollInterval, repeats: true) { [weak self] _ in
            self?.updateIgnoresMouseEvents()
        }
        // .common, so the poll keeps running through menu tracking and drags.
        RunLoop.main.add(timer, forMode: .common)
        clickThroughPoll = timer
    }

    /// Suspends the click-through decision for the length of an automation
    /// burst, and resumes it after. Called by MouseService (main thread) around
    /// every click, drag, scroll and their events.
    ///
    /// Everything below decides from `NSEvent.mouseLocation` — where the user's
    /// real pointer is — which is the right question for a person reaching for
    /// the window and the wrong one for a click Pob is posting somewhere else
    /// entirely. The two ran concurrently: the poll fires every 50 ms, the burst
    /// takes about 150 ms, so a real pointer resting on the toolbar or the
    /// resize edge — where this window must keep its own clicks — reliably took
    /// mouse events back mid-burst and swallowed the press meant for the app
    /// below. Holding the decision is what makes the burst's own window state
    /// hold for as long as the burst.
    func setAutomationPassThrough(_ posting: Bool) {
        automationPassThrough = posting
        if posting {
            guard let window else { return }
            setIgnoresMouseEvents(true, on: window)
        } else {
            updateIgnoresMouseEvents()
        }
    }

    /// Central function — called for every mouseMoved event, on every poll AND
    /// on any state change. When click-through is disabled (targeting /
    /// executing) it ACTIVELY sets ignoresMouseEvents = false on every call, so
    /// no stale monitor callback can re-enable it.
    func updateIgnoresMouseEvents() {
        guard let window else { return }

        // A burst is in flight and aimed at the app below: it owns the window's
        // click-through until it says otherwise. This comes before the
        // clickThroughEnabled branch because that branch actively sets the
        // window live, and an executing session posts these same events.
        guard !automationPassThrough else {
            setIgnoresMouseEvents(true, on: window)
            return
        }

        // Fullscreen passes everything through but the dot that leaves it. It
        // has no other live areas to keep — no toolbar to press, no edge to
        // resize by, since the frame is the display and stays that way — and it
        // covers every pixel the user has. Ahead of the check below for exactly
        // that reason, so no saved state and no mode can end in a screen that
        // answers to nobody.
        // A remote frame is the exception: the whole display is then the
        // remote's screen, and every click on it is meant for the remote.
        if isFullscreen, showsRemote {
            setIgnoresMouseEvents(false, on: window)
            return
        }
        if isFullscreen {
            let onDot = NSEvent.pressedMouseButtons == 0
                ? menuDotRectInScreen(for: window.frame).contains(NSEvent.mouseLocation)
                : !window.ignoresMouseEvents
            setIgnoresMouseEvents(!onDot, on: window)
            return
        }

        guard clickThroughEnabled else {
            setIgnoresMouseEvents(false, on: window)
            return
        }

        // Never re-decide under a button that is already down: during a resize
        // the pointer leads the window's edge, so the band would read as left
        // behind and the window would go click-through mid-drag.
        guard !window.inLiveResize, NSEvent.pressedMouseButtons == 0 else { return }

        let mouse = NSEvent.mouseLocation
        let wf = window.frame
        let border = Self.resizeBorder

        // The edges stay live so the window can still be resized while clicks
        // pass through everything inside them. A locked (or executing) window
        // drops .resizable — then the band would only swallow clicks meant for
        // the app below.
        let onEdge = window.styleMask.contains(.resizable) &&
            wf.insetBy(dx: -border, dy: -border).contains(mouse) &&
            (mouse.x - wf.minX <= border || wf.maxX - mouse.x <= border ||
             mouse.y - wf.minY <= border || wf.maxY - mouse.y <= border)
        // The chrome that stays live while everything inside it passes clicks
        // through. Ordinarily the top 50 pt, which covers the compact unified
        // toolbar and the traffic-light buttons; with the menu hidden there is
        // no toolbar left to keep, and the dot is the whole of it instead.
        let inChrome: Bool
        if isMenuHidden {
            inChrome = menuDotRectInScreen(for: wf).contains(mouse)
        } else {
            inChrome = mouse.x >= wf.minX && mouse.x <= wf.maxX &&
                mouse.y >= (wf.maxY - 50) && mouse.y <= wf.maxY
        }

        setIgnoresMouseEvents(!(inChrome || onEdge), on: window)
    }

    /// Each assignment is a round trip to the window server and the poll runs
    /// twenty times a second, so only write real changes.
    private func setIgnoresMouseEvents(_ ignores: Bool, on window: NSWindow) {
        guard window.ignoresMouseEvents != ignores else { return }
        window.ignoresMouseEvents = ignores
    }

    /// Driven by AppDelegate's app-wide mouseMoved monitors.
    static func updateAllIgnoresMouseEvents() {
        for instance in all {
            instance.updateIgnoresMouseEvents()
        }
    }
}

extension PobInstance {
    /// The frame is not saved in fullscreen: it is the display rather than
    /// anything the user placed, and writing it down would bring the next
    /// ordinary launch up as a window the size of the screen.
    private func saveWindowFrame() {
        guard let window, !isFullscreen else { return }
        var frame = window.frame
        // With the menu hidden the frame is the content and nothing else. What
        // is written down is the frame with its titlebar back on, so the next
        // run — which starts with the toolbar showing — opens the content over
        // the same pixels rather than a titlebar's worth short of them.
        if isMenuHidden { frame.size.height += hiddenTitlebarHeight }
        settings.saveWindowFrame(frame)
    }
}


/// The titlebar's fill — see `PobInstance.installTitlebarBacking(on:)`. Drawn
/// rather than set as a layer colour so it follows light and dark on its own,
/// and never hit, so the strip is still dragged and double-clicked as a
/// titlebar.
private final class TitlebarBackingView: NSView {
    override func draw(_ dirtyRect: NSRect) {
        NSColor.windowBackgroundColor.setFill()
        dirtyRect.fill()
    }

    override func hitTest(_: NSPoint) -> NSView? { nil }
}
