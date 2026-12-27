import AppKit
import Combine

/// Spawns and talks to the Go core (pob-core) over stdin/stdout using
/// line-delimited JSON-RPC. The Go side owns the agent loop, LLM calls, logs
/// and the MCP server; this bridge answers its perception/operation requests
/// (screenshot, mouse, keyboard, UI dialogs) and forwards user commands
/// (run / stop / recording) the other way.
final class CoreBridge: ObservableObject {
    /// True while the Go core is executing a session; drives the cursor
    /// overlay, window lock and click-through logic in the UI.
    @Published var isExecuting = false
    /// True while something outside a replay is driving this instance — an MCP
    /// client connected to the MCP server, a browser on the Pob server — i.e.
    /// the cursor may move at any moment. Drives the cursor overlay only:
    /// unlike isExecuting it does not lock the window or pause the recorder.
    @Published var isMCPDriving = false
    /// Set when the Go core has something to say that the log alone would not
    /// get across — the settings a macro's IF needs and hasn't got, say. The
    /// core owns both strings; the alert only shows them and an OK.
    @Published var showCoreAlert = false
    @Published var coreAlertTitle = ""
    @Published var coreAlertMessage = ""
    /// Where this instance answers on the network —
    /// http://<machine>:<port>/<instance> — or nil while the Pob server is off
    /// ("server": false in settings.json). Pushed by the Go core once at
    /// startup; the instance badge copies it.
    @Published var serverURL: String?
    /// The address the live video stream answers on — .../live.ts, for VLC —
    /// or nil while it is off. Pushed by the Go core whenever the stream starts
    /// or stops, whoever started it; the Stream button follows it.
    @Published var streamURL: String?
    /// Incremented whenever the Go core requests the screenshot flash effect.
    @Published var flashTick = 0
    /// Where this instance's frame comes from and its clicks go — "local" (the
    /// window), "pob" (another Pob) or "hardware" (a camera and a board). Pushed
    /// by the Go core as io.state whenever it changes; while it is not local the
    /// window shows the remote frame instead of the desktop behind it.
    @Published var ioMode = "local"
    /// What the remote is, in a few words, for the IO button's tooltip.
    @Published var ioLabel = ""
    /// Why the remote is not working, when it is not.
    @Published var ioError = ""
    /// The latest remote frame, decoded, and the size it stands for in the
    /// remote's own pixels — the space a click on it is sent back in.
    @Published var ioFrame: CGImage?
    @Published var ioFrameSource = CGSize.zero
    /// How the remote's pointer is moved: "absolute" — a click on the frame
    /// lands there — "relative", where the window is a touchpad for it, or
    /// "follow", where the remote's pointer follows the mouse over the frame.
    @Published var ioMouse = "absolute"
    /// Whether the IO dialog is up. Set by the toolbar's IO button, and by the
    /// Go core (ui.open "io") for the menu page.
    @Published var showIODialog = false
    /// The IO dialog's questions still waiting for their io.reply, by id.
    private var ioRequests: [Int: (Result<[String: Any], IORequestError>) -> Void] = [:]
    private var ioRequestSeq = 0
    private let ioRequestLock = NSLock()
    /// Decoding a JPEG is not main-thread work; a serial queue keeps the frames
    /// in order.
    private let decodeQueue = DispatchQueue(label: "corebridge.decode", qos: .userInteractive)
    /// The last toolbar state the Go core asked for — `pob lock`, `pob
    /// clickthrough`, `pob record`, which are the toolbar's own buttons pressed
    /// from a terminal. The view watches this and does what the button does,
    /// since the state belongs to the window rather than to the bridge.
    @Published var uiCommand: UICommand?
    /// Bumped for every command so that two requests for the same state are two
    /// events. Without it, `pob record stop` after a recording the user had
    /// already stopped by hand would compare equal to the last command and
    /// never reach the view.
    private var uiCommandCount = 0

    /// This instance's settings (project root + instance id for the spawn).
    private let settings: SettingsService
    /// This instance's virtual cursor, moved and queried by the Go core.
    private let mouse: MouseService
    /// The overlay window this instance captures; set by PobInstance.attach.
    weak var window: NSWindow?

    private var process: Process?
    private var stdinHandle: FileHandle?
    private var buffer = Data()
    private let writeQueue = DispatchQueue(label: "corebridge.write")
    
    /// Where captured frames go, so a picture never sits in front of a
    /// keystroke on the JSON-RPC line. Offered by the core at startup; until
    /// it is up, captures answer the old way.
    private let frames = FrameChannel()
    /// Encoding is by the pixel and has no business on the main thread, which
    /// is also the thread every mouse event is posted from. Serial, because
    /// two full-screen encodes at once would cost more in memory than they
    /// win in time.
    private let encodeQueue = DispatchQueue(label: "corebridge.encode", qos: .userInitiated)

    /// Coordinate context of the most recent capture; used to convert
    /// screenshot pixels to CGEvent screen positions for mouse actions.
    private var lastContext: ScreenshotContext? {
        didSet {
            // The area a screenshot covers is also the box the virtual cursor
            // lives in, so the two are always learned together.
            mouse.contentPixelSize = lastContext?.pixelSize ?? .zero
        }
    }
    init(settings: SettingsService, mouse: MouseService) {
        self.settings = settings
        self.mouse = mouse
    }

    // MARK: - Process lifecycle

    func start() {
        let root = settings.projectRoot

        guard let binary = locateCoreBinary() else {
            AppLogger.error("CoreBridge: pob-core binary not found — run ./setup.sh")
            return
        }

        let process = Process()
        process.executableURL = binary
        process.arguments = ["--root", root.path, "--instance", settings.instanceID]
        process.currentDirectoryURL = root

        let stdinPipe = Pipe()
        let stdoutPipe = Pipe()
        process.standardInput = stdinPipe
        process.standardOutput = stdoutPipe
        process.standardError = FileHandle.standardError

        stdoutPipe.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let data = handle.availableData
            guard !data.isEmpty else { return }
            self?.consume(data)
        }

        process.terminationHandler = { [weak self] _ in
            AppLogger.event("CoreBridge: pob-core exited")
            DispatchQueue.main.async { self?.isExecuting = false }
        }

        do {
            try process.run()
            self.process = process
            stdinHandle = stdinPipe.fileHandleForWriting
            AppLogger.event("CoreBridge: pob-core started (\(binary.path))")
        } catch {
            AppLogger.error("CoreBridge: failed to start pob-core: \(error)")
        }
    }

    func stop() {
        process?.terminate()
        process = nil
        stdinHandle = nil
    }

    private func locateCoreBinary() -> URL? {
        let fm = FileManager.default
        // Packaged app: pob-core sits next to the main executable in the bundle.
        if let executable = Bundle.main.executableURL {
            let bundled = executable.deletingLastPathComponent().appendingPathComponent("pob-core")
            if fm.isExecutableFile(atPath: bundled.path) { return bundled }
        }
        // Dev workflow (swift build): walk up from the executable towards the
        // repository root and use core/bin/pob-core built by the dev scripts.
        var dir = URL(fileURLWithPath: CommandLine.arguments[0])
            .resolvingSymlinksInPath()
            .deletingLastPathComponent()
        for _ in 0 ..< 6 {
            let candidate = dir.appendingPathComponent("core/bin/pob-core")
            if fm.isExecutableFile(atPath: candidate.path) { return candidate }
            dir = dir.deletingLastPathComponent()
        }
        return nil
    }

    // MARK: - Commands (Swift -> Go notifications)

    func runMacro() {
        notify(method: "run.macro", params: [:])
    }

    func stopExecution() {
        notify(method: "run.stop", params: [:])
    }

    func recordingChanged(_ recording: Bool) {
        notify(method: "recording.changed", params: ["recording": recording])
    }

    /// Toolbar screenshot button: the Go core flashes, captures and saves the
    /// shot, and records a takeScreenshot() macro line while recording.
    func takeScreenshot() {
        notify(method: "screenshot.take", params: [:])
    }

    /// Toolbar Stream button: the Go core starts or stops the live video
    /// stream and answers with stream.state either way.
    func toggleStream() {
        notify(method: "stream.toggle", params: [:])
    }

    /// Asks the Go core something for the IO dialog — its config, a camera
    /// picture, the list of cameras — and hands back the answer on the main
    /// thread. `op` is one of config, set, devices, detect, probe and raw; see
    /// ioShell.request in the core.
    ///
    /// This line only carries notifications from the shell, so the question is
    /// one with an id in it and the answer is an io.reply notification with the
    /// same id. A failure comes back as the reply's "error".
    func ioRequest(_ op: String, _ params: [String: Any] = [:], completion: @escaping (Result<[String: Any], IORequestError>) -> Void) {
        ioRequestLock.lock()
        ioRequestSeq += 1
        let id = ioRequestSeq
        ioRequests[id] = completion
        ioRequestLock.unlock()
        var body = params
        body["id"] = id
        body["op"] = op
        notify(method: "io.request", params: body)
    }

    struct IORequestError: Error { let message: String }

    /// Asks the Go core to say the IO state again — for a view that came up
    /// after the first io.state went out.
    func queryIO() {
        notify(method: "io.query", params: [:])
    }

    /// Tells the Go core whether the window is showing the remote frame, and
    /// how wide a picture is worth sending for it. The core sends io.frame
    /// notifications while it is on, at io_fps.
    func watchIO(on: Bool, maxWidth: Int) {
        notify(method: "io.watch", params: ["on": on, "maxWidth": max(1, maxWidth), "quality": 70])
    }

    /// Something the user did on the remote frame in the window — a click, a
    /// drag, a key — for the Go core to carry out on the remote and write into
    /// the macro while recording. See IOFrameView.
    func sendIOInput(_ params: [String: Any]) {
        notify(method: "io.input", params: params)
    }

    /// The toolbar's state, for /status and the menu page: what the toggles
    /// are, so a button pressed from a phone flips from where it really is.
    func reportUIState(_ state: [String: Any]) {
        notify(method: "ui.state", params: state)
    }

    /// The person at the machine pressed something Pob did not post. The core
    /// stops a macro that is operating this machine, and writes the moment
    /// down for the other instances on it. See UserInputMonitor.
    func userInput() {
        notify(method: "user.input", params: [:])
    }

    // MARK: - Message plumbing

    private func notify(method: String, params: [String: Any]) {
        write(["jsonrpc": "2.0", "method": method, "params": params])
    }

    private func respond(id: Any, result: [String: Any]) {
        write(["jsonrpc": "2.0", "id": id, "result": result])
    }

    private func respondError(id: Any, message: String) {
        write(["jsonrpc": "2.0", "id": id, "error": ["code": -32603, "message": message] as [String: Any]])
    }

    private func write(_ message: [String: Any]) {
        guard let handle = stdinHandle,
              var data = try? JSONSerialization.data(withJSONObject: message) else { return }
        data.append(0x0A)
        writeQueue.async {
            try? handle.write(contentsOf: data)
        }
    }

    private func consume(_ data: Data) {
        buffer.append(data)
        while let newline = buffer.firstIndex(of: 0x0A) {
            let line = buffer.subdata(in: buffer.startIndex ..< newline)
            buffer.removeSubrange(buffer.startIndex ... newline)
            guard !line.isEmpty,
                  let msg = (try? JSONSerialization.jsonObject(with: line)) as? [String: Any] else { continue }
            dispatch(msg)
        }
    }

    private func dispatch(_ msg: [String: Any]) {
        guard let method = msg["method"] as? String else { return }
        let params = msg["params"] as? [String: Any] ?? [:]
        let id = msg["id"]

        switch method {
        case "session.state":
            let executing = params["executing"] as? Bool ?? false
            DispatchQueue.main.async { self.isExecuting = executing }

        case "mcp.state":
            let active = params["active"] as? Bool ?? false
            DispatchQueue.main.async {
                // Park the cursor at its home position so it is visible the
                // moment a client takes hold, rather than sitting on the
                // top-left corner where it reads as "no cursor at all".
                if active { self.mouse.resetCursor() }
                self.isMCPDriving = active
            }

        case "server.state":
            let running = params["running"] as? Bool ?? false
            let url = params["url"] as? String ?? ""
            DispatchQueue.main.async {
                self.serverURL = running && !url.isEmpty ? url : nil
            }

        case "stream.state":
            let streaming = params["streaming"] as? Bool ?? false
            let url = params["url"] as? String ?? ""
            DispatchQueue.main.async {
                self.streamURL = streaming && !url.isEmpty ? url : nil
            }

        case "io.state":
            let mode = params["mode"] as? String ?? "local"
            let label = params["label"] as? String ?? ""
            let error = params["error"] as? String ?? ""
            let mouse = params["mouse"] as? String ?? "absolute"
            DispatchQueue.main.async {
                self.ioMode = mode
                self.ioMouse = mouse
                self.ioLabel = label
                self.ioError = error
                if mode == "local" {
                    self.ioFrame = nil
                    self.ioFrameSource = .zero
                }
            }

        case "io.reply":
            guard let replyID = params["id"] as? Int else { return }
            ioRequestLock.lock()
            let completion = ioRequests.removeValue(forKey: replyID)
            ioRequestLock.unlock()
            guard let completion else { return }
            DispatchQueue.main.async {
                if let message = params["error"] as? String {
                    completion(.failure(IORequestError(message: message)))
                } else {
                    completion(.success(params))
                }
            }

        case "io.frame":
            guard let b64 = params["image"] as? String else { return }
            let sw = params["sourceWidth"] as? Int ?? 0
            let sh = params["sourceHeight"] as? Int ?? 0
            decodeQueue.async {
                guard let data = Data(base64Encoded: b64),
                      let source = CGImageSourceCreateWithData(data as CFData, nil),
                      let image = CGImageSourceCreateImageAtIndex(source, 0, nil) else { return }
                DispatchQueue.main.async {
                    self.ioFrame = image
                    self.ioFrameSource = CGSize(width: sw > 0 ? sw : image.width, height: sh > 0 ? sh : image.height)
                }
            }

        case "frames.channel":
            let port = params["port"] as? Int ?? 0
            let token = params["token"] as? String ?? ""
            if port > 0, port <= Int(UInt16.max), !token.isEmpty {
                frames.connect(port: UInt16(port), token: token)
            }

        case "screenshot.capture":
            guard let id else { return }
            handleScreenshotCapture(id: id, params: params)

        case "cursor.reset":
            guard let id else { return }
            mouse.resetCursor()
            respondPosition(id: id)

        case "cursor.move":
            guard let id else { return }
            let dx = CGFloat(params["dx"] as? Double ?? 0)
            let dy = CGFloat(params["dy"] as? Double ?? 0)
            self.mouse.moveCursorBy(dx: dx, dy: dy)
            respondPosition(id: id)

        case "mouse.click":
            guard let id else { return }
            performAtCursor(id: id) { await self.mouse.performClick(at: $0) }

        case "mouse.rightClick":
            guard let id else { return }
            performAtCursor(id: id) { await self.mouse.performRightClick(at: $0) }

        case "mouse.doubleClick":
            guard let id else { return }
            performAtCursor(id: id) { await self.mouse.performDoubleClick(at: $0) }

        case "mouse.drag":
            guard let id else { return }
            handleDrag(id: id, params: params)

        case "mouse.dragPath":
            guard let id else { return }
            handleDragPath(id: id, params: params)

        case "mouse.scroll":
            guard let id else { return }
            handleScroll(id: id, params: params)

        case "keyboard.type":
            guard let id else { return }
            let text = params["text"] as? String ?? ""
            Task {
                await self.mouse.performType(text: text)
                self.respond(id: id, result: [:])
            }

        case "keyboard.keyPress":
            guard let id else { return }
            let key = params["key"] as? String ?? ""
            Task {
                // A key that resolved to nothing is a failed call, not an empty
                // success: the core turns this into the error a macro logs and
                // an MCP client sees, instead of "Pressed ×." over a key that
                // never moved.
                if let failure = await self.mouse.performKeyPress(key: key) {
                    self.respondError(id: id, message: failure)
                } else {
                    self.respond(id: id, result: [:])
                }
            }

        case "app.launch":
            guard let id else { return }
            handleLaunch(id: id,
                         target: params["target"] as? String ?? "",
                         gap: params["gap"] as? Int ?? 0)

        case "ui.flash":
            DispatchQueue.main.async { self.flashTick += 1 }
            if let id { respond(id: id, result: [:]) }

        // The toolbar Screenshot button's capture, saved; put on the clipboard
        // so it pastes straight away. Never sent for a macro's takeScreenshot().
        case "ui.copyImage":
            let path = params["path"] as? String ?? ""
            DispatchQueue.main.async {
                guard let image = NSImage(contentsOfFile: path) else {
                    AppLogger.error("Screenshot: could not read \(path) to copy it")
                    return
                }
                NSPasteboard.general.clearContents()
                NSPasteboard.general.writeObjects([image])
            }
            if let id { respond(id: id, result: [:]) }

        // The three the CLI sets. Answered as soon as the command is handed to
        // the view rather than after it has been applied: what the caller is
        // waiting to hear is that this shell knows the method — an older one
        // falls through to the error below — and the window is a main-thread
        // hop away either way.
        case "ui.lock":
            requestUI(.lock, on: params["locked"] as? Bool ?? false)
            if let id { respond(id: id, result: [:]) }

        case "ui.clickThrough":
            requestUI(.clickThrough, on: params["enabled"] as? Bool ?? false)
            if let id { respond(id: id, result: [:]) }

        case "ui.record":
            requestUI(.record, on: params["recording"] as? Bool ?? false)
            if let id { respond(id: id, result: [:]) }

        // The rest of the toolbar, for the menu page.
        case "ui.fullscreen":
            requestUI(.fullscreen, on: params["on"] as? Bool ?? false)
            if let id { respond(id: id, result: [:]) }

        case "ui.menuHidden":
            requestUI(.menuHidden, on: params["hidden"] as? Bool ?? false)
            if let id { respond(id: id, result: [:]) }

        case "ui.target":
            requestUI(.target, on: params["on"] as? Bool ?? false)
            if let id { respond(id: id, result: [:]) }

        case "ui.crop":
            requestUI(.crop, on: params["on"] as? Bool ?? false)
            if let id { respond(id: id, result: [:]) }

        // The buttons that open something: a file, which is the settings
        // service's to know, or the IO dialog, which is the view's.
        case "ui.open":
            let what = params["what"] as? String ?? ""
            let known = ["settings", "instance", "logs", "log", "applog", "macro", "io"].contains(what)
            DispatchQueue.main.async {
                switch what {
                case "io": self.showIODialog = true
                case "settings": self.settings.openSettingsFile()
                case "instance": self.settings.openInstanceFolder()
                case "logs": self.settings.openLogsFolder()
                case "log": self.settings.openInstanceLog()
                case "applog": self.settings.openAppLog()
                case "macro": self.settings.openMacroFile()
                default: break
                }
            }
            if let id {
                if known { respond(id: id, result: [:]) } else { respondError(id: id, message: "nothing to open called \(what)") }
            }

        case "ui.alert":
            let title = params["title"] as? String ?? "Pob"
            let message = params["message"] as? String ?? ""
            DispatchQueue.main.async {
                self.coreAlertTitle = title
                self.coreAlertMessage = message
                self.showCoreAlert = true
            }
            if let id { respond(id: id, result: [:]) }

        default:
            if let id { respondError(id: id, message: "Unknown method: \(method)") }
        }
    }

    // MARK: - Handlers

    /// One of the toolbar states the core can ask for, and what it should
    /// become. It carries a count rather than only the state so that asking
    /// twice for the same thing is two commands — see uiCommandCount.
    struct UICommand: Equatable {
        enum Kind { case lock, clickThrough, record, fullscreen, menuHidden, target, crop }
        let count: Int
        let kind: Kind
        let on: Bool
    }

    private func requestUI(_ kind: UICommand.Kind, on: Bool) {
        DispatchQueue.main.async {
            self.uiCommandCount += 1
            self.uiCommand = UICommand(count: self.uiCommandCount, kind: kind, on: on)
        }
    }

    private func respondPosition(id: Any) {
        let pos = self.mouse.virtualCursorPosition
        respond(id: id, result: ["x": Double(pos.x), "y": Double(pos.y)])
    }

    /// The mapping from screenshot pixels to screen coordinates. Falls back to
    /// the window's current geometry when nothing has been captured yet:
    /// without this, every click, drag and scroll issued before the first
    /// screenshot was dropped on the floor while still reporting success.
    private func currentContext() async -> ScreenshotContext? {
        if let ctx = lastContext { return ctx }
        return await MainActor.run { () -> ScreenshotContext? in
            guard let window = self.window,
                  let ctx = ScreenshotService.shared.context(for: window) else {
                AppLogger.log("CoreBridge: no window for coordinate mapping")
                return nil
            }
            self.lastContext = ctx
            return ctx
        }
    }

    /// The window moved or was resized, so both the mapping from screenshot
    /// pixels to the screen and the box the cursor is held inside have
    /// changed. Recomputed rather than just invalidated, because this runs on
    /// the main thread — the only place the window's geometry can be read.
    func windowGeometryChanged() {
        guard let window, let ctx = ScreenshotService.shared.context(for: window) else { return }
        lastContext = ctx
    }

    /// Runs a mouse action at the virtual cursor position, converting to
    /// screen coordinates via the most recent screenshot context.
    private func performAtCursor(id: Any, action: @escaping (CGPoint) async -> Void) {
        let pos = self.mouse.virtualCursorPosition
        Task {
            guard let ctx = await self.currentContext() else {
                self.respondError(id: id, message: "No window available to map screenshot coordinates")
                return
            }
            await action(ctx.toCGEventPoint(pixelX: pos.x, pixelY: pos.y))
            self.respond(id: id, result: ["x": Double(pos.x), "y": Double(pos.y)])
        }
    }

    private func handleDrag(id: Any, params: [String: Any]) {
        let dx = CGFloat(params["dx"] as? Double ?? 0)
        let dy = CGFloat(params["dy"] as? Double ?? 0)
        // Milliseconds; a core from before they were sent gets the old 50 ms press.
        let hold = Int(params["hold"] as? Double ?? 50)
        let stay = Int(params["stay"] as? Double ?? 0)
        let startPos = self.mouse.virtualCursorPosition
        let endPos = CGPoint(x: startPos.x + dx, y: startPos.y + dy)
        Task {
            guard let ctx = await self.currentContext() else {
                self.respondError(id: id, message: "No window available to map screenshot coordinates")
                return
            }
            let from = ctx.toCGEventPoint(pixelX: startPos.x, pixelY: startPos.y)
            let to = ctx.toCGEventPoint(pixelX: endPos.x, pixelY: endPos.y)
            await self.mouse.performDrag(from: from, to: to, hold: hold, stay: stay) { t in
                self.mouse.moveCursor(to: CGPoint(
                    x: startPos.x + (endPos.x - startPos.x) * t,
                    y: startPos.y + (endPos.y - startPos.y) * t
                ))
            }
            self.mouse.moveCursor(to: endPos)
            self.respond(id: id, result: ["x": Double(endPos.x), "y": Double(endPos.y)])
        }
    }

    /// A recorded drag: "x,y,t;x,y,t;…", absolute screenshot pixels and
    /// milliseconds since the press. See MouseService.performDragPath.
    private func handleDragPath(id: Any, params: [String: Any]) {
        var pixels: [CGPoint] = []
        var times: [TimeInterval] = []
        for part in (params["path"] as? String ?? "").split(separator: ";") {
            let fields = part.split(separator: ",").compactMap { Double($0) }
            guard fields.count == 3 else { continue }
            // Held inside the window like any other cursor position: a drag
            // that ran off the picture stops at its edge.
            pixels.append(self.mouse.clamped(CGPoint(x: fields[0], y: fields[1])))
            times.append(fields[2] / 1000)
        }
        guard pixels.count >= 2, let endPos = pixels.last else {
            respondError(id: id, message: "A drag path needs at least two points")
            return
        }
        // Captured by value: Swift 5.9 will not let a concurrent closure read
        // the vars themselves.
        Task { [pixels, times] in
            guard let ctx = await self.currentContext() else {
                self.respondError(id: id, message: "No window available to map screenshot coordinates")
                return
            }
            let path = zip(pixels, times).map {
                (point: ctx.toCGEventPoint(pixelX: $0.x, pixelY: $0.y), at: $1)
            }
            self.mouse.moveCursor(to: pixels[0])
            await self.mouse.performDragPath(path) { index in
                self.mouse.moveCursor(to: pixels[index])
            }
            self.mouse.moveCursor(to: endPos)
            self.respond(id: id, result: ["x": Double(endPos.x), "y": Double(endPos.y)])
        }
    }

    private func handleScroll(id: Any, params: [String: Any]) {
        let dx = Int32(params["dx"] as? Double ?? 0)
        let dy = Int32(params["dy"] as? Double ?? 0)
        let pos = self.mouse.virtualCursorPosition
        Task {
            guard let ctx = await self.currentContext() else {
                self.respondError(id: id, message: "No window available to map screenshot coordinates")
                return
            }
            await self.mouse.performScroll(at: ctx.toCGEventPoint(pixelX: pos.x, pixelY: pos.y), dx: dx, dy: dy)
            self.respond(id: id, result: ["x": Double(pos.x), "y": Double(pos.y)])
        }
    }

    /// Opens an application and puts its window in the frame — a macro's
    /// launch(). Started on the main thread because that is where the window
    /// this instance frames may be read; everything long about it happens off
    /// it. See LaunchService.
    private func handleLaunch(id: Any, target: String, gap: Int) {
        DispatchQueue.main.async {
            LaunchService.shared.launch(target: target, gap: gap, fittingTo: self.window) { result in
                switch result {
                case .success(let opened):
                    self.respond(id: id, result: [
                        "app": opened.app,
                        "pid": Int(opened.pid),
                        "fitted": opened.fitted,
                        "note": opened.note,
                    ])
                case .failure(let refusal):
                    self.respondError(id: id, message: refusal.message)
                }
            }
        }
    }

    private func handleScreenshotCapture(id: Any, params: [String: Any]) {
        let withCursor = params["withCursor"] as? Bool ?? true
        let format = params["format"] as? String ?? "png"
        let maxWidth = params["maxWidth"] as? Int ?? 0
        let quality = params["quality"] as? Int ?? 0
        let cropRect: CGRect? = (params["crop"] as? [String: Any]).flatMap { crop in
            guard let x = crop["x"] as? Double,
                  let y = crop["y"] as? Double,
                  let w = crop["width"] as? Double,
                  let h = crop["height"] as? Double else { return nil }
            return CGRect(x: x, y: y, width: w, height: h)
        }

        // The capture itself has to happen on the main thread — it reads the
        // window's geometry, which only the main thread may — but that is all
        // that does. Everything after it is pixels, and pixels are what the
        // encode queue is for: at a watchable frame rate, encoding here would
        // mean the UI and every mouse event queueing behind a picture.
        DispatchQueue.main.async {
            guard let window = self.window,
                  let (image, ctx) = ScreenshotService.shared.captureWindowContentCGImage(window: window)
            else {
                self.respondError(id: id, message: "Screenshot capture failed")
                return
            }
            self.lastContext = ctx
            let cursor = withCursor ? self.mouse.virtualCursorPosition : nil

            self.encodeQueue.async {
                guard let shot = ScreenshotService.shared.encode(
                    image,
                    cursorAt: cursor,
                    scale: ctx.scale,
                    crop: cropRect,
                    maxWidth: maxWidth,
                    format: format,
                    quality: quality
                ) else {
                    self.respondError(id: id, message: "Screenshot encoding failed")
                    return
                }
                self.deliver(id: id, shot: shot)
            }
        }
    }

    /// Sends a captured frame down the frame channel, or — if it is not up —
    /// the JSON-RPC line as base64, which is what every shell did before the
    /// channel existed and what an older core still expects.
    private func deliver(id: Any, shot: ScreenshotService.EncodedShot) {
        let meta: [String: Any] = [
            "width": shot.width,
            "height": shot.height,
            "sourceWidth": shot.sourceWidth,
            "sourceHeight": shot.sourceHeight,
        ]
        // Ids are minted by the core as strings ("go-42"); anything else did
        // not come from a channel-aware core.
        if let requestID = id as? String, frames.send(id: requestID, meta: meta, payload: shot.data) {
            return
        }
        var result = meta
        result["image"] = shot.data.base64EncodedString()
        respond(id: id, result: result)
    }
}
