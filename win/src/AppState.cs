// Shared application state and cross-module entry points for the Pob
// Windows shell. Mirrors the macOS/Linux shells: a translucent always-on-top
// overlay whose perception/operation primitives are driven by the Go core
// (pob-core) over line-delimited JSON-RPC on stdin/stdout.
//
// Windows-specific: click-through (WS_EX_TRANSPARENT) is a per-window flag,
// so the shell is split into a toolbar window (always interactive) and a
// glued content overlay window — visually one window, like the input-shape
// region trick on X11.
using System.IO;
using System.Reflection;
using System.Windows;
using System.Windows.Media;
using Pob.Services;
using Pob.Views;

namespace Pob;

public static class AppState
{
    // Colors copied from the macOS shell (SwiftUI system palette) so all
    // platforms render identically.
    public static readonly Color GrayOverlay = Color.FromArgb(51, 142, 142, 147); // Color.gray @ 0.2
    public static readonly Color Accent = Color.FromRgb(0x00, 0x7A, 0xFF);        // #007AFF systemBlue
    public static readonly Color RecordRed = Color.FromRgb(0xFF, 0x3B, 0x30);     // #FF3B30 systemRed

    public static ToolbarWindow? Toolbar;
    public static OverlayWindow? Overlay;

    public static bool IsTargeting;
    public static bool IsCropping;
    // Click-through defaults to ON: the overlay sits on top of the app being
    // driven, so passing clicks through is the useful resting state. The
    // toolbar window stays interactive either way. App.OnStartup replaces this
    // with what the instance was left with, before either window is built.
    public static bool IsClickThrough = true;
    public static bool IsLocked;
    public static bool IsRecording;
    public static bool IsExecuting;

    // Fullscreen: the overlay covers the whole display with no toolbar window
    // above it, and the dot in the corner is the one thing of Pob's left to
    // press — it brings the window back. Switched by the toolbar's Fullscreen
    // button and the dot (App.SetFullscreen), which write it to instance.json
    // as `fullscreen` so the next launch comes back as this one was left.
    // App.OnStartup reads it — --fullscreen first, then instance.json, then
    // settings.json's `fullscreen` for an instance never switched.
    public static bool IsFullscreen;

    // "Hide Menu": the toolbar window goes off screen — titlebar, window
    // buttons and all — and a small grey dot in the content's top-right
    // corner is the whole of Pob left to press. Like fullscreen it belongs to
    // the run rather than to the instance: nothing is written to
    // instance.json, so the next launch comes up with its toolbar rather than
    // with a dot nobody was told about.
    public static bool IsMenuHidden;

    // Where that dot sits and how big it is, in DIP: its center is MenuDotInset
    // from the content's top-right corner, and the box that takes the press is
    // a good deal wider than the dot — it is small on purpose, and the window
    // is dragged by it as well as pressed. Shared by the ContentView that draws
    // it and the OverlayWindow that has to keep those pixels live while the
    // clicks around them pass through.
    public const double MenuDotInset = 14;
    public const double MenuDotDiameter = 5;
    public const double MenuDotHit = 20;

    // The dot is on screen whenever the toolbar window is not: a hidden menu
    // or fullscreen, and pressing it undoes whichever of the two it is.
    public static bool IsMenuDotShown => IsMenuHidden || IsFullscreen;

    public static Rect MenuDotHitRect(double contentWidth) =>
        new(contentWidth - MenuDotInset - MenuDotHit / 2, MenuDotInset - MenuDotHit / 2,
            MenuDotHit, MenuDotHit);

    // ── version ─────────────────────────────────────────────────────────────

    private static string? _version;

    public static string Version => _version ??= ReadVersion();

    // What Pob.csproj carries when the build did not stamp a version in.
    private const string Unstamped = "0.0.0";

    private static string ReadVersion()
    {
        // What the build compiled into Pob.exe (win/build.sh and friends pass
        // -p:Version from the VERSION file): an installed copy has no VERSION
        // file at a path it can guess, so the files below are the fallback for
        // an unstamped build inside a checkout.
        string stamped = Assembly.GetExecutingAssembly()
            .GetCustomAttribute<AssemblyInformationalVersionAttribute>()?.InformationalVersion ?? "";
        // The SDK appends "+<commit>" when the repository has source-link info.
        int plus = stamped.IndexOf('+');
        if (plus >= 0) stamped = stamped[..plus];
        if (stamped.Length > 0 && stamped != Unstamped) return stamped;

        // Project root first (dev workflow), then next to the executable
        // (packaged install), then relative to the dev build output
        // (win/bin/<cfg>/<tfm>/Pob.exe -> ../../../../VERSION).
        string exeDir = AppContext.BaseDirectory;
        string[] candidates =
        {
            Path.Combine(SettingsService.ProjectRoot, "VERSION"),
            Path.Combine(exeDir, "VERSION"),
            Path.GetFullPath(Path.Combine(exeDir, "..", "..", "..", "..", "VERSION")),
        };
        foreach (string path in candidates)
        {
            try
            {
                if (!File.Exists(path)) continue;
                string version = File.ReadAllText(path).Trim();
                if (version.Length > 0) return version;
            }
            catch (IOException)
            {
            }
        }
        return Unstamped;
    }

    // ── mode / state transitions ────────────────────────────────────────────

    public static void UpdateClickThrough()
    {
        // Pass clicks through the content area (toolbar stays interactive)
        // when the user enabled click-through, or while executing — the
        // synthesized clicks must reach the window below the overlay.
        // Targeting and cropping need the content clickable, so they win.
        //
        // Fullscreen passes everything through whatever the rest of this says,
        // bar the dot that leaves it (OverlayWindow keeps that live). It covers
        // every pixel the user has: a window that took a click there would be
        // one nothing could be done about.
        bool pass = IsFullscreen ||
                    ((IsClickThrough || IsExecuting) && !IsTargeting && !IsCropping);
        Overlay?.SetHitTestTransparent(pass);
    }

    // The lock holds the frame's size, and holds it onto what it frames.
    //
    // Moving stays allowed, because with the lock on a move no longer costs
    // anything: the windows under the frame travel with it (see CarryService),
    // so a macro's coordinates still land where they landed when it was
    // recorded. A resize is the one that cannot be made harmless that way — it
    // changes where every pixel inside the frame sits, and no amount of moving
    // the windows below puts them back.
    public static void UpdateWindowLock()
    {
        // OverlayWindow consults IsResizeLocked before starting an edge resize;
        // dragging the toolbar needs no permission from anyone.
        CarryService.SetEnabled(IsResizeLocked);
    }

    public static bool IsResizeLocked => IsLocked || IsExecuting;

    // Takes the toolbar window off the screen — titlebar, window buttons and
    // all — and brings it back. What is left is the content overlay and a small
    // grey dot in its top-right corner (ContentView draws it, OverlayWindow
    // keeps its pixels live), and clicking the dot brings it all back.
    //
    // Nothing moves: the two windows are separate here, so the content stands
    // over exactly the pixels it did before. It is what a screenshot is of and
    // what every click is aimed through, and a macro recorded before the menu
    // went away still lands where it was aimed.
    public static void SetMenuHidden(bool hidden)
    {
        // Nothing to hide in fullscreen: the toolbar window is already off
        // screen there, and hiding it twice would only put it back.
        if (IsFullscreen || IsMenuHidden == hidden || Toolbar == null) return;
        IsMenuHidden = hidden;
        if (hidden)
        {
            Toolbar.Hide();
            Overlay?.SetStandsAlone(true);
        }
        else
        {
            Toolbar.Show();
            Overlay?.SetStandsAlone(false);
            Toolbar.Activate();
        }
        Overlay?.ContentView.InvalidateVisual();
        // While clicks pass through the overlay it takes the pointer watch to
        // keep the dot live, and the watch only runs while they do.
        UpdateClickThrough();
    }

    // The toolbar's Fullscreen button one way, the dot the other.
    public static void SetFullscreen(bool on) => ((App)Application.Current).SetFullscreen(on);

    public static void SetTargeting(bool targeting)
    {
        IsTargeting = targeting;
        if (targeting) IsCropping = false;
        Toolbar?.SyncModeVisuals();
        UpdateClickThrough();
        Overlay?.ContentView.UpdateCursorStyle();
    }

    public static void SetCropping(bool cropping)
    {
        IsCropping = cropping;
        if (cropping) IsTargeting = false;
        Toolbar?.SyncModeVisuals();
        UpdateClickThrough();
        Overlay?.ContentView.UpdateCursorStyle();
    }

    public static void SetExecuting(bool executing)
    {
        IsExecuting = executing;
        if (executing) Overlay?.ContentView.ResetAnim();
        Toolbar?.SetExecutingVisual(executing);
        // Don't hold keyboard focus while the agent drives other windows.
        Toolbar?.SetNoActivate(executing);
        Overlay?.SetNoActivate(executing);
        UpdateWindowLock();
        UpdateClickThrough();
        Overlay?.ContentView.InvalidateVisual();
    }

    // The lock, click-through and recording as the `pob` CLI asks for them,
    // over CoreBridge's ui.lock / ui.clickThrough / ui.record. Each does what
    // pressing the toolbar button does — icon, tooltip and instance.json
    // included — so a window set from a terminal is in every way a window set
    // by hand. The toolbar window is built in fullscreen too, where it is only
    // hidden, so all three work there as well.
    public static void SetLocked(bool locked) => Toolbar?.SetLocked(locked);

    public static void SetClickThrough(bool on) => Toolbar?.SetClickThrough(on);

    public static void SetRecording(bool recording) => Toolbar?.SetRecording(recording);

    // Something outside the agent loop — an MCP client, a browser on the Pob
    // server — has started driving this instance.
    public static void SetMcpDriving(bool driving)
    {
        // Park the cursor at its home position so it is visible the moment a
        // client takes hold, rather than sitting on the top-left corner where it
        // reads as "no cursor at all" — and start the overlay there too, so it
        // does not sit at a stale spot until the client's first move.
        if (!driving) return;
        MouseService.ResetCursor();
        Overlay?.ContentView.ResetAnim();
    }

    // ── server address ──────────────────────────────────────────────────────

    // The dashboard: the server's bare root, which answers with the index page
    // — what is running here, and links on to the control and view pages. The
    // address the core reports is already that root; anything after the origin
    // is dropped all the same, so only the origin is what the instance badge
    // hands out. Null while the server is off.
    public static string? DashboardUrl { get; private set; }

    public static void SetServerUrl(string? url)
    {
        DashboardUrl = url == null ? null
            : Uri.TryCreate(url, UriKind.Absolute, out Uri? parsed)
                ? parsed.GetLeftPart(UriPartial.Authority)
                : url;
        Toolbar?.SyncInstanceBadge();
    }

    // ── stream ──────────────────────────────────────────────────────────────

    // Where the live video stream answers (…/live.ts, for VLC), or null while
    // it is off. Set from the core's stream.state, whoever started the stream.
    public static string? StreamUrl { get; private set; }

    public static void SetStreamUrl(string? url)
    {
        bool started = url != null && StreamUrl == null;
        StreamUrl = url;
        Toolbar?.SetStreamVisual(url);
        // The address is the point of starting a stream — it is what gets
        // pasted into VLC — so it goes on the clipboard the moment there is one.
        if (started && url != null)
        {
            ContentView.CopyToClipboard(url);
            Overlay?.ContentView.ShowMessage($"Streaming — copied {url}");
        }
    }

    // Where the frame comes from and the clicks go — "local", "pob" or
    // "hardware" — from the core's io.state: what the IO button is tinted by.
    // The IO mode as the core last said it, for the state the menu page draws.
    public static string IOMode = "local";

    // Tells the core what the toolbar's toggles are, whenever one has moved.
    //
    // Asked on a timer rather than said from each place a toggle changes:
    // there are a dozen of those — a button, the CLI, the menu page, the dot
    // leaving fullscreen, a macro appearing in the file — and a state the menu
    // page draws wrongly because one of them forgot is a button that flips the
    // wrong way. Nothing is sent while nothing has changed.
    private static string? _lastUIState;
    private static System.Windows.Threading.DispatcherTimer? _uiStateTimer;

    public static void StartReportingUIState()
    {
        if (_uiStateTimer != null) return;
        _uiStateTimer = new System.Windows.Threading.DispatcherTimer
        {
            Interval = TimeSpan.FromMilliseconds(250),
        };
        _uiStateTimer.Tick += (_, _) => ReportUIState();
        _uiStateTimer.Start();
        ReportUIState();
    }

    private static void ReportUIState()
    {
        bool hasMacro = !string.IsNullOrWhiteSpace(SettingsService.GetMacro());
        var state = new Dictionary<string, object?>
        {
            ["locked"] = IsLocked,
            ["click_through"] = IsClickThrough,
            ["fullscreen"] = IsFullscreen,
            ["menu_hidden"] = IsMenuHidden,
            ["targeting"] = IsTargeting,
            ["cropping"] = IsCropping,
            ["recording"] = IsRecording,
            ["has_macro"] = hasMacro,
            ["io"] = IOMode,
        };
        string now = string.Join("|", state.Select(pair => $"{pair.Key}={pair.Value}"));
        if (now == _lastUIState) return;
        _lastUIState = now;
        CoreBridge.ReportUIState(state);
    }

    public static void SetIOState(string mode, string label)
    {
        IOMode = string.IsNullOrEmpty(mode) ? "local" : mode;
        Toolbar?.SetIOVisual(mode, label);
    }

    // The IO dialog, over the toolbar — or over the overlay when a hidden menu
    // or fullscreen has taken the toolbar off the screen.
    public static void ShowIODialog()
    {
        Window? owner = Toolbar != null && Toolbar.IsVisible ? Toolbar : Overlay;
        IODialog.ShowFor(owner);
    }

    // ── dialogs ─────────────────────────────────────────────────────────────

    // Whatever the core has to say for itself, with an OK — the settings a
    // macro's IF needs and hasn't got, say.
    public static void ShowAlertDialog(string title, string message)
    {
        Dialogs.ShowAlert(Toolbar, title, message);
    }
}
