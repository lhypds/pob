import AppKit
import Combine
import SwiftUI

/// The IO dialog: where this instance's frame comes from and where its clicks
/// go — the window, another Pob, or a camera pointed at a screen and a
/// pico-hid board behind it. The toolbar's IO button puts it up as a sheet.
///
/// What it edits is the instance's io.json, which the Go core owns: the dialog
/// reads it, writes it and asks for the camera's picture through
/// `CoreBridge.ioRequest`, and keeps nothing of its own. See docs/Pob/18_IO.md.
struct IOSettingsView: View {
    @ObservedObject var bridge: CoreBridge
    @StateObject private var model = IOSettingsModel()
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline) {
                Text("IO").font(.headline)
                Spacer()
                Text(model.stateText)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundColor(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(model.stateDetail)
            }
            .padding(.horizontal, 20)
            .padding(.top, 16)
            .padding(.bottom, 12)

            // No scrolling: the sheet is as tall as the mode it is showing
            // needs, the hardware one included.
            VStack(alignment: .leading, spacing: 14) {
                HStack(spacing: 8) {
                    Picker("", selection: $model.mode) {
                        Text("Local").tag("local")
                        Text("Pob").tag("pob")
                        Text("Hardware").tag("hardware")
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    HelpButton(text: IOSettingsModel.hints[model.mode] ?? "")
                }

                // Local has no form of its own, so its description stands in
                // the sheet rather than behind the ? alone.
                if model.mode == "local" {
                    Text(IOSettingsModel.hints["local"] ?? "")
                        .font(.system(size: 12))
                        .foregroundColor(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if model.mode == "pob" { pobSection }
                if model.mode == "hardware" {
                    hardwareSection
                    calibrationSection
                }
            }
            .padding(.horizontal, 20)
            .padding(.bottom, 12)
            .fixedSize(horizontal: false, vertical: true)

            Divider()
            HStack(spacing: 12) {
                Text(model.note)
                    .font(.system(size: 11))
                    .foregroundColor(model.noteIsError ? .red : .secondary)
                    .lineLimit(2)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                Spacer(minLength: 8)
                Button("Close") { model.close { dismiss() } }
                    .keyboardShortcut(.cancelAction)
                    .disabled(model.busy)
                    .help("Close, putting back what was applied on its own — a corner dropped or nudged, a lens slider — since the last Apply")
                Button("Apply") { model.apply() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(model.busy || !model.loaded)
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 12)
        }
        .frame(width: 640)
        .onAppear { model.start(bridge: bridge) }
        .onDisappear { model.stop() }
        // The mode can change under the dialog — `pob io local` from a
        // terminal — and the pictures are of whatever is running now.
        .onChange(of: bridge.ioMode) { mode in model.modeChanged(to: mode) }
        // A camera picked is a camera shown, before Apply: the picture is
        // how one camera is told from another.
        .onChange(of: model.mode) { _ in model.pickChanged() }
        .onChange(of: model.kind) { _ in model.pickChanged() }
        .onChange(of: model.device) { _ in model.pickChanged() }
    }

    // MARK: - Pob

    private var pobSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            row("Address") {
                TextField("http://192.168.1.41:8033", text: $model.pobURL)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                Button("Check") { model.probe() }
                    .disabled(model.probing || model.pobURL.trimmingCharacters(in: .whitespaces).isEmpty)
                HelpButton(text: "The other machine's instance address — what its toolbar badge copies and `pob status` prints. Its frame is read from there and every click and key is sent there.")
            }
        }
    }

    // MARK: - Hardware

    private var hardwareSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            row("Input") {
                Picker("", selection: $model.kind) {
                    Text("Webcam").tag("webcam")
                    Text("Image URL").tag("url")
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(width: 220)
                Spacer()
            }
            if model.kind == "webcam" {
                row("Camera") {
                    Picker("", selection: $model.device) {
                        ForEach(model.deviceChoices, id: \.id) { choice in
                            Text(choice.label).tag(choice.id)
                        }
                    }
                    .labelsHidden()
                    Button("Refresh") { model.refreshDevices() }
                        .disabled(model.listing)
                        .help("Look for cameras again")
                }
                row("Size / fps") {
                    Picker("", selection: $model.size) {
                        ForEach(model.sizeChoices, id: \.self) { size in
                            Text(size.isEmpty ? "auto — the camera's own" : size).tag(size)
                        }
                    }
                    .labelsHidden()
                    .frame(width: 210)
                    Picker("", selection: $model.fps) {
                        ForEach(model.fpsChoices, id: \.self) { fps in
                            Text(fps.isEmpty ? "auto" : "\(fps) fps").tag(fps)
                        }
                    }
                    .labelsHidden()
                    .frame(width: 110)
                    if model.listingFormats {
                        ProgressView().controlSize(.small)
                    }
                    Spacer()
                    HelpButton(text: "What the camera captures at, as it says it can. Auto is its own choice, which for a capture card may be less than it can do: pick the largest size for the sharpest picture of the screen. The list is read from the camera when it is picked.")
                }
            } else {
                row("Picture") {
                    TextField("http://camera.local/snapshot.jpg — or an MJPEG stream", text: $model.inputURL)
                        .textFieldStyle(.roundedBorder)
                        .font(.system(size: 12, design: .monospaced))
                }
            }
            row("Screen") {
                TextField("1920", text: $model.screenWidth)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 80)
                Text("×").foregroundColor(.secondary)
                TextField("1080", text: $model.screenHeight)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 80)
                HelpButton(text: "Required: the resolution of the screen the camera is looking at. The straightened frame is rendered at exactly this size, so a pixel in the frame is a pixel on that screen, and the board puts the pointer in those pixels — its SCREEN_WIDTH and SCREEN_HEIGHT must be the same.")
                Spacer()
            }
            row("Output") {
                BoardField(placeholder: "http://192.168.1.50 — the pico-hid board's address",
                           boards: model.boards, url: $model.outputURL)
                Button(model.scanning ? "Scanning…" : "Scan") { model.scan() }
                    .disabled(model.scanning)
                    .help("Look for pico-hid boards on the local network")
            }
            row("Mouse") {
                Picker("", selection: $model.mouse) {
                    Text("Absolute").tag("absolute")
                    Text("Relative").tag("relative")
                    Text("Follow").tag("follow")
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(width: 300)
                HelpButton(text: IOSettingsModel.mouseHints[model.mouse] ?? "")
                Spacer()
            }
        }
    }

    // MARK: - Calibration

    private var calibrationSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline) {
                Text("Calibration").font(.subheadline.weight(.semibold))
                HelpButton(text: "Put the four corners on the four corners of the screen in the camera's picture — top-left, top-right, bottom-right, bottom-left — and the picture on the right is what the agent sees. Drag a corner to move it, or click it and use the arrows to nudge it a camera pixel at a time; hold an arrow to keep going. A wide lens bows the screen's edges outward; a little negative k1 bows them back. Auto-detect finds the brightest large region, which is nearly always the screen, and is a start to nudge.")
                Text(model.calibrationStatus)
                    .font(.system(size: 11))
                    .foregroundColor(model.calibrationIsError ? .red : .secondary)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
            HStack(alignment: .top, spacing: 12) {
                picture(caption: "camera — drag the corners onto the screen's", empty: model.rawEmpty) {
                    if let raw = model.rawImage {
                        CornerEditor(image: raw, corners: $model.corners, selected: $model.selectedCorner) { model.cornersDropped() }
                    }
                }
                picture(caption: bridge.ioFrameSource.width > 0 && model.appliedMode == "hardware"
                    ? "straightened — \(Int(bridge.ioFrameSource.width))×\(Int(bridge.ioFrameSource.height))"
                    : "straightened",
                    empty: model.appliedMode == "hardware" ? (bridge.ioFrame == nil ? (bridge.ioError.isEmpty ? "Waiting for a frame…" : bridge.ioError) : "") : "Apply to see the frame.") {
                    if model.appliedMode == "hardware", let frame = bridge.ioFrame {
                        Image(decorative: frame, scale: 1)
                            .resizable()
                            .aspectRatio(contentMode: .fit)
                    }
                }
            }
            row("Corners") {
                Button("Auto-detect") { model.detect() }
                    .disabled(model.detecting)
                Button("Reset") { model.resetCorners() }
                Spacer()
                Text(model.selectedCorner.map { "\(CornerEditor.labels[$0]) —" } ?? "click a corner to nudge it")
                    .font(.system(size: 11))
                    .foregroundColor(.secondary)
                HStack(spacing: 2) {
                    NudgeButton(symbol: "arrow.left") { model.nudge(-1, 0) }
                    NudgeButton(symbol: "arrow.up") { model.nudge(0, -1) }
                    NudgeButton(symbol: "arrow.down") { model.nudge(0, 1) }
                    NudgeButton(symbol: "arrow.right") { model.nudge(1, 0) }
                }
                .disabled(model.selectedCorner == nil || model.rawImage == nil)
            }
            row("Lens") {
                HStack(spacing: 14) {
                    lensSlider("k1", $model.k1)
                    lensSlider("k2", $model.k2)
                }
            }
        }
    }

    private func lensSlider(_ name: String, _ value: Binding<Double>) -> some View {
        HStack(spacing: 6) {
            Text(name).foregroundStyle(.secondary)
            Slider(value: value, in: -0.5 ... 0.5, step: 0.005) { editing in
                if !editing { model.lensDropped() }
            }
            Text(String(format: "%.3f", value.wrappedValue))
                .font(.system(size: 11, design: .monospaced))
                .frame(width: 52, alignment: .trailing)
        }
    }

    /// One of the two pictures: black, 16:10, with whatever is drawn fitted
    /// into it and a line underneath saying what it is.
    private func picture<Content: View>(caption: String, empty: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            ZStack {
                Color.black
                content()
                if !empty.isEmpty {
                    Text(empty)
                        .font(.system(size: 11))
                        .foregroundColor(.white.opacity(0.8))
                        .multilineTextAlignment(.center)
                        .padding(8)
                        // A note over a picture still up must not take
                        // the presses meant for the corners under it.
                        .allowsHitTesting(false)
                }
            }
            .aspectRatio(16.0 / 10.0, contentMode: .fit)
            .cornerRadius(4)
            Text(caption)
                .font(.system(size: 11))
                .foregroundColor(.secondary)
                .lineLimit(1)
        }
        .frame(maxWidth: .infinity)
    }

    private func row<Content: View>(_ label: String, @ViewBuilder content: () -> Content) -> some View {
        HStack(alignment: .center, spacing: 8) {
            Text(label)
                .foregroundColor(.secondary)
                .frame(width: 76, alignment: .trailing)
            content()
        }
    }

}

/// A ? in a circle: the help for whatever it sits beside, in a popover when
/// clicked, so the form itself is only the form.
private struct HelpButton: View {
    let text: String
    @State private var shown = false

    var body: some View {
        Button { shown.toggle() } label: {
            Image(systemName: "questionmark.circle")
                .foregroundColor(.secondary)
        }
        .buttonStyle(.borderless)
        .help("What is this?")
        .popover(isPresented: $shown, arrowEdge: .bottom) {
            Text(text)
                .font(.system(size: 12))
                .frame(width: 320, alignment: .leading)
                .fixedSize(horizontal: false, vertical: true)
                .padding(12)
        }
    }
}

/// One of the calibration's arrows: a step when pressed, and more while it is
/// held, the way a key repeats.
private struct NudgeButton: View {
    let symbol: String
    let step: () -> Void
    @Environment(\.isEnabled) private var enabled
    @State private var timer: Timer?
    @State private var pressed = false

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 11, weight: .semibold))
            .frame(width: 26, height: 22)
            .background(RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(pressed ? 0.2 : 0.08)))
            .foregroundColor(enabled ? .primary : .secondary.opacity(0.5))
            .contentShape(Rectangle())
            .gesture(
                DragGesture(minimumDistance: 0)
                    .onChanged { _ in
                        guard enabled, !pressed else { return }
                        pressed = true
                        step()
                        // A pause before repeating, as a key has, so one click
                        // is one step.
                        timer = Timer.scheduledTimer(withTimeInterval: 0.4, repeats: false) { _ in
                            timer = Timer.scheduledTimer(withTimeInterval: 0.05, repeats: true) { _ in step() }
                        }
                    }
                    .onEnded { _ in
                        pressed = false
                        timer?.invalidate()
                        timer = nil
                    }
            )
            .onDisappear { timer?.invalidate() }
    }
}

/// The board's address: typed, or picked from the boards a scan found. A
/// combo box, which SwiftUI has none of. Its rows name the board; what picking
/// one puts in the field is the address alone.
private struct BoardField: NSViewRepresentable {
    let placeholder: String
    let boards: [IOSettingsModel.Board]
    @Binding var url: String

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> NSComboBox {
        let box = NSComboBox()
        box.placeholderString = placeholder
        box.font = .monospacedSystemFont(ofSize: 12, weight: .regular)
        box.completes = false
        box.delegate = context.coordinator
        box.setContentHuggingPriority(.defaultLow, for: .horizontal)
        box.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        return box
    }

    func updateNSView(_ box: NSComboBox, context: Context) {
        context.coordinator.field = self
        if context.coordinator.listed != boards {
            context.coordinator.listed = boards
            box.removeAllItems()
            box.addItems(withObjectValues: boards.map(\.label))
            box.numberOfVisibleItems = min(8, max(1, boards.count))
        }
        if !context.coordinator.picking, box.stringValue != url { box.stringValue = url }
    }

    final class Coordinator: NSObject, NSComboBoxDelegate {
        var field: BoardField
        var listed: [IOSettingsModel.Board] = []
        var picking = false

        init(_ field: BoardField) { self.field = field }

        func controlTextDidChange(_ notification: Notification) {
            guard let box = notification.object as? NSComboBox else { return }
            field.url = box.stringValue
        }

        func comboBoxSelectionDidChange(_ notification: Notification) {
            guard let box = notification.object as? NSComboBox,
                  listed.indices.contains(box.indexOfSelectedItem) else { return }
            let url = listed[box.indexOfSelectedItem].url
            picking = true
            // The box writes the row's own text into the field after this
            // returns. Deselected, so the same row can be picked again.
            DispatchQueue.main.async {
                self.picking = false
                if box.indexOfSelectedItem >= 0 { box.deselectItem(at: box.indexOfSelectedItem) }
                box.stringValue = url
                self.field.url = url
            }
        }
    }
}

/// The camera's picture with the screen's four corners over it. A press takes
/// the nearest corner within reach, a drag moves it, and letting go reports
/// the drop — which applies on its own, so the straightened picture beside it
/// shows the result as it is made.
///
/// It fills the whole black box the picture sits in, not just the picture:
/// a corner may lie a little past the picture's edge, or in the bars a
/// picture of another shape leaves, and is still drawn there, so it has to be
/// pressable there too.
private struct CornerEditor: View {
    let image: CGImage
    @Binding var corners: [CGPoint]
    /// The corner the arrows nudge: the one last clicked or dragged.
    @Binding var selected: Int?
    let onDrop: () -> Void

    /// The corner the press took, if it took one.
    @State private var dragging: Int? = nil
    /// Where the press was from the corner it took, so a click on a handle
    /// selects it without moving it.
    @State private var grab = CGSize.zero
    /// True while a press is down. SwiftUI puts it back by itself when the
    /// gesture ends or is cancelled — a cancelled drag never reaches
    /// onEnded, and a `dragging` left over from one hid its handle and sent
    /// the next press to the wrong corner.
    @GestureState private var pressing = false

    private static let handle: CGFloat = 9
    static let labels = ["TL", "TR", "BR", "BL"]

    var body: some View {
        GeometryReader { geo in
            let frame = Self.fitted(CGSize(width: image.width, height: image.height), in: geo.size)
            let points = corners.map { CGPoint(x: frame.minX + $0.x * frame.width, y: frame.minY + $0.y * frame.height) }
            ZStack {
                Image(decorative: image, scale: 1)
                    .resizable()
                    .frame(width: frame.width, height: frame.height)
                    .position(x: frame.midX, y: frame.midY)
                // The quad: white over black so it reads on any picture.
                quad(points).stroke(Color.black.opacity(0.7), lineWidth: 3)
                quad(points).stroke(Color.white, lineWidth: 1.5)
                // The corner being dragged shows none: the handle would sit
                // on the very corner it is put on.
                ForEach(0 ..< points.count, id: \.self) { i in
                    if !(pressing && i == dragging) { ZStack {
                        Circle().fill(i == selected ? Color.accentColor : Color.white.opacity(0.9))
                        Circle().stroke(i == selected ? Color.white : Color.black, lineWidth: 1.5)
                        Text(Self.labels[i])
                            .font(.system(size: 8, weight: .semibold))
                            .foregroundColor(i == selected ? .white : .black)
                    }
                    .frame(width: Self.handle * 2, height: Self.handle * 2)
                    .position(points[i]) }
                }
            }
            // Drawn, not touched: the presses go to the layer over it, which
            // takes the label's as readily as the ring's.
            .allowsHitTesting(false)
            .overlay(Color.clear.contentShape(Rectangle()).gesture(
                DragGesture(minimumDistance: 0)
                    .updating($pressing) { _, state, _ in state = true }
                    .onChanged { value in
                        if dragging == nil {
                            let start = value.startLocation
                            let nearest = points.enumerated().min { a, b in
                                hypot(a.element.x - start.x, a.element.y - start.y) < hypot(b.element.x - start.x, b.element.y - start.y)
                            }
                            guard let nearest,
                                  hypot(nearest.element.x - start.x, nearest.element.y - start.y) <= Self.handle * 2.5 else { return }
                            dragging = nearest.offset
                            selected = nearest.offset
                            grab = CGSize(width: nearest.element.x - start.x, height: nearest.element.y - start.y)
                        }
                        guard let index = dragging, frame.width > 0, frame.height > 0 else { return }
                        // A little past the picture's edge is allowed: a
                        // screen corner the camera just misses is still a
                        // corner.
                        corners[index] = CGPoint(
                            x: min(1.2, max(-0.2, (value.location.x + grab.width - frame.minX) / frame.width)),
                            y: min(1.2, max(-0.2, (value.location.y + grab.height - frame.minY) / frame.height))
                        )
                    }
            ))
            // Ended or cancelled, the press is over either way: the corner
            // it took is let go, and a drop it made is applied.
            .onChange(of: pressing) { down in
                guard !down, dragging != nil else { return }
                dragging = nil
                onDrop()
            }
        }
    }

    /// Where a picture of `size` sits when fitted into `box`, centred.
    private static func fitted(_ size: CGSize, in box: CGSize) -> CGRect {
        guard size.width > 0, size.height > 0, box.width > 0, box.height > 0 else { return CGRect(origin: .zero, size: box) }
        let scale = min(box.width / size.width, box.height / size.height)
        let fit = CGSize(width: size.width * scale, height: size.height * scale)
        return CGRect(x: (box.width - fit.width) / 2, y: (box.height - fit.height) / 2, width: fit.width, height: fit.height)
    }

    private func quad(_ points: [CGPoint]) -> Path {
        var path = Path()
        guard let first = points.first else { return path }
        path.move(to: first)
        for point in points.dropFirst() { path.addLine(to: point) }
        path.closeSubpath()
        return path
    }
}

/// The dialog's state: the form's fields, filled from the core's config and
/// read back into it on Apply.
final class IOSettingsModel: ObservableObject {
    static let hints: [String: String] = [
        "local": "The window: the frame is what the window stands over, and the clicks are this machine's. The default.",
        "pob": "Another Pob's view and control, by its address. The frame is read from it, and every click and key is sent to it; this window shows that frame.",
        "hardware": "A camera pointed at a screen and a pico-hid board plugged into the machine behind it. The camera's picture is straightened into that screen's own pixels; this window shows the result.",
    ]
    static let mouseHints: [String: String] = [
        "absolute": "The board puts the pointer where you click on the picture. It needs MOUSE_ABSOLUTE=1, and the Screen above as SCREEN_WIDTH and SCREEN_HEIGHT, in its settings.toml.",
        "relative": "The board moves the pointer by so much, as any USB mouse does, and the window is a touchpad for it, as the control page is: drag to move the pointer, tap to click where it is, tap then press again and move to drag. Nothing to set on the board; turn pointer acceleration off on the machine behind it for the agent's moves to land.",
        "follow": "Your own mouse is the target's: over the picture your pointer is hidden and the target's follows it, and a press, a drag, a right click or the wheel happen where it is. Positions absolutely, so the board needs the same settings.toml as Absolute.",
    ]
    static let defaultCorners = [CGPoint(x: 0.1, y: 0.1), CGPoint(x: 0.9, y: 0.1), CGPoint(x: 0.9, y: 0.9), CGPoint(x: 0.1, y: 0.9)]

    struct DeviceChoice { let id: String; let label: String }

    /// A pico-hid board a scan found. Older firmware does not give its id.
    struct Board: Equatable {
        let url: String
        let id: String
        var label: String { id.isEmpty ? url : "\(id) — \(url)" }
    }

    @Published var mode = "local"
    @Published var pobURL = ""
    @Published var kind = "webcam"
    @Published var device = ""
    @Published var size = ""
    @Published var fps = ""
    @Published var inputURL = ""
    // No size is guessed: it has to be the target's own, and match the board.
    @Published var screenWidth = ""
    @Published var screenHeight = ""
    @Published var outputURL = ""
    @Published var mouse = "absolute"
    @Published var k1 = 0.0
    @Published var k2 = 0.0
    @Published var corners = IOSettingsModel.defaultCorners
    @Published var selectedCorner: Int?
    /// The camera picture's own size, which a nudge's one pixel is of.
    private var rawSource = CGSize.zero
    /// The config as it was when the dialog opened or Apply was last pressed,
    /// for Close to put back, and whether the dialog has applied anything on
    /// its own since — a corner dropped or nudged, a lens slider let go.
    private var kept: [String: Any]?
    private var unkept = false
    /// A nudge applies once the arrows have rested, not at every step.
    private var nudgeApply: DispatchWorkItem?

    @Published var devices: [DeviceChoice] = []
    @Published var rawImage: CGImage?
    @Published var rawEmpty = ""

    @Published var loaded = false
    @Published var busy = false
    @Published var probing = false
    @Published var listing = false
    /// What each camera captures at, by device, as the core read it.
    @Published private var formats: [String: [(size: String, fps: [Int])]] = [:]
    @Published var listingFormats = false
    @Published var scanning = false
    @Published var boards: [Board] = []
    @Published var detecting = false
    @Published var note = ""
    @Published var noteIsError = false
    @Published var stateText = ""
    @Published var stateDetail = ""
    @Published var calibrationStatus = ""
    @Published var calibrationIsError = false
    /// The mode on the machine, as opposed to the one picked in the form: the
    /// straightened picture is of what is running. The camera's own picture
    /// is of the camera picked in the form, applied or not.
    @Published var appliedMode = "local"

    private weak var bridge: CoreBridge?
    /// The config as the core last gave it, so what the form does not show is
    /// handed back as it came.
    private var config: [String: Any] = [:]
    private var rawBusy = false
    /// Whether the cameras have been asked for, which happens by itself once
    /// in the life of the dialog; after that it is the Refresh button's.
    private var listed = false

    /// Whether the form has a camera picked — which the core opens for the
    /// picture without it being applied.
    private var previewing: Bool { mode == "hardware" && kind == "webcam" }

    /// Whether there is a camera's picture to ask for: the picked camera's,
    /// or the running source's.
    private var hasRaw: Bool { previewing || appliedMode == "hardware" }

    /// The camera as picked in the form, for the core to show — nil when the
    /// picture is the running source's.
    private var pickedCamera: [String: Any]? {
        guard previewing else { return nil }
        return ["device": device,
                "size": size.trimmingCharacters(in: .whitespaces),
                "fps": Int(fps.trimmingCharacters(in: .whitespaces)) ?? 0]
    }

    /// What `pickedCamera` shows, to tell a picture that arrives after the
    /// pick has moved on.
    private var pickKey: String { previewing ? "camera \(device)" : "running" }

    private static let noRaw = "Apply to see the camera."

    /// The camera picker's rows: the first camera, the ones found, and the one
    /// io.json names even when it is not plugged in right now.
    var deviceChoices: [DeviceChoice] {
        var rows = [DeviceChoice(id: "", label: "default")]
        rows += devices.filter { !$0.id.isEmpty }
        if !device.isEmpty, !rows.contains(where: { $0.id == device }) {
            rows.append(DeviceChoice(id: device, label: device))
        }
        return rows
    }

    /// The sizes offered: auto, then the camera's, largest first, and the one
    /// io.json names even when the camera does not list it.
    var sizeChoices: [String] {
        var rows = [""] + (formats[device] ?? []).map(\.size)
        let size = self.size.trimmingCharacters(in: .whitespaces)
        if !size.isEmpty, !rows.contains(size) { rows.append(size) }
        return rows
    }

    /// The rates offered: auto, then those the size picked takes — or any size
    /// takes, at auto — fastest first, and the one io.json names.
    var fpsChoices: [String] {
        let list = formats[device] ?? []
        let rates = size.isEmpty ? list.flatMap(\.fps) : list.first { $0.size == size }?.fps ?? []
        var rows = [""] + Array(Set(rates)).sorted(by: >).map(String.init)
        let fps = self.fps.trimmingCharacters(in: .whitespaces)
        if !fps.isEmpty, fps != "0", !rows.contains(fps) { rows.append(fps) }
        return rows
    }

    /// Reads what the picked camera captures at, once a camera.
    private func loadFormats(again: Bool = false) {
        guard let bridge, previewing, !listingFormats else { return }
        if again { formats[device] = nil }
        guard formats[device] == nil else { return }
        let asked = device
        listingFormats = true
        bridge.ioRequest("formats", ["device": asked]) { [weak self] result in
            guard let self else { return }
            self.listingFormats = false
            if case let .success(body) = result {
                self.formats[asked] = (body["formats"] as? [[String: Any]] ?? []).map {
                    (size: $0["size"] as? String ?? "", fps: ($0["fps"] as? [Any] ?? []).compactMap { ($0 as? NSNumber)?.intValue })
                }
            }
            // The pick moved on while this was out.
            if asked != self.device { self.loadFormats() }
        }
    }

    /// The tick the camera's picture is refetched on. The model's own, not
    /// the view's: the view is rebuilt every time the bridge publishes — which
    /// with a remote frame in the window is many times a second — and a timer
    /// that belongs to it starts over each time and never gets to fire.
    private var pictureTimer: Timer?

    deinit { pictureTimer?.invalidate() }

    func stop() {
        pictureTimer?.invalidate()
        pictureTimer = nil
        // A nudge still waiting is dropped: Close takes it back anyway.
        nudgeApply?.cancel()
        nudgeApply = nil
    }

    func start(bridge: CoreBridge) {
        if pictureTimer == nil {
            let timer = Timer(timeInterval: 0.5, repeats: true) { [weak self] _ in self?.refreshRaw() }
            RunLoop.main.add(timer, forMode: .common)
            pictureTimer = timer
        }
        guard self.bridge == nil else { return }
        self.bridge = bridge
        bridge.ioRequest("config") { [weak self] result in
            guard let self else { return }
            switch result {
            case let .success(body):
                self.fill(body["config"] as? [String: Any] ?? [:])
                self.kept = self.config
                self.show(state: body["state"] as? [String: Any])
                self.loaded = true
                self.listDevicesOnce()
                self.refreshRaw()
            case let .failure(error):
                self.say("Cannot read the IO config: \(error.message)", bad: true)
            }
        }
    }

    // MARK: - Form and config

    private func fill(_ cfg: [String: Any]) {
        config = cfg
        mode = cfg["mode"] as? String ?? "local"
        pobURL = (cfg["pob"] as? [String: Any])?["url"] as? String ?? ""
        let hardware = cfg["hardware"] as? [String: Any] ?? [:]
        let input = hardware["input"] as? [String: Any] ?? [:]
        let output = hardware["output"] as? [String: Any] ?? [:]
        kind = input["kind"] as? String ?? "webcam"
        device = input["device"] as? String ?? ""
        size = input["size"] as? String ?? ""
        let rate = Self.number(input["fps"])
        fps = rate > 0 ? String(Int(rate)) : ""
        inputURL = input["url"] as? String ?? ""
        let screen = input["screen"] as? [Any] ?? []
        let sized = screen.count == 2 && Self.number(screen[0]) > 0 && Self.number(screen[1]) > 0
        screenWidth = sized ? String(Int(Self.number(screen[0]))) : ""
        screenHeight = sized ? String(Int(Self.number(screen[1]))) : ""
        k1 = Self.number(input["k1"])
        k2 = Self.number(input["k2"])
        let points = (input["corners"] as? [[String: Any]] ?? []).map {
            CGPoint(x: Self.number($0["x"]), y: Self.number($0["y"]))
        }
        corners = points.count == 4 ? points : Self.defaultCorners
        outputURL = output["url"] as? String ?? ""
        let m = output["mouse"] as? String ?? ""
        mouse = ["relative", "follow"].contains(m) ? m : "absolute"
    }

    private func read() -> [String: Any] {
        var cfg = config
        cfg["mode"] = mode
        var pob = cfg["pob"] as? [String: Any] ?? [:]
        pob["url"] = pobURL.trimmingCharacters(in: .whitespaces)
        cfg["pob"] = pob
        var hardware = cfg["hardware"] as? [String: Any] ?? [:]
        var input = hardware["input"] as? [String: Any] ?? [:]
        var output = hardware["output"] as? [String: Any] ?? [:]
        input["kind"] = kind
        input["device"] = device
        input["size"] = size.trimmingCharacters(in: .whitespaces)
        input["fps"] = Int(fps.trimmingCharacters(in: .whitespaces)) ?? 0
        input["url"] = inputURL.trimmingCharacters(in: .whitespaces)
        input["screen"] = [Int(screenWidth.trimmingCharacters(in: .whitespaces)) ?? 0,
                           Int(screenHeight.trimmingCharacters(in: .whitespaces)) ?? 0]
        input["corners"] = corners.map { ["x": Double($0.x), "y": Double($0.y)] }
        input["k1"] = k1
        input["k2"] = k2
        output["url"] = outputURL.trimmingCharacters(in: .whitespaces)
        output["mouse"] = mouse
        output["mouse_scale"] = nil // gone: the board positions absolutely
        hardware["input"] = input
        hardware["output"] = output
        cfg["hardware"] = hardware
        return cfg
    }

    private static func number(_ value: Any?) -> Double {
        (value as? NSNumber)?.doubleValue ?? 0
    }

    // MARK: - Apply and state

    /// Writes the form to the machine. Quiet when it is the dialog's own doing
    /// — a corner dropped, a lens slider let go — rather than the Apply button.
    func apply(quiet: Bool = false) {
        guard let bridge, loaded else { return }
        let cfg = read()
        let wanted = mode
        busy = true
        bridge.ioRequest("set", ["config": cfg]) { [weak self] result in
            guard let self else { return }
            self.busy = false
            switch result {
            case let .success(body):
                // Only what the core holds, not the form: fields typed since
                // are not thrown away by an apply that a corner drop made.
                self.config = body["config"] as? [String: Any] ?? cfg
                // Apply keeps; what the dialog applies on its own is only
                // tried, and Close takes it back.
                if quiet {
                    self.unkept = true
                } else {
                    self.kept = self.config
                    self.unkept = false
                }
                self.show(state: body["state"] as? [String: Any])
                if !quiet {
                    self.say(wanted == "local" ? "Back to the window." : "Applied — the window now shows the remote frame.")
                }
                self.refreshRaw()
            case let .failure(error):
                self.say(error.message, bad: true)
            }
        }
    }

    private func show(state: [String: Any]?) {
        guard let state else { return }
        let mode = state["mode"] as? String ?? "local"
        appliedMode = mode
        var text = mode
        if let label = state["label"] as? String, !label.isEmpty { text += " — \(label)" }
        let width = Int(Self.number(state["width"]))
        let height = Int(Self.number(state["height"]))
        if width > 0 { text += " — \(width)×\(height)" }
        stateText = text
        let detail = state["detail"] as? String ?? ""
        let error = state["error"] as? String ?? ""
        stateDetail = detail
        calibrationStatus = error.isEmpty ? detail : error
        calibrationIsError = !error.isEmpty
        if !hasRaw {
            rawImage = nil
            rawEmpty = Self.noRaw
        }
    }

    private func say(_ text: String, bad: Bool = false) {
        note = text
        noteIsError = bad
    }

    // MARK: - The other Pob

    func probe() {
        guard let bridge else { return }
        probing = true
        bridge.ioRequest("probe", ["url": pobURL.trimmingCharacters(in: .whitespaces)]) { [weak self] result in
            guard let self else { return }
            self.probing = false
            switch result {
            case let .success(body):
                self.say("Found \(body["instance"] as? String ?? "a Pob") at \(body["url"] as? String ?? self.pobURL).")
            case let .failure(error):
                self.say(error.message, bad: true)
            }
        }
    }

    // MARK: - Cameras

    /// Fills the camera list the first time it is on show.
    private func listDevicesOnce() {
        guard previewing, !listed else { return }
        loadDevices()
    }

    func refreshDevices() {
        say("")
        loadDevices()
        loadFormats(again: true)
    }

    private func loadDevices() {
        guard let bridge, !listing else { return }
        listing = true
        listed = true
        bridge.ioRequest("devices") { [weak self] result in
            guard let self else { return }
            self.listing = false
            switch result {
            case let .success(body):
                self.devices = (body["devices"] as? [[String: Any]] ?? []).map {
                    let id = $0["id"] as? String ?? ""
                    let name = $0["name"] as? String ?? id
                    return DeviceChoice(id: id, label: id == name ? name : "\(name) [\(id)]")
                }
                if self.devices.isEmpty {
                    self.say("No camera was found — plug one in, and check ffmpeg is installed.", bad: true)
                }
            case let .failure(error):
                self.say("Cannot list cameras: \(error.message)", bad: true)
            }
        }
    }

    // MARK: - The board

    /// Looks for pico-hid boards on the local network. One is put straight
    /// into the field; several wait in its dropdown.
    func scan() {
        guard let bridge, !scanning else { return }
        scanning = true
        say("Looking for a pico-hid board on the local network…")
        bridge.ioRequest("scan") { [weak self] result in
            guard let self else { return }
            self.scanning = false
            switch result {
            case let .success(body):
                self.boards = (body["boards"] as? [[String: Any]] ?? []).map {
                    Board(url: $0["url"] as? String ?? "", id: $0["id"] as? String ?? "")
                }
                if self.boards.isEmpty {
                    self.say("No pico-hid board was found — check it is powered and on this network.", bad: true)
                } else if self.boards.count == 1 {
                    let board = self.boards[0]
                    self.outputURL = board.url
                    self.say("Found \(board.id.isEmpty ? "a pico-hid board" : board.id) at \(board.url) — Apply to use it.")
                } else {
                    self.say("Found \(self.boards.count) boards — pick one from the Output list.")
                }
            case let .failure(error):
                self.say("Cannot scan the network: \(error.message)", bad: true)
            }
        }
    }

    // MARK: - Calibration

    /// The camera's picture, refetched while the dialog is up and there is a
    /// camera to show — the one picked in the form, or failing that the
    /// running source — one request in flight at a time, so the camera can be
    /// aimed with the corners over it.
    func refreshRaw() {
        guard let bridge, loaded, hasRaw, !rawBusy else { return }
        rawBusy = true
        let scale = NSScreen.main?.backingScaleFactor ?? 2
        var params: [String: Any] = ["maxWidth": Int(300 * scale), "quality": 70]
        if let camera = pickedCamera { params["camera"] = camera }
        let asked = pickKey
        bridge.ioRequest("raw", params) { [weak self] result in
            guard let self else { return }
            // The pick moved on while this was out: it is a picture of the
            // camera before.
            guard asked == self.pickKey, self.hasRaw else {
                self.rawBusy = false
                return
            }
            switch result {
            case let .success(body):
                let encoded = body["image"] as? String ?? ""
                let sourceSize = CGSize(width: Self.number(body["sourceWidth"]), height: Self.number(body["sourceHeight"]))
                DispatchQueue.global(qos: .userInitiated).async {
                    var image: CGImage?
                    if let data = Data(base64Encoded: encoded),
                       let source = CGImageSourceCreateWithData(data as CFData, nil) {
                        image = CGImageSourceCreateImageAtIndex(source, 0, nil)
                    }
                    DispatchQueue.main.async {
                        self.rawBusy = false
                        guard asked == self.pickKey, self.hasRaw else { return }
                        if let image {
                            self.rawImage = image
                            self.rawSource = sourceSize.width > 0 ? sourceSize
                                : CGSize(width: image.width, height: image.height)
                            self.rawEmpty = ""
                        } else {
                            self.rawEmpty = "No camera picture."
                        }
                    }
                }
            case let .failure(error):
                self.rawBusy = false
                self.rawEmpty = "No camera picture: \(error.message.trimmingCharacters(in: .whitespacesAndNewlines))"
            }
        }
    }

    func modeChanged(to mode: String) {
        guard loaded, mode != appliedMode else { return }
        appliedMode = mode
        if !hasRaw {
            rawImage = nil
            rawEmpty = Self.noRaw
        }
    }

    /// The form's camera changed — the mode, the kind of input or the camera
    /// itself. The picture up is of the one before, so it goes, and the next
    /// tick asks for the new one.
    func pickChanged() {
        guard loaded else { return }
        listDevicesOnce()
        loadFormats()
        rawImage = nil
        rawEmpty = previewing ? "Opening the camera…" : (hasRaw ? "" : Self.noRaw)
        refreshRaw()
    }

    func cornersDropped() {
        if appliedMode == "hardware" { apply(quiet: true) }
    }

    func lensDropped() {
        if appliedMode == "hardware" { apply(quiet: true) }
    }

    func resetCorners() {
        corners = Self.defaultCorners
    }

    /// Moves the selected corner by a pixel of the camera's picture.
    func nudge(_ dx: CGFloat, _ dy: CGFloat) {
        guard let i = selectedCorner, rawSource.width > 0, rawSource.height > 0 else { return }
        corners[i] = CGPoint(
            x: min(1.2, max(-0.2, corners[i].x + dx / rawSource.width)),
            y: min(1.2, max(-0.2, corners[i].y + dy / rawSource.height))
        )
        guard appliedMode == "hardware" else { return }
        nudgeApply?.cancel()
        let work = DispatchWorkItem { [weak self] in
            self?.nudgeApply = nil
            self?.apply(quiet: true)
        }
        nudgeApply = work
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.4, execute: work)
    }

    /// Closes the dialog, first putting back the kept config if the dialog
    /// has applied anything on its own since.
    func close(then done: @escaping () -> Void) {
        nudgeApply?.cancel()
        nudgeApply = nil
        guard let bridge, let kept, unkept else {
            stop()
            done()
            return
        }
        busy = true
        bridge.ioRequest("set", ["config": kept]) { [weak self] result in
            guard let self else { return }
            self.busy = false
            switch result {
            case .success:
                self.unkept = false
                self.stop()
                done()
            case let .failure(error):
                // A second Close closes regardless.
                self.say("Cannot put the config back: \(error.message) — Close again to leave it.", bad: true)
                self.unkept = false
            }
        }
    }

    func detect() {
        guard let bridge else { return }
        detecting = true
        bridge.ioRequest("detect", pickedCamera.map { ["camera": $0] } ?? [:]) { [weak self] result in
            guard let self else { return }
            self.detecting = false
            switch result {
            case let .success(body):
                let points = (body["corners"] as? [[String: Any]] ?? []).map {
                    CGPoint(x: Self.number($0["x"]), y: Self.number($0["y"]))
                }
                guard points.count == 4 else {
                    self.say("Auto-detect did not find four corners.", bad: true)
                    return
                }
                self.corners = points
                self.say("Corners set to the brightest region — drag them to fit, then Apply.")
                if self.appliedMode == "hardware" { self.apply(quiet: true) }
            case let .failure(error):
                self.say(error.message, bad: true)
            }
        }
    }
}
