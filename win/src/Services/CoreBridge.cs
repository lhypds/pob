// Spawns and talks to the Go core (pob-core.exe) over stdin/stdout using
// line-delimited JSON-RPC, mirroring the macOS/Linux CoreBridge. The Go side
// owns the agent loop, LLM calls, logs and the MCP server; this bridge
// answers its perception/operation requests (screenshot, mouse, keyboard,
// UI dialogs) and forwards user commands (run / stop / recording) back.
using System.Diagnostics;
using System.IO;
using System.Text;
using System.Text.Json;
using System.Windows;

namespace Pob.Services;

public static class CoreBridge
{
    private static Process? _process;
    private static StreamWriter? _stdin;
    private static readonly object WriteLock = new();


    // ── writing ─────────────────────────────────────────────────────────────

    private static void Send(Dictionary<string, object?> message)
    {
        string json = JsonSerializer.Serialize(message);
        lock (WriteLock)
        {
            if (_stdin == null) return;
            try
            {
                _stdin.Write(json);
                _stdin.Write('\n');
                _stdin.Flush();
            }
            catch (Exception)
            {
                // Broken pipe — the core has exited; the Exited handler cleans up.
            }
        }
    }

    private static void Notify(string method, Dictionary<string, object?> parameters)
    {
        Send(new Dictionary<string, object?>
        {
            ["jsonrpc"] = "2.0",
            ["method"] = method,
            ["params"] = parameters,
        });
    }

    // ── responders (thread-safe) ────────────────────────────────────────────

    public static void RespondPosition(string id)
    {
        MouseService.GetVirtualPos(out double x, out double y);
        Send(new Dictionary<string, object?>
        {
            ["jsonrpc"] = "2.0",
            ["id"] = id,
            ["result"] = new Dictionary<string, object?> { ["x"] = x, ["y"] = y },
        });
    }

    public static void RespondEmpty(string id)
    {
        Send(new Dictionary<string, object?>
        {
            ["jsonrpc"] = "2.0",
            ["id"] = id,
            ["result"] = new Dictionary<string, object?>(),
        });
    }

    // The fallback for a captured frame, used when the frame channel is not
    // up: the picture as base64 on this line, with the sizes beside it.
    public static void RespondImage(string id, string imageBase64, Dictionary<string, object?> meta)
    {
        var result = new Dictionary<string, object?>(meta) { ["image"] = imageBase64 };
        Send(new Dictionary<string, object?>
        {
            ["jsonrpc"] = "2.0",
            ["id"] = id,
            ["result"] = result,
        });
    }

    // What came of a launch(): the application the shell opened, and whether
    // its window ended up in the frame. See LaunchService.
    public static void RespondLaunch(string id, string app, int pid, bool fitted, string note)
    {
        Send(new Dictionary<string, object?>
        {
            ["jsonrpc"] = "2.0",
            ["id"] = id,
            ["result"] = new Dictionary<string, object?>
            {
                ["app"] = app,
                ["pid"] = pid,
                ["fitted"] = fitted,
                ["note"] = note,
            },
        });
    }

    public static void RespondError(string id, string message)
    {
        Send(new Dictionary<string, object?>
        {
            ["jsonrpc"] = "2.0",
            ["id"] = id,
            ["error"] = new Dictionary<string, object?> { ["code"] = -32603, ["message"] = message },
        });
    }

    // ── commands (shell -> Go) ──────────────────────────────────────────────

    public static void RunMacro()
    {
        Notify("run.macro", new Dictionary<string, object?>());
    }

    public static void StopExecution()
    {
        Notify("run.stop", new Dictionary<string, object?>());
    }

    // The person at the machine pressed something Pob did not synthesise: the
    // core stops a macro that is operating this machine and writes the moment
    // down for the other instances on it. See UserInputMonitor.
    public static void UserInput()
    {
        Notify("user.input", new Dictionary<string, object?>());
    }

    // The toolbar's state, for /status and the menu page: what the toggles
    // are, so a button pressed from a phone flips from where the window
    // really is.
    public static void ReportUIState(Dictionary<string, object?> state) => Notify("ui.state", state);

    public static void RecordingChanged(bool recording)
    {
        Notify("recording.changed", new Dictionary<string, object?> { ["recording"] = recording });
    }

    // Toolbar screenshot button: the Go core flashes, captures and saves the
    // shot, and records a takeScreenshot() macro line while recording.
    public static void TakeScreenshot()
    {
        Notify("screenshot.take", new Dictionary<string, object?>());
    }

    // Toolbar Stream button: the Go core starts or stops the live video stream
    // and answers with stream.state either way.
    public static void ToggleStream()
    {
        Notify("stream.toggle", new Dictionary<string, object?>());
    }

    // A question for the Go core from the IO dialog — its config, a camera
    // picture, the list of cameras. `op` is one of config, set, devices,
    // detect, probe, raw and frame (see ioShell.request in the core). The
    // answer comes back on the UI thread: the core's io.reply params, or an
    // error. The params are only good for the length of the call — copy out
    // what is to be kept.
    //
    // This line only carries notifications from the shell, so the question is
    // one with an id in it and the answer is a notification with the same id.
    private static readonly Dictionary<int, Action<JsonElement?, string?>> IoRequests = new();
    private static int _ioRequestSeq;

    public static void IoRequest(string op, Dictionary<string, object?>? parameters,
                                 Action<JsonElement?, string?> reply)
    {
        int id;
        lock (IoRequests)
        {
            id = ++_ioRequestSeq;
            IoRequests[id] = reply;
        }
        parameters ??= new Dictionary<string, object?>();
        parameters["id"] = id;
        parameters["op"] = op;
        Notify("io.request", parameters);
    }

    private static void IoReply(JsonElement? parameters)
    {
        int id = (int)MemberDouble(parameters, "id", 0);
        Action<JsonElement?, string?>? reply;
        lock (IoRequests)
        {
            if (!IoRequests.Remove(id, out reply)) return;
        }
        string error = MemberString(parameters, "error", "");
        reply(parameters, error.Length > 0 ? error : null);
    }

    // ── dispatch (UI thread) ────────────────────────────────────────────────

    private static double MemberDouble(JsonElement? obj, string name, double fallback)
    {
        if (obj is JsonElement o && o.ValueKind == JsonValueKind.Object &&
            o.TryGetProperty(name, out JsonElement v) && v.ValueKind == JsonValueKind.Number)
            return v.GetDouble();
        return fallback;
    }

    private static bool MemberBool(JsonElement? obj, string name, bool fallback)
    {
        if (obj is JsonElement o && o.ValueKind == JsonValueKind.Object &&
            o.TryGetProperty(name, out JsonElement v) &&
            (v.ValueKind == JsonValueKind.True || v.ValueKind == JsonValueKind.False))
            return v.GetBoolean();
        return fallback;
    }

    private static string MemberString(JsonElement? obj, string name, string fallback)
    {
        if (obj is JsonElement o && o.ValueKind == JsonValueKind.Object &&
            o.TryGetProperty(name, out JsonElement v) && v.ValueKind == JsonValueKind.String)
            return v.GetString() ?? fallback;
        return fallback;
    }

    private static void Dispatch(JsonElement msg)
    {
        if (msg.ValueKind != JsonValueKind.Object) return;
        string? method = null;
        if (msg.TryGetProperty("method", out JsonElement m) && m.ValueKind == JsonValueKind.String)
            method = m.GetString();
        if (method == null) return;

        JsonElement? parameters = null;
        if (msg.TryGetProperty("params", out JsonElement p) && p.ValueKind == JsonValueKind.Object)
            parameters = p;

        string? id = null;
        if (msg.TryGetProperty("id", out JsonElement i) && i.ValueKind == JsonValueKind.String)
            id = i.GetString();

        switch (method)
        {
            case "session.state":
                AppState.SetExecuting(MemberBool(parameters, "executing", false));
                break;

            case "mcp.state":
                AppState.SetMcpDriving(MemberBool(parameters, "active", false));
                break;

            case "server.state":
            {
                bool running = MemberBool(parameters, "running", false);
                string url = MemberString(parameters, "url", "");
                AppState.SetServerUrl(running && url.Length > 0 ? url : null);
                break;
            }

            case "stream.state":
            {
                bool streaming = MemberBool(parameters, "streaming", false);
                string url = MemberString(parameters, "url", "");
                AppState.SetStreamUrl(streaming && url.Length > 0 ? url : null);
                break;
            }

            case "screenshot.capture":
            {
                if (id == null) return;
                bool withCursor = MemberBool(parameters, "withCursor", true);
                bool hasCrop = false;
                double cx = 0, cy = 0, cw = 0, ch = 0;
                if (parameters is JsonElement po && po.TryGetProperty("crop", out JsonElement cn) &&
                    cn.ValueKind == JsonValueKind.Object)
                {
                    cx = MemberDouble(cn, "x", 0);
                    cy = MemberDouble(cn, "y", 0);
                    cw = MemberDouble(cn, "width", 0);
                    ch = MemberDouble(cn, "height", 0);
                    hasCrop = true;
                }
                string format = MemberString(parameters, "format", "png");
                int maxWidth = (int)MemberDouble(parameters, "maxWidth", 0);
                int quality = (int)MemberDouble(parameters, "quality", 0);
                // Absent means the caller wants Pob out of the picture — the
                // agent's capture, and what every capture was before the view
                // page asked otherwise.
                bool keepWindow = MemberBool(parameters, "keepWindow", false);
                ScreenshotService.HandleCapture(id, withCursor, hasCrop, cx, cy, cw, ch,
                                                format, maxWidth, quality, keepWindow);
                break;
            }

            case "frames.channel":
            {
                int port = (int)MemberDouble(parameters, "port", 0);
                string token = MemberString(parameters, "token", "");
                if (port > 0 && token.Length > 0) FrameChannel.Connect(port, token);
                break;
            }

            case "cursor.reset":
                if (id == null) return;
                MouseService.ResetCursor();
                RespondPosition(id);
                break;

            case "cursor.move":
                if (id == null) return;
                MouseService.MoveBy(MemberDouble(parameters, "dx", 0), MemberDouble(parameters, "dy", 0));
                RespondPosition(id);
                break;

            case "mouse.click":
                if (id != null) MouseService.Enqueue(MouseJobType.Click, id, 0, 0, null);
                break;

            case "mouse.rightClick":
                if (id != null) MouseService.Enqueue(MouseJobType.RightClick, id, 0, 0, null);
                break;

            case "mouse.doubleClick":
                if (id != null) MouseService.Enqueue(MouseJobType.DoubleClick, id, 0, 0, null);
                break;

            case "mouse.drag":
                if (id != null)
                    // Hold and stay ride in the job's text, as "hold,stay" in ms.
                    MouseService.Enqueue(MouseJobType.Drag, id,
                        MemberDouble(parameters, "dx", 0), MemberDouble(parameters, "dy", 0),
                        $"{(int)MemberDouble(parameters, "hold", 50)},{(int)MemberDouble(parameters, "stay", 0)}");
                break;

            case "mouse.dragPath":
                if (id != null)
                    MouseService.Enqueue(MouseJobType.DragPath, id, 0, 0,
                        MemberString(parameters, "path", ""));
                break;

            case "mouse.scroll":
                if (id != null)
                    MouseService.Enqueue(MouseJobType.Scroll, id,
                        MemberDouble(parameters, "dx", 0), MemberDouble(parameters, "dy", 0), null);
                break;

            case "keyboard.type":
                if (id != null)
                    MouseService.Enqueue(MouseJobType.Type, id, 0, 0,
                        MemberString(parameters, "text", ""));
                break;

            case "keyboard.keyPress":
                if (id != null)
                    MouseService.Enqueue(MouseJobType.KeyPress, id, 0, 0,
                        MemberString(parameters, "key", ""));
                break;

            case "app.launch":
                if (id == null) return;
                LaunchService.Handle(id, MemberString(parameters, "target", ""),
                                     (int)MemberDouble(parameters, "gap", 0));
                break;

            case "ui.flash":
                AppState.Overlay?.ContentView.Flash();
                if (id != null) RespondEmpty(id);
                break;

            // The toolbar Screenshot button's capture, saved; put on the
            // clipboard so it pastes straight away. Never sent for a macro's
            // takeScreenshot().
            case "ui.copyImage":
            {
                string path = MemberString(parameters, "path", "");
                Application.Current?.Dispatcher.BeginInvoke(() => Pob.Views.ContentView.CopyImageToClipboard(path));
                if (id != null) RespondEmpty(id);
                break;
            }

            // The three the `pob` CLI sets. Each does what the toolbar button
            // does; the reply says only that this shell knows the method, which
            // is the answer the terminal is waiting on — an older shell falls
            // through to the error below.
            case "ui.lock":
                AppState.SetLocked(MemberBool(parameters, "locked", false));
                if (id != null) RespondEmpty(id);
                break;

            case "ui.clickThrough":
                AppState.SetClickThrough(MemberBool(parameters, "enabled", false));
                if (id != null) RespondEmpty(id);
                break;

            case "ui.record":
                AppState.SetRecording(MemberBool(parameters, "recording", false));
                if (id != null) RespondEmpty(id);
                break;

            // Where the frame comes from and the clicks go, as the core has it
            // now: what the IO button is tinted by, and what the IO dialog's
            // pictures are of.
            case "io.state":
            {
                string mode = MemberString(parameters, "mode", "local");
                AppState.SetIOState(mode, MemberString(parameters, "label", ""));
                Pob.Views.IODialog.ModeChanged(mode);
                break;
            }

            case "io.reply":
                IoReply(parameters);
                break;

            // The rest of the toolbar, for the menu page.
            case "ui.fullscreen":
                AppState.SetFullscreen(MemberBool(parameters, "on", false));
                if (id != null) RespondEmpty(id);
                break;

            case "ui.menuHidden":
                AppState.SetMenuHidden(MemberBool(parameters, "hidden", false));
                if (id != null) RespondEmpty(id);
                break;

            case "ui.target":
                AppState.SetTargeting(MemberBool(parameters, "on", false));
                if (id != null) RespondEmpty(id);
                break;

            case "ui.crop":
                AppState.SetCropping(MemberBool(parameters, "on", false));
                if (id != null) RespondEmpty(id);
                break;

            // The buttons that open something, pressed from somewhere else —
            // the menu page: a file or a folder, which is the settings
            // service's to know, or the IO dialog. Answered before anything
            // goes up, since the IO dialog is modal.
            case "ui.open":
            {
                string what = MemberString(parameters, "what", "");
                Action? open = what switch
                {
                    "io" => AppState.ShowIODialog,
                    "settings" => SettingsService.OpenSettingsFile,
                    "instance" => SettingsService.OpenInstanceFolder,
                    "logs" => SettingsService.OpenLogsFolder,
                    "log" => SettingsService.OpenInstanceLog,
                    "applog" => SettingsService.OpenAppLog,
                    "macro" => SettingsService.OpenMacroFile,
                    _ => null,
                };
                if (open == null)
                {
                    if (id != null) RespondError(id, $"nothing to open called {what}");
                    break;
                }
                if (id != null) RespondEmpty(id);
                open();
                break;
            }

            case "ui.alert":
                // Answered before the dialog goes up: it is modal, and the core
                // is not waiting on it — it has already given up on whatever it
                // was asked to do.
                if (id != null) RespondEmpty(id);
                AppState.ShowAlertDialog(
                    MemberString(parameters, "title", "Pob"),
                    MemberString(parameters, "message", ""));
                break;

            default:
                if (id != null) RespondError(id, $"Unknown method: {method}");
                break;
        }
    }

    // ── lifecycle ───────────────────────────────────────────────────────────

    // Packaged install: pob-core.exe sits next to Pob.exe.
    // Dev workflow: walk up from Pob.exe towards the repository root and use
    // <root>\core\bin\pob-core.exe built by win/setup.ps1.
    private static string? LocateCoreBinary()
    {
        string bundled = Path.Combine(AppContext.BaseDirectory, "pob-core.exe");
        if (File.Exists(bundled)) return bundled;

        string? dir = AppContext.BaseDirectory;
        for (int i = 0; i < 6 && dir != null; i++)
        {
            string candidate = Path.Combine(dir, "core", "bin", "pob-core.exe");
            if (File.Exists(candidate)) return candidate;
            dir = Path.GetDirectoryName(dir);
        }
        return null;
    }

    public static void Start()
    {
        string root = SettingsService.ProjectRoot;
        string? binary = LocateCoreBinary();
        if (binary == null)
        {
            AppLogger.Error("CoreBridge: pob-core binary not found — run win\\setup.ps1");
            return;
        }

        var psi = new ProcessStartInfo(binary)
        {
            WorkingDirectory = root,
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            UseShellExecute = false,
            CreateNoWindow = true,
            StandardInputEncoding = new UTF8Encoding(false),
            StandardOutputEncoding = new UTF8Encoding(false),
        };
        psi.ArgumentList.Add("--root");
        psi.ArgumentList.Add(root);
        psi.ArgumentList.Add("--instance");
        psi.ArgumentList.Add(SettingsService.InstanceId);

        var process = new Process { StartInfo = psi, EnableRaisingEvents = true };
        process.Exited += (_, _) =>
        {
            AppLogger.Event("CoreBridge: pob-core exited");
            Application.Current?.Dispatcher.BeginInvoke(() => AppState.SetExecuting(false));
        };

        try
        {
            process.Start();
        }
        catch (Exception e)
        {
            AppLogger.Error($"CoreBridge: failed to start pob-core: {e.Message}");
            return;
        }

        _process = process;
        _stdin = process.StandardInput;

        var reader = new Thread(() => ReadLoop(process)) { IsBackground = true, Name = "pob-core-reader" };
        reader.Start();

        AppLogger.Event($"CoreBridge: pob-core started ({binary})");

        // What the IO button is tinted by. The core says it whenever it
        // changes, but the first time can be before anybody here was listening.
        Notify("io.query", new Dictionary<string, object?>());
    }

    private static void ReadLoop(Process process)
    {
        try
        {
            string? line;
            while ((line = process.StandardOutput.ReadLine()) != null)
            {
                if (line.Length == 0) continue;
                JsonDocument doc;
                try
                {
                    doc = JsonDocument.Parse(line);
                }
                catch (JsonException)
                {
                    continue;
                }
                Application.Current?.Dispatcher.BeginInvoke(() =>
                {
                    using (doc) Dispatch(doc.RootElement);
                });
            }
        }
        catch (Exception)
        {
            // Stream closed during shutdown.
        }
    }

    public static void Stop()
    {
        lock (WriteLock)
        {
            try
            {
                _stdin?.Close(); // core exits on stdin EOF
            }
            catch (Exception)
            {
            }
            _stdin = null;
        }
        _process = null;
    }
}
