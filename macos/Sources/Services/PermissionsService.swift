import ApplicationServices
import Cocoa

/// The two macOS privacy grants Pob cannot work without, checked at launch.
///
/// Both fail silently, which is the whole reason this exists. Without
/// Accessibility every event `CGEvent.post` sends is dropped on the way out —
/// and Pob draws its own cursor and walks it to the target itself, so the
/// pointer still moves, the overlay still tracks it, and nothing under it ever
/// hears the click. Without Screen Recording a capture still succeeds and comes
/// back as the desktop picture. Neither raises an error a caller could report,
/// so an ungranted Pob looks like a working Pob that does nothing, and the only
/// place a person can be told is here.
///
/// macOS grants both per app identity, and Pob has two of those: `./launch.sh`
/// runs the binary as a child of a terminal, so its events are attributed to
/// the terminal app and borrow whatever that app was granted, while Pob.app
/// carries its own identity. A dev run usually passes this check without anyone
/// having granted Pob anything; the bundle has to be granted on its own.
enum PermissionsService {
    enum Permission {
        case accessibility
        case screenRecording

        var name: String {
            switch self {
            case .accessibility: return "Accessibility"
            case .screenRecording: return "Screen Recording"
            }
        }

        var isGranted: Bool {
            switch self {
            // What CGEvent.post needs.
            case .accessibility: return AXIsProcessTrusted()
            // What CGWindowListCreateImage / CGDisplayCreateImage need.
            case .screenRecording: return CGPreflightScreenCaptureAccess()
            }
        }

        /// The line the alert lists this one under.
        var detail: String {
            switch self {
            case .accessibility:
                return "to move the pointer, click and type. Nothing prompts for this one: open the pane, press +, and add Pob by hand."
            case .screenRecording:
                return "to capture the screen. macOS prompts the first time Pob captures anything."
            }
        }

        /// The System Settings pane that grants it.
        var settingsURL: URL {
            switch self {
            case .accessibility:
                return URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility")!
            case .screenRecording:
                return URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture")!
            }
        }
    }

    static var missing: [Permission] {
        [.accessibility, .screenRecording].filter { !$0.isGranted }
    }

    /// Asked once per launch, from `applicationDidFinishLaunching`.
    static func checkAtLaunch() {
        let missing = self.missing
        guard !missing.isEmpty else { return }

        AppLogger.error("Permissions not granted: \(missing.map(\.name).joined(separator: ", ")) — "
            + "clicks and keystrokes are dropped without Accessibility, screenshots come back blank without Screen Recording")

        // After the window: an alert with nothing behind it reads as a crash
        // report rather than as something this app is asking for.
        DispatchQueue.main.async { showAlert(missing: missing) }
    }

    // MARK: - The alert

    /// Every permission Pob needs, as a list: a green check beside each one
    /// granted, an "Open Settings" button beside each one not. The buttons open
    /// their pane without closing the alert, and the list is re-read every
    /// second while it is up, so switching Accessibility on turns its row green
    /// in place. Screen Recording only reads as granted after a relaunch.
    private static func showAlert(missing: [Permission]) {
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = missing.count == 1
            ? "Pob needs \(missing[0].name) access"
            : "Pob needs Accessibility and Screen Recording access"

        var text = "macOS is not granting it to this copy of Pob, and neither one fails loudly — "
            + "an ungranted click is dropped on its way out, and an ungranted capture comes back as the desktop picture."
        // The way out of a grant macOS is holding against a copy of Pob that no
        // longer exists. Only worth offering for the bundle: a dev binary has no
        // identity of its own to reset, it borrows the terminal's.
        let bundleID = Bundle.main.bundleIdentifier
        if let bundleID {
            text += "\n\nAlready switched on in the list? Then macOS is holding the grant against an older copy — "
                + "Pob is not signed with a Developer ID, so a rebuilt or upgraded app is a stranger to a grant "
                + "whose switch still reads as on. Resetting clears both (tccutil reset All \(bundleID)) and quits Pob; "
                + "grant them again to the copy you reopen."
        }
        alert.informativeText = text

        // NSAlert stacks its own buttons one above the other whenever it has an
        // accessory view, so the real ones live in the accessory view, side by
        // side: Continue on the left, Reset on the right. The alert keeps one
        // hidden button of its own (it adds an OK if it has none), and a hidden
        // button takes up no room.
        alert.addButton(withTitle: "Continue Anyway")
        alert.buttons[0].isHidden = true
        alert.buttons[0].keyEquivalent = ""

        let continueResponse = NSApplication.ModalResponse.alertFirstButtonReturn
        let resetResponse = NSApplication.ModalResponse.alertSecondButtonReturn
        var targets: [ButtonTarget] = []
        func button(_ title: String, _ response: NSApplication.ModalResponse) -> NSButton {
            let target = ButtonTarget { NSApp.stopModal(withCode: response) }
            targets.append(target)
            let button = NSButton(title: title, target: target, action: #selector(ButtonTarget.fire))
            button.bezelStyle = .rounded
            button.controlSize = .large
            return button
        }

        let continueButton = button("Continue Anyway", continueResponse)
        // Return continues: a stray key press should never quit Pob.
        continueButton.keyEquivalent = "\r"
        var buttons = [continueButton]
        if bundleID != nil {
            buttons.append(button("Reset Permissions and Quit", resetResponse))
        }
        let buttonRow = NSStackView(views: buttons)
        buttonRow.orientation = .horizontal
        buttonRow.distribution = .fillEqually
        buttonRow.spacing = 8

        let list = PermissionList(permissions: [.accessibility, .screenRecording])
        let content = NSStackView(views: [list.view, buttonRow])
        content.orientation = .vertical
        content.alignment = .leading
        content.spacing = 20
        content.translatesAutoresizingMaskIntoConstraints = false
        buttonRow.widthAnchor.constraint(equalTo: list.view.widthAnchor).isActive = true
        let container = NSView()
        container.addSubview(content)
        NSLayoutConstraint.activate([
            content.leadingAnchor.constraint(equalTo: container.leadingAnchor),
            content.topAnchor.constraint(equalTo: container.topAnchor),
        ])
        container.frame.size = content.fittingSize
        alert.accessoryView = container

        let refresh = {
            list.refresh()
            continueButton.title = self.missing.isEmpty ? "Continue" : "Continue Anyway"
        }
        refresh()
        // .common so it fires inside runModal's modal-panel run loop mode.
        let timer = Timer(timeInterval: 1, repeats: true) { _ in refresh() }
        RunLoop.main.add(timer, forMode: .common)
        defer { timer.invalidate() }

        let response = withExtendedLifetime(targets) { alert.runModal() }
        if response == resetResponse, let bundleID {
            resetAndQuit(bundleID: bundleID)
        } else {
            let missing = self.missing
            if !missing.isEmpty {
                AppLogger.error("Permissions: continuing without \(missing.map(\.name).joined(separator: ", "))")
            }
        }
    }

    /// The rows of the alert's accessory view, one per permission.
    private final class PermissionList {
        let view: NSView
        private var rows: [(permission: Permission, status: NSImageView, button: NSButton)] = []
        private var targets: [ButtonTarget] = []

        init(permissions: [Permission]) {
            let width: CGFloat = 420
            let stack = NSStackView()
            stack.orientation = .vertical
            stack.alignment = .leading
            stack.spacing = 12

            for permission in permissions {
                let status = NSImageView()
                status.translatesAutoresizingMaskIntoConstraints = false
                status.symbolConfiguration = NSImage.SymbolConfiguration(pointSize: 16, weight: .regular)
                NSLayoutConstraint.activate([
                    status.widthAnchor.constraint(equalToConstant: 20),
                    status.heightAnchor.constraint(equalToConstant: 20),
                ])

                let name = NSTextField(labelWithString: permission.name)
                name.font = .boldSystemFont(ofSize: NSFont.systemFontSize)

                let detail = NSTextField(wrappingLabelWithString: permission.detail.prefix(1).uppercased()
                    + permission.detail.dropFirst())
                detail.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
                detail.textColor = .secondaryLabelColor
                detail.preferredMaxLayoutWidth = width - 150

                let texts = NSStackView(views: [name, detail])
                texts.orientation = .vertical
                texts.alignment = .leading
                texts.spacing = 2

                let target = ButtonTarget { PermissionsService.openSettings(for: permission) }
                targets.append(target)
                let button = NSButton(title: "Open Settings", target: target, action: #selector(ButtonTarget.fire))
                button.bezelStyle = .rounded
                button.setContentHuggingPriority(.required, for: .horizontal)
                button.setContentCompressionResistancePriority(.required, for: .horizontal)

                let row = NSStackView(views: [status, texts, button])
                row.orientation = .horizontal
                row.alignment = .top
                row.spacing = 8
                row.translatesAutoresizingMaskIntoConstraints = false
                stack.addArrangedSubview(row)
                row.widthAnchor.constraint(equalToConstant: width).isActive = true

                rows.append((permission, status, button))
            }

            view = stack
            refresh()
        }

        func refresh() {
            for row in rows {
                let granted = row.permission.isGranted
                if granted {
                    row.status.image = NSImage(systemSymbolName: "checkmark.circle.fill",
                                               accessibilityDescription: "Granted")
                    row.status.contentTintColor = .systemGreen
                } else {
                    row.status.image = NSImage(systemSymbolName: "circle",
                                               accessibilityDescription: "Not granted")
                    row.status.contentTintColor = .tertiaryLabelColor
                }
                row.button.isHidden = granted
            }
        }
    }

    private final class ButtonTarget: NSObject {
        let action: () -> Void
        init(_ action: @escaping () -> Void) { self.action = action }
        @objc func fire() { action() }
    }

    private static func openSettings(for permission: Permission) {
        // Asking first matters for Screen Recording: an app that has never
        // asked has no row in that pane to switch on. Accessibility takes any
        // app added with +, so it needs nothing beforehand.
        if permission == .screenRecording {
            _ = CGRequestScreenCaptureAccess()
        }
        NSWorkspace.shared.open(permission.settingsURL)
    }

    // MARK: - Reset

    private static func resetAndQuit(bundleID: String) {
        let reset = runReset(bundleID: bundleID)

        let alert = NSAlert()
        alert.alertStyle = reset ? .informational : .warning
        alert.messageText = reset ? "Permissions reset" : "Could not reset the permissions"
        alert.informativeText = reset
            ? "macOS is no longer holding a grant for \(bundleID). Reopen Pob, add it under Accessibility, "
            + "and allow Screen Recording when it asks."
            : "Run this in a terminal instead, then reopen Pob:\n\ntccutil reset All \(bundleID)"
        alert.addButton(withTitle: "Quit Pob")
        alert.runModal()

        NSApplication.shared.terminate(nil)
    }

    /// `tccutil reset All <bundle id>` — every service at once, so the two Pob
    /// needs are cleared without naming them (`Accessibility` and
    /// `ScreenCapture`, if they ever need naming separately).
    ///
    /// tccutil exits 0 whether or not it found anything to clear, so a true
    /// return says the command ran, not that a grant was there to remove. The
    /// check that it worked is Screen Recording prompting again.
    private static func runReset(bundleID: String) -> Bool {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/tccutil")
        process.arguments = ["reset", "All", bundleID]
        do {
            try process.run()
            process.waitUntilExit()
        } catch {
            AppLogger.error("Permissions: could not run tccutil reset All \(bundleID) — \(error.localizedDescription)")
            return false
        }
        guard process.terminationStatus == 0 else {
            AppLogger.error("Permissions: tccutil reset All \(bundleID) exited \(process.terminationStatus)")
            return false
        }
        AppLogger.event("Permissions reset (tccutil reset All \(bundleID))")
        return true
    }
}
