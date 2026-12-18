import AppKit
import Combine
import SwiftUI

/// Root view of the window. Owns the PobInstance for the window's lifetime
/// and attaches it to the hosting NSWindow once that exists.
struct ContentView: View {
    @StateObject private var instance = PobInstance()

    var body: some View {
        InstanceContentView(instance: instance, bridge: instance.bridge, mouseService: instance.mouse)
            .background(WindowAccessor { window in
                instance.attach(window: window)
            })
    }
}

/// Grabs the NSWindow hosting this SwiftUI hierarchy once it exists.
private struct WindowAccessor: NSViewRepresentable {
    let onWindow: (NSWindow) -> Void

    func makeNSView(context _: Context) -> NSView {
        let view = NSView()
        DispatchQueue.main.async {
            if let window = view.window { onWindow(window) }
        }
        return view
    }

    func updateNSView(_ view: NSView, context _: Context) {
        DispatchQueue.main.async {
            if let window = view.window { onWindow(window) }
        }
    }
}

struct InstanceContentView: View {
    // A fixed color rather than SwiftUI's semantic Color.gray: hiding the menu
    // turns a key titled window into a non-key borderless one, but the overlay
    // must keep exactly the same tint across that active-state change. These
    // are the system-gray RGB values the Windows shell uses too (#8E8E93).
    private static let overlayShade = Color(
        .sRGB,
        red: 142.0 / 255.0,
        green: 142.0 / 255.0,
        blue: 147.0 / 255.0,
        opacity: 0.2
    )

    let instance: PobInstance
    @ObservedObject var bridge: CoreBridge
    @ObservedObject var mouseService: MouseService

    @State private var isTargeting = false
    @State private var isCropping = false
    @State private var cropStart: CGPoint? = nil
    @State private var cropCurrent: CGPoint? = nil
    @State private var isClickThrough = true
    @State private var isLocked = false
    @State private var isMenuHidden = false
    @State private var isFullscreen = AppOptions.fullscreen
    @State private var isRecording = false
    @State private var showRecordWarning = false
    /// Whether src/main.macro.psl has anything in it — the dot on the Record
    /// button. Polled, since the file is edited outside Pob as often as in it.
    @State private var hasMacro = false
    private let macroPoll = Timer.publish(every: 1, on: .main, in: .common).autoconnect()
    @State private var mousePosition: CGPoint? = nil
    @State private var animatedCursorPos: CGPoint = .init(x: 20, y: 20)
    @State private var screenshotFlashOpacity: Double = 0
    @State private var toastMessage: String? = nil
    @State private var toastToken = 0
    @Environment(\.controlActiveState) private var controlActiveState

    /// Whether the window is showing a remote frame rather than the desktop
    /// behind it — IO set to another Pob or to a camera. See IOFrameView.
    private var isRemote: Bool { bridge.ioMode != "local" }

    /// How far the dot sits in from the top-right corner: tucked under the
    /// system's camera dot when the hardware webcam is on in fullscreen.
    private var menuDotInset: CGFloat {
        isFullscreen && bridge.ioMode == "hardware"
            ? PobInstance.MenuDot.cameraInset : PobInstance.MenuDot.inset
    }

    var body: some View {
        ZStack {
            if isRemote {
                // The remote frame is the content: opaque, over black, with the
                // remote's own cursor in it. Clicks on
                // it go to the remote, so click-through is off while it shows.
                IOFrameView(
                    image: bridge.ioFrame,
                    sourceSize: bridge.ioFrameSource,
                    touchpad: bridge.ioMouse == "relative",
                    follow: bridge.ioMouse == "follow",
                    onWidth: { width in bridge.watchIO(on: true, maxWidth: width) },
                    onInput: { params in bridge.sendIOInput(params) }
                )
                if bridge.ioFrame == nil {
                    Text(bridge.ioError.isEmpty ? "Waiting for \(bridge.ioLabel.isEmpty ? "the remote" : bridge.ioLabel)…" : bridge.ioError)
                        .font(.system(size: 12, design: .monospaced))
                        .foregroundColor(.white.opacity(0.8))
                        .padding(12)
                        .allowsHitTesting(false)
                }
            } else {
                Self.overlayShade
            }

            if isTargeting {
                MouseTrackingOverlay(
                    onPositionChange: { pos in mousePosition = pos },
                    onTap: { pt in
                        let scale = instance.window?.screen?.backingScaleFactor ?? NSScreen.main?.backingScaleFactor ?? 2.0
                        let text = "\(Int(pt.x * scale)), \(Int(pt.y * scale))"
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(text, forType: .string)
                        showToast("Copied \(text)")
                        isTargeting = false
                        mousePosition = nil
                    }
                )

                if let pos = mousePosition {
                    positionLabel(at: pos)
                }
            }

            if isCropping {
                CropTrackingOverlay(
                    onDragChange: { start, current in
                        cropStart = start
                        cropCurrent = current
                    },
                    onDragEnd: { rect in
                        let scale = instance.window?.screen?.backingScaleFactor ?? NSScreen.main?.backingScaleFactor ?? 2.0
                        let text = "\(Int(rect.minX * scale)), \(Int(rect.minY * scale)), \(Int(rect.width * scale)), \(Int(rect.height * scale))"
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(text, forType: .string)
                        showToast("Copied \(text)")
                        isCropping = false
                        cropStart = nil
                        cropCurrent = nil
                    }
                )

                if let start = cropStart, let current = cropCurrent {
                    cropSelectionView(start: start, current: current)
                }
            }

            // The virtual cursor is on screen from launch, parked at its home
            // corner: it is what every screenshot shows and what all the clicks
            // are aimed with, so where it sits is worth seeing before anything
            // starts driving it.
            // Not over a remote frame: that picture carries the remote's own
            // cursor, drawn where the core moved it.
            if !isRemote {
                let scale = NSScreen.main?.backingScaleFactor ?? 2.0
                let cursorImg = NSCursor.arrow.image
                let hot = NSCursor.arrow.hotSpot
                let viewX = animatedCursorPos.x / scale
                let viewY = animatedCursorPos.y / scale
                Image(nsImage: cursorImg)
                    .resizable()
                    .frame(width: cursorImg.size.width, height: cursorImg.size.height)
                    .position(
                        x: viewX + cursorImg.size.width / 2 - hot.x,
                        y: viewY + cursorImg.size.height / 2 - hot.y
                    )
                    .allowsHitTesting(false)
            }

            // The way back from a hidden menu, and out of fullscreen. Everything
            // else Pob draws on the screen has gone — toolbar, titlebar, window
            // buttons — and this is the whole of what is left to press, parked
            // in the corner of the frame where it is least likely to be over
            // anything being watched.
            if isMenuHidden || isFullscreen {
                MenuDotButton {
                    if isFullscreen { isFullscreen = false } else { isMenuHidden = false }
                }
                    .frame(width: PobInstance.MenuDot.hit, height: PobInstance.MenuDot.hit)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
                    .padding(.trailing, menuDotInset - PobInstance.MenuDot.hit / 2)
                    .padding(.top, menuDotInset - PobInstance.MenuDot.hit / 2)
            }

            Color.white
                .opacity(screenshotFlashOpacity)
                .allowsHitTesting(false)

            if let toast = toastMessage {
                Text(toast)
                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                    .foregroundColor(.white)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 4)
                    .background(Color.black.opacity(0.75))
                    .cornerRadius(6)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
                    .padding(.bottom, 10)
                    .allowsHitTesting(false)
                    .transition(.opacity)
            }
        }
        .onChange(of: mouseService.displayPosition) { newPos in
            withAnimation(.easeOut(duration: 0.1)) {
                animatedCursorPos = newPos
            }
        }
        .onChange(of: bridge.isMCPDriving) { driving in
            // Start the overlay where the cursor actually is, so it does not
            // appear at a stale spot until the client's first move.
            if driving { animatedCursorPos = mouseService.virtualCursorPosition }
        }
        .onChange(of: bridge.isExecuting) { executing in
            if executing {
                animatedCursorPos = CGPoint(x: 20, y: 20)
                // During execution the Go core records the AI's actions itself.
                instance.recorder.pauseForExecution()
            } else if isRecording {
                // Resume user recording where the AI's cursor ended up.
                instance.recorder.start(from: mouseService.virtualCursorPosition)
            }
            updateWindowLock()
            updateClickThrough()
        }
        .onChange(of: bridge.streamURL) { url in
            // The address is the point of starting a stream — it is what gets
            // pasted into VLC — so it goes on the clipboard the moment there is one.
            guard let url else { return }
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(url, forType: .string)
            showToast("Streaming — copied \(url)")
        }
        .onAppear {
            refreshHasMacro()
            // The first io.state may have gone out before this view was
            // listening; ask for it again.
            bridge.queryIO()
        }
        .onReceive(macroPoll) { _ in refreshHasMacro() }
        .onChange(of: bridge.ioMode) { mode in
            let remote = mode != "local"
            // Frames only while there is something to draw them on; the view
            // asks again with its width once it is laid out.
            if !remote { bridge.watchIO(on: false, maxWidth: 0) }
            // The user's own actions are recorded by the core while they are
            // aimed at a remote — it carries them out — so the local recorder,
            // which watches the real mouse over this window, stands down.
            if isRecording, !bridge.isExecuting {
                if remote { instance.recorder.stop() } else { instance.recorder.start() }
            }
            updateClickThrough()
            reportUIState()
        }
        // The toolbar's state, for the menu page: said whenever a toggle moves.
        .onChange(of: isLocked) { _ in reportUIState() }
        .onChange(of: isClickThrough) { _ in reportUIState() }
        .onChange(of: isFullscreen) { _ in reportUIState() }
        .onChange(of: isMenuHidden) { _ in reportUIState() }
        .onChange(of: isTargeting) { _ in reportUIState() }
        .onChange(of: isCropping) { _ in reportUIState() }
        .onChange(of: isRecording) { _ in reportUIState() }
        .onChange(of: hasMacro) { _ in reportUIState() }
        .onChange(of: bridge.flashTick) { _ in
            flashScreenshot()
        }
        .onChange(of: bridge.uiCommand) { command in
            if let command { apply(command) }
        }
        .onChange(of: isLocked) { locked in
            updateWindowLock()
            instance.settings.saveWindowLocked(locked)
        }
        .onChange(of: isMenuHidden) { hidden in
            instance.setMenuHidden(hidden)
            // The window's style mask was rebuilt from nothing on the way back;
            // this puts the lock's half of it — whether the frame can be
            // resized — back on top.
            updateWindowLock()
        }
        .onChange(of: isFullscreen) { on in
            instance.setFullscreen(on)
            if on { isMenuHidden = false }
            // Back from fullscreen, the window is titled and resizable again;
            // this holds it to the lock it was left with.
            updateWindowLock()
        }
        .onChange(of: isClickThrough) { enabled in
            updateClickThrough()
            // Fullscreen turns it on for the run rather than for the instance,
            // so what the window was last left with is still there for the next
            // ordinary launch.
            if !isFullscreen {
                instance.settings.saveClickThrough(enabled)
            }
        }
        .onChange(of: isTargeting) { _ in
            updateClickThrough()
        }
        .onChange(of: isCropping) { _ in
            updateClickThrough()
        }
        .onAppear {
            // The lock and the click-through the window was left with, so an
            // instance set up for a macro comes back the way it was rather than
            // loose and catching clicks again. Fullscreen takes the
            // click-through as read: the window is the whole display, so an
            // instance last left catching clicks would come back having taken
            // the desktop away with nothing on screen to give it back.
            isLocked = instance.settings.getWindowLocked()
            isClickThrough = AppOptions.fullscreen || instance.settings.getClickThrough()
            updateClickThrough()
            updateWindowLock()
            reportUIState()
        }
        .toolbar { toolbarContent }
        .onTapGesture {
            NSApplication.shared.activate(ignoringOtherApps: true)
            instance.window?.makeKeyAndOrderFront(nil)
        }
        .alert(bridge.coreAlertTitle, isPresented: $bridge.showCoreAlert) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(bridge.coreAlertMessage)
        }
        // Where the frame comes from and the clicks go, set in a sheet on the
        // window rather than anywhere else: it is this window's frame.
        .sheet(isPresented: $bridge.showIODialog) {
            IOSettingsView(bridge: bridge)
        }
        .alert("Warning", isPresented: $showRecordWarning) {
            Button("Clear") { startRecording(clearingMacro: true) }
            Button("Keep") { startRecording(clearingMacro: false) }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("main.macro.psl has recorded actions. Clear them before recording?")
        }
    }

    @ViewBuilder
    private func positionLabel(at pos: CGPoint) -> some View {
        let scale = instance.window?.screen?.backingScaleFactor ?? NSScreen.main?.backingScaleFactor ?? 2.0
        GeometryReader { geo in
            let estimatedWidth: CGFloat = 100
            let margin: CGFloat = 6
            let rawX = pos.x + 55
            let clampedX = min(rawX, geo.size.width - estimatedWidth / 2 - margin)
            let finalX = max(estimatedWidth / 2 + margin, clampedX)
            let finalY = max(14, pos.y - 14)
            Text("(\(Int(pos.x * scale)), \(Int(pos.y * scale)))")
                .font(.system(size: 11, weight: .medium, design: .monospaced))
                .foregroundColor(.white)
                .padding(.horizontal, 6)
                .padding(.vertical, 3)
                .background(Color.black.opacity(0.75))
                .cornerRadius(4)
                .position(x: finalX, y: finalY)
        }
    }

    @ViewBuilder
    private func cropSelectionView(start: CGPoint, current: CGPoint) -> some View {
        let scale = instance.window?.screen?.backingScaleFactor ?? NSScreen.main?.backingScaleFactor ?? 2.0
        let minX = min(start.x, current.x)
        let minY = min(start.y, current.y)
        let w = abs(current.x - start.x)
        let h = abs(current.y - start.y)

        ZStack {
            Rectangle()
                .fill(Color.blue.opacity(0.08))
                .frame(width: w, height: h)
                .position(x: minX + w / 2, y: minY + h / 2)

            Rectangle()
                .stroke(Color.blue, lineWidth: 1)
                .frame(width: w, height: h)
                .position(x: minX + w / 2, y: minY + h / 2)

            GeometryReader { geo in
                let labelW: CGFloat = 180
                let labelH: CGFloat = 22
                let margin: CGFloat = 6
                let rawX = minX + w / 2
                let clampedX = min(max(labelW / 2 + margin, rawX), geo.size.width - labelW / 2 - margin)
                let belowY = minY + h + 2 + labelH / 2
                let aboveY = minY - 2 - labelH / 2
                let minAllowed = margin + labelH / 2
                let maxAllowed = geo.size.height - margin - labelH / 2
                let finalY: CGFloat = {
                    if belowY <= maxAllowed { return belowY }
                    if aboveY >= minAllowed { return aboveY }
                    return max(minAllowed, min(maxAllowed, belowY))
                }()
                Text("(\(Int(minX * scale)), \(Int(minY * scale))) \(Int(w * scale))×\(Int(h * scale))")
                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                    .foregroundColor(.white)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 3)
                    .background(Color.black.opacity(0.75))
                    .cornerRadius(4)
                    .position(x: clampedX, y: finalY)
            }
        }
        .allowsHitTesting(false)
    }

    // MARK: - Toolbar

    /// The instance id sits at the leading edge beside the window buttons,
    /// then a flexible space pushes every button to the trailing edge.
    /// (Placements like .navigation / .primaryAction are no-ops in a plain
    /// WindowGroup toolbar — a Spacer item is what NSToolbar honors.)
    @ToolbarContentBuilder
    private var toolbarContent: some ToolbarContent {
        // Built even in fullscreen, where the window is borderless and the
        // toolbar is kept aside (PobInstance.setFullscreen) — it comes back
        // with the titlebar when the dot is pressed.
        //
        // macOS 26 draws a light capsule behind every toolbar item; hidden
        // for the badge, which is a label rather than a control — the id
        // reads as the window's name, not as a button waiting to be pressed.
        // The API only exists in the macOS 26 SDK (Swift 6.2+), so older
        // toolchains skip it at compile time as well as at runtime.
        #if compiler(>=6.2)
        if #available(macOS 26.0, *) {
            ToolbarItem(placement: .automatic) { instanceBadge }
                .sharedBackgroundVisibility(.hidden)
        } else {
            ToolbarItem(placement: .automatic) { instanceBadge }
        }
        #else
        ToolbarItem(placement: .automatic) { instanceBadge }
        #endif
        ToolbarItem(placement: .automatic) { Spacer() }
        toolbarFileItems
        toolbarActionItems
    }

    /// The dashboard: the server's bare root, which answers with the index page
    /// — what is running here, and links on to the control and view pages. The
    /// address the server reports is already that root; anything after the
    /// origin is dropped all the same, so only the origin is ever handed out.
    private var dashboardURL: String? {
        guard let url = bridge.serverURL, var parts = URLComponents(string: url) else { return bridge.serverURL }
        parts.path = ""
        parts.query = nil
        parts.fragment = nil
        return parts.string
    }

    /// What the badge puts on the pasteboard: the dashboard's address on the
    /// network, which is what a phone's browser has to be pointed at and the
    /// only part of it worth typing by hand. With the server off there is no
    /// address, and the id it shows is copied instead — the name of its
    /// ~/.pob/<instance>/ directory, and what `pob show <id>` takes.
    private var badgeCopyText: String {
        dashboardURL ?? instance.settings.instanceID
    }

    /// Names this window's ~/.pob/<instance>/ directory, so the id on screen is
    /// the directory to look in. Click to copy the dashboard it is reachable
    /// at, like the targeting and crop labels copy what they point at.
    private var instanceBadge: some View {
        Button(action: {
            let text = badgeCopyText
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(text, forType: .string)
            showToast("Copied \(text)")
        }) {
            Text(instance.settings.instanceID)
                .font(.system(size: 11, weight: .medium, design: .monospaced))
                .foregroundStyle(controlActiveState == .inactive ? Color.secondary : Color.primary)
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .contentShape(Rectangle()) // no background now, so the padding is still the click
        }
        .buttonStyle(.plain)
        .help(dashboardURL.map { "Instance \(instance.settings.instanceID) — click to copy \($0)" }
            ?? "Instance \(instance.settings.instanceID) — click to copy")
    }

    @ToolbarContentBuilder
    private var toolbarFileItems: some ToolbarContent {
        ToolbarItem(placement: .automatic) {
            Button(action: { instance.settings.openSettingsFile() }) {
                Image(systemName: "gearshape")
            }
            .help("Settings")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: { instance.settings.openInstanceFolder() }) {
                Image(systemName: "folder")
            }
            .help("Instance — ~/.pob/\(instance.settings.instanceID)")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: { instance.settings.openLogsFolder() }) {
                Image(systemName: "doc.text")
            }
            .help("Logs")
        }
        ToolbarItem(placement: .automatic) {
            InstanceLogButton { isOptionDown in
                if isOptionDown {
                    instance.settings.openAppLog()
                } else {
                    instance.settings.openInstanceLog()
                }
            }
        }
        ToolbarItem(placement: .automatic) {
            Button(action: { instance.settings.openMacroFile() }) {
                Image(systemName: "wand.and.rays")
            }
            .help("Macro PSL")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: {
                if isRecording {
                    stopRecording()
                } else if instance.settings.getMacro().trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    startRecording(clearingMacro: false)
                } else {
                    // Recording appends, so whatever is in main.macro.psl already
                    // would replay in front of everything recorded next.
                    showRecordWarning = true
                }
            }) {
                Image(systemName: isRecording ? "record.circle.fill" : "record.circle")
                    .foregroundStyle(isRecording ? Color.red : (controlActiveState == .inactive ? Color.secondary : Color.primary))
                    // A dot at the top right: there is already a macro, so
                    // recording asks whether to clear it or keep it.
                    .overlay(alignment: .topTrailing) {
                        if hasMacro {
                            Circle()
                                .fill(controlActiveState == .inactive ? Color.secondary : Color.primary)
                                .frame(width: 4, height: 4)
                                .offset(x: 2, y: -2)
                        }
                    }
            }
            .help(isRecording ? "Recording (click to stop)" : "Record Macro")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: {
                if bridge.isExecuting {
                    bridge.stopExecution()
                } else {
                    lockWindow()
                    bridge.runMacro()
                }
            }) {
                Image(systemName: bridge.isExecuting ? "stop.fill" : "play.fill")
            }
            .help(bridge.isExecuting ? "Stop" : "Execute")
            .animation(nil, value: bridge.isExecuting)
        }
    }

    @ToolbarContentBuilder
    private var toolbarActionItems: some ToolbarContent {
        ToolbarItem(placement: .automatic) {
            Button(action: {
                isTargeting.toggle()
                if isTargeting { isCropping = false; cropStart = nil; cropCurrent = nil }
                if !isTargeting { mousePosition = nil }
                updateClickThrough()
            }) {
                Image(systemName: "scope")
                    .foregroundStyle(isTargeting ? Color.accentColor : (controlActiveState == .inactive ? Color.secondary : Color.primary))
            }
            .help(isTargeting ? "Stop Targeting" : "Target")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: {
                isCropping.toggle()
                if isCropping { isTargeting = false; mousePosition = nil }
                if !isCropping { cropStart = nil; cropCurrent = nil }
                updateClickThrough()
            }) {
                Image(systemName: "crop")
                    .foregroundStyle(isCropping ? Color.accentColor : (controlActiveState == .inactive ? Color.secondary : Color.primary))
            }
            .help(isCropping ? "Stop Cropping" : "Crop")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: {
                // Flush pending recorded input first so the takeScreenshot()
                // line the core appends lands after the user's actions.
                instance.recorder.flushPending()
                bridge.takeScreenshot()
            }) {
                Image(systemName: "camera")
            }
            .help("Screenshot")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: { bridge.toggleStream() }) {
                Image(systemName: "dot.radiowaves.left.and.right")
                    .foregroundStyle(bridge.streamURL != nil ? Color.red : (controlActiveState == .inactive ? Color.secondary : Color.primary))
            }
            .help(bridge.streamURL.map { "Streaming to \($0) — open it in VLC (click to stop)" }
                ?? "Stream — live video of the frame, for VLC")
        }
        ToolbarItem(placement: .automatic) {
            // The two letters rather than a symbol: nothing in SF Symbols says
            // "input and output", and a pair of arrows read as swap or sync.
            IOButton(
                tint: isRemote ? Color.accentColor : (controlActiveState == .inactive ? Color.secondary : Color.primary),
                action: { bridge.showIODialog = true }
            )
            .help(isRemote
                ? "IO — \(bridge.ioMode): \(bridge.ioLabel) (click to change)"
                : "IO — where the frame comes from and the clicks go: this window, another Pob, or a camera and a pico-hid board")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: { isClickThrough.toggle() }) {
                Image(systemName: isClickThrough ? "hand.raised" : "hand.raised.slash")
                    .foregroundStyle(controlActiveState == .inactive ? Color.secondary : Color.primary)
            }
            .help(isClickThrough ? "Click-Through On (click to disable)" : "Click-Through Off (click to enable)")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: { isLocked.toggle() }) {
                Image(systemName: isLocked ? "lock.fill" : "lock.open")
                    .foregroundStyle(controlActiveState == .inactive ? Color.secondary : Color.primary)
                    // lock.open is wider than lock.fill; one width for both, so
                    // the toolbar doesn't shift when the lock is toggled.
                    .frame(width: 16)
            }
            .help(isLocked
                ? "Window Locked — fixed size, and dragging carries the windows below (click to unlock)"
                : "Window Unlocked (click to lock)")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: {
                mouseService.resetCursor()
                showToast("Mouse position reset")
            }) {
                Image(systemName: "arrow.counterclockwise")
            }
            .help("Reset Mouse Position")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: { isFullscreen = true }) {
                Image(systemName: "arrow.up.left.and.arrow.down.right")
            }
            .help("Fullscreen — click the dot in the corner to come back")
        }
        ToolbarItem(placement: .automatic) {
            Button(action: { isMenuHidden = true }) {
                Image(systemName: "chevron.up")
            }
            .help("Hide Menu")
        }
    }

    // MARK: - Helpers

    /// Does what the toolbar button does, for a button pressed from a terminal
    /// — `pob lock`, `pob clickthrough`, `pob record`.
    ///
    /// It goes through the same @State the buttons set rather than through the
    /// services underneath, so everything that follows a press follows this
    /// too: the icon changes, the state is written to instance.json, and a
    /// recording started this way still locks the window and lets clicks
    /// through to the app below.
    private func apply(_ command: CoreBridge.UICommand) {
        switch command.kind {
        case .lock:
            isLocked = command.on
        case .clickThrough:
            isClickThrough = command.on
        case .record:
            if command.on {
                // No Clear/Keep question: there is nobody at the window to
                // answer it, so the answer is the one that cannot lose work.
                if !isRecording { startRecording(clearingMacro: false) }
            } else if isRecording {
                stopRecording()
            }
        case .fullscreen:
            isFullscreen = command.on
        case .menuHidden:
            isMenuHidden = command.on
        case .target:
            isTargeting = command.on
            if isTargeting { isCropping = false; cropStart = nil; cropCurrent = nil } else { mousePosition = nil }
            updateClickThrough()
        case .crop:
            isCropping = command.on
            if isCropping { isTargeting = false; mousePosition = nil } else { cropStart = nil; cropCurrent = nil }
            updateClickThrough()
        }
    }

    /// Tells the core what the toolbar's toggles are, for /status and the menu
    /// page — the keys the page reads.
    private func reportUIState() {
        bridge.reportUIState([
            "locked": isLocked,
            "click_through": isClickThrough,
            "fullscreen": isFullscreen,
            "menu_hidden": isMenuHidden,
            "targeting": isTargeting,
            "cropping": isCropping,
            "recording": isRecording,
            "has_macro": hasMacro,
            "io": bridge.ioMode,
        ])
    }

    private func refreshHasMacro() {
        let has = !instance.settings.getMacro().trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        if has != hasMacro { hasMacro = has }
    }

    /// Starts macro recording, either over an emptied main.macro.psl or appending to
    /// what is already in it.
    private func startRecording(clearingMacro: Bool) {
        if clearingMacro {
            instance.settings.clearMacro()
        } else if !instance.settings.getMacro().trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            // Everything recorded next is a relative move from (20, 20), where
            // a replay starts. The kept lines leave the cursor wherever they
            // leave it, so send it home between them and what follows.
            instance.settings.appendToMacro("resetCursor()")
        }
        isRecording = true
        bridge.recordingChanged(true)
        lockWindow()
        // Outside a session, capture the user's own actions; enable
        // click-through so those actions reach the app below. Over a remote
        // frame the actions are clicks on the picture, which the core carries
        // out and records itself — see IOFrameView.
        if !bridge.isExecuting, !isRemote {
            instance.recorder.start()
            isClickThrough = true
        }
        showToast("Recording started")
    }

    private func stopRecording() {
        isRecording = false
        bridge.recordingChanged(false)
        instance.recorder.stop()
        showToast("Recording stopped")
    }

    /// Shows a transient bottom-centered message (black pill, white text) that
    /// fades out after ~2 s — action feedback like "main.macro.psl reset".
    private func showToast(_ message: String) {
        toastMessage = message
        toastToken += 1
        let token = toastToken
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) {
            if toastToken == token {
                withAnimation(.easeOut(duration: 0.25)) {
                    toastMessage = nil
                }
            }
        }
    }

    /// Running and recording both make the window's frame part of the result:
    /// every coordinate written to main.macro.psl is relative to it, so a resize
    /// partway through aims the replay at the wrong pixels. Play and Record
    /// turn the lock on themselves; turning it back off stays the user's call,
    /// as it was before.
    private func lockWindow() {
        isLocked = true
    }

    /// The lock holds the frame's *size*, and holds it onto what it frames.
    ///
    /// Moving stays allowed, because with the lock on a move no longer costs
    /// anything: the windows under the frame travel with it, so a macro's
    /// coordinates still land where they landed when it was recorded. A resize
    /// is the one that cannot be made harmless that way — it changes where
    /// every pixel inside the frame sits, and no amount of moving the windows
    /// below puts them back.
    private func updateWindowLock() {
        guard let window = instance.window else { return }
        // A fullscreen window is already held to the display and has no
        // titlebar to drag it by, so there is neither a resize to take away nor
        // anything below to carry.
        guard !isFullscreen else { return }
        let shouldLock = isLocked || bridge.isExecuting
        instance.carry.setEnabled(shouldLock)
        // A hidden menu leaves a borderless window, which has no frame to take
        // hold of and so no resize to take away. The mask is left alone until
        // the titlebar comes back, which runs this again.
        guard !instance.isMenuHidden else { return }
        if shouldLock {
            window.styleMask.remove(.resizable)
        } else {
            window.styleMask.insert(.resizable)
        }
    }

    private func flashScreenshot() {
        screenshotFlashOpacity = 0.5
        withAnimation(.easeOut(duration: 0.4)) {
            screenshotFlashOpacity = 0
        }
    }

    private func updateClickThrough() {
        // Never over a remote frame: the window is a picture to click on then,
        // and there is nothing of the remote's behind it to pass a click to.
        instance.setClickThrough(isClickThrough && !bridge.isExecuting && !isTargeting && !isCropping && !isRemote,
                                 remote: isRemote)
    }
}

private struct InstanceLogButton: View {
    /// Called with whether Option was held: the same button opens the app log
    /// instead, so the wider record costs a modifier rather than a toolbar slot.
    let action: (Bool) -> Void
    @State private var isHovered = false

    var body: some View {
        Button(action: { action(NSEvent.modifierFlags.contains(.option)) }) {
            Text(".log")
                .font(.system(size: 9, design: .monospaced))
                .padding(.horizontal, 4)
                .padding(.vertical, 2)
        }
        .buttonStyle(.plain)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(isHovered ? Color.primary.opacity(0.1) : Color.clear)
        )
        .overlay(HoverDetectorView(isHovered: $isHovered))
        .help("Instance Log — ⌥ for app.log")
    }
}

/// The IO button: text, like the .log button beside the file icons, and plain
/// for the same reason — a bordered text button in a toolbar is drawn as a
/// capsule of its own, the one boxed button in a row of bare symbols.
private struct IOButton: View {
    let tint: Color
    let action: () -> Void
    @State private var isHovered = false

    var body: some View {
        Button(action: action) {
            Text("IO")
                .font(.system(size: 9, design: .monospaced))
                .foregroundStyle(tint)
                .padding(.horizontal, 4)
                .padding(.vertical, 2)
        }
        .buttonStyle(.plain)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(isHovered ? Color.primary.opacity(0.1) : Color.clear)
        )
        .overlay(HoverDetectorView(isHovered: $isHovered))
    }
}

/// What a hidden menu leaves on screen: a small black dot in the frame's
/// top-right corner, the only way back to the toolbar — and, since the titlebar
/// that used to be dragged is part of what went away, the only way to move the
/// window. A press that goes nowhere shows the menu; a press that travels takes
/// the window with it.
///
/// An NSView rather than a SwiftUI Button, because the window it sits in is
/// borderless for as long as the menu is hidden, and a borderless window cannot
/// become key: the click that reaches it is a click on an inactive window, which
/// AppKit throws away unless the view under it asks for the first one.
private struct MenuDotButton: NSViewRepresentable {
    let action: () -> Void

    func makeNSView(context _: Context) -> MenuDotNSView {
        let view = MenuDotNSView()
        view.onClick = action
        return view
    }

    func updateNSView(_ nsView: MenuDotNSView, context _: Context) {
        nsView.onClick = action
    }
}

private class MenuDotNSView: NSView {
    var onClick: (() -> Void)?

    /// Where the pointer and the frame stood when the dot was pressed, and
    /// whether that press has since become a drag.
    private var dragStartMouse: NSPoint?
    private var dragStartOrigin: NSPoint?
    private var didDrag = false

    /// How far the pointer travels before a press counts as a drag rather than
    /// a click. A dot this small is pressed with a hand that is never perfectly
    /// still, and a menu that refused to come back because the pointer moved a
    /// pixel would be a menu with no way back at all.
    private static let dragThreshold: CGFloat = 3

    override func acceptsFirstMouse(for _: NSEvent?) -> Bool { true }

    override func resetCursorRects() {
        addCursorRect(bounds, cursor: .openHand)
    }

    /// A small solid grey dot (#8E8EA0), no ring: the window's own shadow sets
    /// it off. The Linux and Windows shells draw a faint white ring instead.
    override func draw(_: NSRect) {
        let d = PobInstance.MenuDot.diameter
        let rect = NSRect(x: (bounds.width - d) / 2, y: (bounds.height - d) / 2, width: d, height: d)
        NSColor(srgbRed: 0x8E / 255.0, green: 0x8E / 255.0, blue: 0xA0 / 255.0, alpha: 1).setFill()
        NSBezierPath(ovalIn: rect).fill()
    }

    override func mouseDown(with _: NSEvent) {
        // Screen coordinates on both sides, so the arithmetic below is not
        // measured against a view that is travelling with the window.
        dragStartMouse = NSEvent.mouseLocation
        dragStartOrigin = window?.frame.origin
        didDrag = false
    }

    /// Moves the frame by the pointer's own delta — the same as dragging the
    /// titlebar, so the lock carries the windows below along with it (the frame
    /// move is what CarryService is watching for).
    override func mouseDragged(with _: NSEvent) {
        // Fullscreen is held to the display, so its dot is a button and no more.
        guard let window, window.isMovable, let startMouse = dragStartMouse, let startOrigin = dragStartOrigin else { return }
        let mouse = NSEvent.mouseLocation
        let dx = mouse.x - startMouse.x
        let dy = mouse.y - startMouse.y
        if !didDrag, abs(dx) < Self.dragThreshold, abs(dy) < Self.dragThreshold { return }
        didDrag = true
        window.setFrameOrigin(NSPoint(x: startOrigin.x + dx, y: startOrigin.y + dy))
    }

    override func mouseUp(with _: NSEvent) {
        let wasDrag = didDrag
        dragStartMouse = nil
        dragStartOrigin = nil
        didDrag = false
        if !wasDrag { onClick?() }
    }
}

private struct HoverDetectorView: NSViewRepresentable {
    @Binding var isHovered: Bool

    func makeNSView(context _: Context) -> HoverNSView {
        let view = HoverNSView()
        view.onHoverChange = { isHovered = $0 }
        return view
    }

    func updateNSView(_ nsView: HoverNSView, context _: Context) {
        nsView.onHoverChange = { isHovered = $0 }
    }
}

private class HoverNSView: NSView {
    var onHoverChange: ((Bool) -> Void)?
    private var trackingArea: NSTrackingArea?

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let old = trackingArea { removeTrackingArea(old) }
        let area = NSTrackingArea(rect: bounds, options: [.mouseEnteredAndExited, .activeAlways], owner: self, userInfo: nil)
        addTrackingArea(area)
        trackingArea = area
    }

    override func hitTest(_: NSPoint) -> NSView? { nil }
    override func mouseEntered(with _: NSEvent) { onHoverChange?(true) }
    override func mouseExited(with _: NSEvent) { onHoverChange?(false) }
}

private struct MouseTrackingOverlay: NSViewRepresentable {
    var onPositionChange: (CGPoint?) -> Void
    var onTap: (CGPoint) -> Void

    func makeNSView(context _: Context) -> TrackingNSView {
        let view = TrackingNSView()
        view.onPositionChange = onPositionChange
        view.onTap = onTap
        return view
    }

    func updateNSView(_ nsView: TrackingNSView, context _: Context) {
        nsView.onPositionChange = onPositionChange
        nsView.onTap = onTap
    }
}

private struct CropTrackingOverlay: NSViewRepresentable {
    var onDragChange: (CGPoint, CGPoint) -> Void
    var onDragEnd: (CGRect) -> Void

    func makeNSView(context _: Context) -> CropNSView {
        let view = CropNSView()
        view.onDragChange = onDragChange
        view.onDragEnd = onDragEnd
        return view
    }

    func updateNSView(_ nsView: CropNSView, context _: Context) {
        nsView.onDragChange = onDragChange
        nsView.onDragEnd = onDragEnd
    }
}

private class CropNSView: NSView {
    var onDragChange: ((CGPoint, CGPoint) -> Void)?
    var onDragEnd: ((CGRect) -> Void)?
    private var startPoint: CGPoint?

    override func acceptsFirstMouse(for _: NSEvent?) -> Bool {
        true
    }

    override var isFlipped: Bool {
        true
    }

    override func resetCursorRects() {
        addCursorRect(bounds, cursor: .crosshair)
    }

    override func mouseDown(with event: NSEvent) {
        startPoint = convert(event.locationInWindow, from: nil)
    }

    override func mouseDragged(with event: NSEvent) {
        guard let start = startPoint else { return }
        let current = convert(event.locationInWindow, from: nil)
        onDragChange?(start, current)
    }

    override func mouseUp(with event: NSEvent) {
        guard let start = startPoint else { return }
        let end = convert(event.locationInWindow, from: nil)
        let rect = CGRect(
            x: min(start.x, end.x),
            y: min(start.y, end.y),
            width: abs(end.x - start.x),
            height: abs(end.y - start.y)
        )
        startPoint = nil
        if rect.width > 2, rect.height > 2 {
            onDragEnd?(rect)
        }
    }
}

private class TrackingNSView: NSView {
    var onPositionChange: ((CGPoint?) -> Void)?
    var onTap: ((CGPoint) -> Void)?
    private var trackingArea: NSTrackingArea?

    override func acceptsFirstMouse(for _: NSEvent?) -> Bool {
        true
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let old = trackingArea { removeTrackingArea(old) }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.mouseMoved, .mouseEnteredAndExited, .activeAlways],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        trackingArea = area
    }

    override var isFlipped: Bool {
        true
    }

    override func mouseMoved(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        onPositionChange?(pt)
    }

    override func mouseExited(with _: NSEvent) {
        onPositionChange?(nil)
    }

    override func mouseDown(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        onTap?(pt)
        super.mouseDown(with: event)
    }
}
