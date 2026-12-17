// The IO dialog: where this instance's frame comes from and where its clicks
// go — the window, another Pob, or a camera pointed at a screen and a pico-hid
// board behind it. The toolbar's IO button puts it up, modal; the macOS shell's
// twin is Sources/Views/IOSettingsView.swift and the X11 one src/io_dialog.c.
//
// What it edits is the instance's io.json, which the Go core owns: the dialog
// reads it, writes it and asks for the camera's picture through
// CoreBridge.IoRequest, and keeps nothing of its own. See docs/Pob/18_IO.md.
using System.Globalization;
using System.IO;
using System.Text.Json;
using System.Text.Json.Nodes;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;
using System.Windows.Media;
using System.Windows.Media.Imaging;
using System.Windows.Threading;
using Pob.Services;

namespace Pob.Views;

public sealed class IODialog : Window
{
    private static IODialog? _current;

    private static readonly string[] Modes = { "local", "pob", "hardware" };
    private static readonly string[] ModeLabels = { "Local", "Pob", "Hardware" };
    private static readonly string[] ModeHints =
    {
        "The window: the frame is what the window stands over, and the clicks are this machine's. The default.",
        "Another Pob's view and control, by its address. The frame is read from it, and every click and key is sent to it.",
        "A camera pointed at a screen and a pico-hid board plugged into the machine behind it. The camera's picture is straightened into that screen's own pixels.",
    };
    private static readonly string[] Kinds = { "webcam", "url" };
    private static readonly string[] Mice = { "absolute", "relative", "follow" };
    private static readonly string[] MouseHints =
    {
        "The board puts the pointer at the point it is sent. It needs MOUSE_ABSOLUTE=1, and the Screen above as SCREEN_WIDTH and SCREEN_HEIGHT, in its settings.toml.",
        "The board moves the pointer by so much, as any USB mouse does: nothing to set on the board. Turn pointer acceleration off on the machine behind it, so a move lands where it is meant to.",
        "The pointer follows your own mouse over the picture, with yours hidden there. Only the macOS window shows the picture so far; here it positions as Absolute does, and the board needs the same settings.toml.",
    };

    private static readonly Brush Dim = new SolidColorBrush(Color.FromRgb(0x70, 0x70, 0x70));
    private static readonly Brush Bad = new SolidColorBrush(AppState.RecordRed);

    private readonly TextBlock _state = new();
    private readonly RadioButton[] _modeButtons = new RadioButton[3];
    private readonly StackPanel _pobBox = new();
    private readonly StackPanel _hwBox = new();
    private readonly StackPanel _calBox = new();

    private readonly TextBox _pobUrl = new();
    private readonly Button _probe = new() { Content = "Check" };

    private readonly RadioButton[] _kindButtons = new RadioButton[2];
    private FrameworkElement _deviceRow = null!, _cameraRow = null!, _urlRow = null!;
    private readonly ComboBox _device = new();
    private readonly Button _refresh = new() { Content = "Refresh", ToolTip = "Look for cameras again" };
    // Dropdowns of what the camera says it captures at, still typed into:
    // empty is its own choice.
    private readonly ComboBox _size = new() { Width = 130, IsEditable = true };
    private readonly ComboBox _fps = new() { Width = 70, IsEditable = true };
    // What the camera captures at, as the core read it, and which camera.
    private readonly List<(string Size, int[] Fps)> _formats = new();
    private string? _formatsDevice;
    private bool _listingFormats;
    private readonly TextBox _inUrl = new();
    private readonly TextBox _screenW = new() { Width = 70 };
    private readonly TextBox _screenH = new() { Width = 70 };
    // Typed into, or picked from the boards a scan found: the rows name the
    // board, and what picking one puts in the field is the address alone.
    private sealed record Board(string Url, string Id)
    {
        public string Label => Id.Length > 0 ? $"{Id} — {Url}" : Url;
    }
    private readonly ComboBox _outUrl = new() { IsEditable = true, DisplayMemberPath = nameof(Board.Label) };
    private readonly Button _scan = new() { Content = "Scan", ToolTip = "Look for pico-hid boards on the local network" };
    private readonly RadioButton[] _mouseButtons = new RadioButton[3];
    private int _mouse;

    private readonly TextBlock _calStatus = new();
    private readonly PictureView _raw = new() { ShowCorners = true };
    private readonly PictureView _out = new();
    private readonly TextBlock _outCaption = Hint("straightened");
    private readonly Button _detect = new() { Content = "Auto-detect" };
    private readonly Slider _k1 = LensSlider();
    private readonly Slider _k2 = LensSlider();

    private readonly TextBlock _note = new();
    private readonly TextBlock _nudgeLabel = new() { Foreground = Dim, FontSize = 11, VerticalAlignment = VerticalAlignment.Center };
    private readonly RepeatButton[] _nudge = new RepeatButton[4];
    // A nudge applies once the arrows have rested, not at every step.
    private readonly DispatcherTimer _nudgeRest = new() { Interval = TimeSpan.FromMilliseconds(400) };
    // The config as it was when the dialog opened or Apply was last pressed,
    // for Close to put back, and whether the dialog has applied anything on
    // its own since — a corner dropped or nudged, a lens slider let go.
    private JsonNode? _kept;
    private bool _unkept, _puttingBack;
    private readonly Button _apply = new() { Content = "Apply", IsDefault = true, IsEnabled = false };

    // The config as the core last gave it, edited in place on Apply so what
    // the form does not show goes back as it came.
    private JsonObject _config = new();
    // The ids behind the camera combo's rows, in order; row 0 is "" — the
    // first camera.
    private readonly List<string> _deviceIds = new();
    private readonly List<(string Id, string Label)> _found = new();

    private int _mode;
    private int _kind;
    // The mode on the machine, as opposed to the one picked in the form: the
    // straightened picture is of what is running. The camera's own picture is
    // of the camera picked in the form, applied or not.
    private string _applied = "local";
    // What the camera's picture is of — the camera picked in the form, or the
    // running source.
    private string? _pickKey;
    private const string NoRaw = "Apply to see the camera.";
    private bool _loaded, _rawBusy, _outBusy, _closed;
    // Whether the cameras have been asked for, which happens by itself once in
    // the life of the dialog; after that it is the Refresh button's.
    private bool _listed;
    private readonly DispatcherTimer _timer = new() { Interval = TimeSpan.FromMilliseconds(500) };

    // Puts the dialog up, or brings the one already up to the front.
    public static void ShowFor(Window? owner)
    {
        if (_current != null)
        {
            _current.Activate();
            return;
        }
        var dialog = new IODialog();
        if (owner != null && owner.IsVisible)
        {
            dialog.Owner = owner;
            dialog.WindowStartupLocation = WindowStartupLocation.CenterOwner;
        }
        _current = dialog;
        try
        {
            dialog.ShowDialog();
        }
        finally
        {
            _current = null;
        }
    }

    // The core's io.state: the mode on the machine, which can change under the
    // dialog (`pob io local` from a terminal).
    public static void ModeChanged(string mode)
    {
        IODialog? dialog = _current;
        if (dialog == null || !dialog._loaded || dialog._applied == mode) return;
        dialog.SetApplied(mode);
    }

    private IODialog()
    {
        Title = "IO";
        // As big as the mode it is showing needs, the hardware one included:
        // nothing here scrolls.
        SizeToContent = SizeToContent.WidthAndHeight;
        ResizeMode = ResizeMode.NoResize;
        WindowStyle = WindowStyle.SingleBorderWindow;
        WindowStartupLocation = WindowStartupLocation.CenterScreen;
        ShowInTaskbar = false;
        Topmost = true;

        var root = new StackPanel { Margin = new Thickness(20), Width = 640 };

        _state.Foreground = Dim;
        _state.FontFamily = new FontFamily("Consolas");
        _state.FontSize = 11;
        _state.HorizontalAlignment = HorizontalAlignment.Right;
        _state.TextTrimming = TextTrimming.CharacterEllipsis;
        root.Children.Add(_state);

        root.Children.Add(Fill((FrameworkElement)Segments(ModeLabels, _modeButtons, "pob-io-mode", i =>
        {
            _mode = i;
            UpdateVisibility();
            ListDevicesOnce();
            PickChanged();
        }, stretch: true), HelpButton(() => ModeHints[_mode])));

        BuildPob();
        BuildHardware();
        BuildCalibration();
        root.Children.Add(_pobBox);
        root.Children.Add(_hwBox);
        root.Children.Add(_calBox);

        _note.TextWrapping = TextWrapping.Wrap;
        _note.FontSize = 11;
        _note.VerticalAlignment = VerticalAlignment.Center;
        var close = new Button { Content = "Close", IsCancel = true, ToolTip = "Close, putting back what was applied on its own — a corner dropped or nudged, a lens slider — since the last Apply" };
        foreach (Button b in new[] { close, _apply })
        {
            b.Padding = new Thickness(14, 4, 14, 4);
            b.Margin = new Thickness(8, 0, 0, 0);
            b.MinWidth = 80;
        }
        close.Click += (_, _) => Close();
        _apply.Click += (_, _) => Apply(false);
        var bottom = new DockPanel { Margin = new Thickness(0, 14, 0, 0) };
        DockPanel.SetDock(_apply, Dock.Right);
        DockPanel.SetDock(close, Dock.Right);
        bottom.Children.Add(_apply);
        bottom.Children.Add(close);
        bottom.Children.Add(_note);
        root.Children.Add(bottom);

        // Up to what the screen has: the hardware form is taller than a small
        // display, and only then does it scroll.
        Content = new ScrollViewer
        {
            Content = root,
            VerticalScrollBarVisibility = ScrollBarVisibility.Auto,
            HorizontalScrollBarVisibility = ScrollBarVisibility.Disabled,
            MaxHeight = Math.Max(300, SystemParameters.WorkArea.Height - 80),
        };
        UpdateVisibility();

        _timer.Tick += (_, _) => RefreshPictures();
        Loaded += (_, _) =>
        {
            _timer.Start();
            CoreBridge.IoRequest("config", null, OnConfig);
        };
        _nudgeRest.Tick += (_, _) =>
        {
            _nudgeRest.Stop();
            if (_applied == "hardware") Apply(true);
        };
        // However it is closed — the button, Esc, the window's own — a nudge
        // still waiting is dropped, and the kept config is put back first if
        // the dialog has applied anything on its own since.
        Closing += (_, e) =>
        {
            _nudgeRest.Stop();
            if (!_unkept || _kept == null) return;
            e.Cancel = true;
            PutBack();
        };
        Closed += (_, _) =>
        {
            _closed = true;
            _timer.Stop();
        };
    }

    // ── building ────────────────────────────────────────────────────────────

    private void BuildPob()
    {
        _pobBox.Margin = new Thickness(0, 10, 0, 0);
        _pobUrl.ToolTip = "http://192.168.1.41:8033";
        _probe.Click += (_, _) => Probe();
        _pobBox.Children.Add(Row("Address", Fill(_pobUrl, (FrameworkElement)Line(_probe, HelpButton(() => "The other machine's instance address — what its toolbar badge copies and `pob status` prints. Its frame is read from there and every click and key is sent there.")))));
    }

    private void BuildHardware()
    {
        _hwBox.Margin = new Thickness(0, 10, 0, 0);
        _hwBox.Children.Add(Row("Input", Segments(new[] { "Webcam", "Image URL" }, _kindButtons, "pob-io-kind", i =>
        {
            _kind = i;
            UpdateVisibility();
            ListDevicesOnce();
            PickChanged();
        }, stretch: false)));

        _refresh.Click += (_, _) =>
        {
            Say("");
            LoadDevices();
            LoadFormats(true);
        };
        // The combo is emptied and refilled when the cameras are listed; only
        // where it settles is a pick.
        _device.SelectionChanged += (_, _) => { if (_device.SelectedIndex >= 0) PickChanged(); };
        _deviceRow = Row("Camera", Fill(_device, _refresh));
        _hwBox.Children.Add(_deviceRow);
        SetDevice("");

        _size.ToolTip = "Empty for the camera's own";
        _fps.ToolTip = "Frames per second — empty for the camera's own";
        _size.AddHandler(System.Windows.Controls.Primitives.TextBoxBase.TextChangedEvent,
            new TextChangedEventHandler((_, _) => FillFps()));
        _cameraRow = Row("Size / fps", Line(_size, _fps,
            HelpButton(() => "What the camera captures at, as it says it can. Empty is its own choice, which for a capture card may be less than it can do: pick the largest size for the sharpest picture of the screen. The list is read from the camera when it is picked.")));
        _hwBox.Children.Add(_cameraRow);

        _inUrl.ToolTip = "http://camera.local/snapshot.jpg — or an MJPEG stream";
        _urlRow = Row("Picture", _inUrl);
        _hwBox.Children.Add(_urlRow);

        _hwBox.Children.Add(Row("Screen", Line(_screenW, new TextBlock { Text = "×", Foreground = Dim, VerticalAlignment = VerticalAlignment.Center }, _screenH,
            HelpButton(() => "Required: the resolution of the screen the camera is looking at. The straightened frame is rendered at exactly this size, so a pixel in the frame is a pixel on that screen, and the board puts the pointer in those pixels — its SCREEN_WIDTH and SCREEN_HEIGHT must be the same."))));

        _outUrl.ToolTip = "http://192.168.1.50 — the pico-hid board's address";
        TextSearch.SetTextPath(_outUrl, nameof(Board.Url));
        _scan.Click += (_, _) => Scan();
        _hwBox.Children.Add(Row("Output", Fill(_outUrl, _scan)));

        _hwBox.Children.Add(Row("Mouse", Line((FrameworkElement)Segments(new[] { "Absolute", "Relative", "Follow" }, _mouseButtons, "pob-io-mouse", i =>
        {
            _mouse = i;
        }, stretch: false), HelpButton(() => MouseHints[_mouse]))));
    }

    private void BuildCalibration()
    {
        _calBox.Margin = new Thickness(0, 10, 0, 0);
        var head = new DockPanel();
        var title = new TextBlock { Text = "Calibration", FontWeight = FontWeights.SemiBold, Margin = new Thickness(0, 0, 8, 0) };
        DockPanel.SetDock(title, Dock.Left);
        head.Children.Add(title);
        FrameworkElement help = HelpButton(() => "Put the four corners on the four corners of the screen in the camera's picture — top-left, top-right, bottom-right, bottom-left — and the picture on the right is what the agent sees. Drag a corner to move it, or click it and use the arrows to nudge it a camera pixel at a time; hold an arrow to keep going. A wide lens bows the screen's edges outward; a little negative k1 bows them back. Auto-detect finds the brightest large region, which is nearly always the screen, and is a start to nudge.");
        help.Margin = new Thickness(0, 0, 8, 0);
        DockPanel.SetDock(help, Dock.Left);
        head.Children.Add(help);
        _calStatus.FontSize = 11;
        _calStatus.Foreground = Dim;
        _calStatus.TextTrimming = TextTrimming.CharacterEllipsis;
        _calStatus.VerticalAlignment = VerticalAlignment.Center;
        head.Children.Add(_calStatus);
        _calBox.Children.Add(head);

        _raw.Empty = NoRaw;
        _out.Empty = "Apply to see the frame.";
        // A drop applies on its own while the machine is in hardware mode, so
        // the straightened picture beside it shows the result as it is made.
        _raw.CornerDropped += () =>
        {
            if (_applied == "hardware") Apply(true);
        };
        var pictures = new Grid { Margin = new Thickness(0, 8, 0, 4) };
        pictures.ColumnDefinitions.Add(new ColumnDefinition());
        pictures.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(12) });
        pictures.ColumnDefinitions.Add(new ColumnDefinition());
        UIElement left = Captioned(_raw, Hint("camera — drag the corners onto the screen's"));
        UIElement right = Captioned(_out, _outCaption);
        Grid.SetColumn(right, 2);
        pictures.Children.Add(left);
        pictures.Children.Add(right);
        _calBox.Children.Add(pictures);

        var reset = new Button { Content = "Reset" };
        reset.Click += (_, _) => _raw.ResetCorners();
        _detect.Click += (_, _) => Detect();
        string[] arrows = { "←", "↑", "↓", "→" };
        int[][] steps = { new[] { -1, 0 }, new[] { 0, -1 }, new[] { 0, 1 }, new[] { 1, 0 } };
        var pad = new StackPanel { Orientation = Orientation.Horizontal };
        for (int i = 0; i < 4; i++)
        {
            int[] step = steps[i];
            // Held, it repeats after a pause, as a key does.
            var arrow = new RepeatButton { Content = arrows[i], Delay = 400, Interval = 50, Width = 28, Margin = new Thickness(2, 0, 0, 0) };
            arrow.Click += (_, _) => Nudge(step[0], step[1]);
            _nudge[i] = arrow;
            pad.Children.Add(arrow);
        }
        _raw.SelectionChanged += UpdateNudge;
        var nudging = new StackPanel { Orientation = Orientation.Horizontal };
        _nudgeLabel.Margin = new Thickness(0, 0, 6, 0);
        nudging.Children.Add(_nudgeLabel);
        nudging.Children.Add(pad);
        _calBox.Children.Add(Row("Corners", Fill((FrameworkElement)Line(_detect, reset), nudging)));
        UpdateNudge();
        // Both sliders in one row, each with its name before it.
        var lens = new Grid();
        lens.ColumnDefinitions.Add(new ColumnDefinition());
        lens.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(14) });
        lens.ColumnDefinitions.Add(new ColumnDefinition());
        UIElement k2 = LensRow("k2", _k2);
        Grid.SetColumn(k2, 2);
        lens.Children.Add(LensRow("k1", _k1));
        lens.Children.Add(k2);
        _calBox.Children.Add(Row("Lens", lens));
    }

    private static TextBlock Hint(string text) => new()
    {
        Text = text,
        TextWrapping = TextWrapping.Wrap,
        Foreground = Dim,
        FontSize = 11,
        Margin = new Thickness(0, 6, 0, 0),
    };

    // One labelled row: the name on the left, whatever it sets beside it.
    private static FrameworkElement Row(string name, UIElement content)
    {
        var row = new DockPanel { Margin = new Thickness(0, 6, 0, 0) };
        var label = new TextBlock
        {
            Text = name,
            Width = 76,
            TextAlignment = TextAlignment.Right,
            Foreground = Dim,
            VerticalAlignment = VerticalAlignment.Center,
            Margin = new Thickness(0, 0, 8, 0),
        };
        DockPanel.SetDock(label, Dock.Left);
        row.Children.Add(label);
        row.Children.Add(content);
        return row;
    }

    // Controls side by side at their own widths.
    private static UIElement Line(params FrameworkElement[] items)
    {
        var line = new StackPanel { Orientation = Orientation.Horizontal };
        foreach (FrameworkElement item in items)
        {
            item.Margin = new Thickness(0, 0, 8, 0);
            if (item is Button b && b.Tag is not "help") b.Padding = new Thickness(10, 2, 10, 2);
            line.Children.Add(item);
        }
        return line;
    }

    // One control taking the row, with another at its own width after it.
    private static UIElement Fill(FrameworkElement main, FrameworkElement trailing)
    {
        var panel = new DockPanel();
        trailing.Margin = new Thickness(8, 0, 0, 0);
        if (trailing is Button b && b.Tag is not "help") b.Padding = new Thickness(10, 2, 10, 2);
        DockPanel.SetDock(trailing, Dock.Right);
        panel.Children.Add(trailing);
        panel.Children.Add(main);
        return panel;
    }

    // Radio buttons drawn as toggle buttons: one segmented control.
    private static UIElement Segments(string[] labels, RadioButton[] buttons, string group, Action<int> picked, bool stretch)
    {
        var grid = new UniformGrid { Rows = 1, Columns = labels.Length };
        if (!stretch) grid.HorizontalAlignment = HorizontalAlignment.Left;
        var toggleStyle = Application.Current.TryFindResource(typeof(ToggleButton)) as Style;
        for (int i = 0; i < labels.Length; i++)
        {
            int index = i;
            var button = new RadioButton
            {
                Content = labels[i],
                GroupName = group,
                Padding = new Thickness(14, 4, 14, 4),
                HorizontalContentAlignment = HorizontalAlignment.Center,
            };
            if (toggleStyle != null) button.Style = toggleStyle;
            button.Checked += (_, _) => picked(index);
            buttons[i] = button;
            grid.Children.Add(button);
        }
        return grid;
    }

    private static UIElement Captioned(PictureView picture, TextBlock caption)
    {
        var panel = new StackPanel();
        picture.Height = 188;
        panel.Children.Add(picture);
        caption.Margin = new Thickness(0, 4, 0, 0);
        panel.Children.Add(caption);
        return panel;
    }

    private static Slider LensSlider() => new()
    {
        Minimum = -0.5,
        Maximum = 0.5,
        TickFrequency = 0.005,
        IsSnapToTickEnabled = true,
        SmallChange = 0.005,
        LargeChange = 0.05,
    };

    private UIElement LensRow(string name, Slider slider)
    {
        var value = new TextBlock
        {
            Width = 52,
            TextAlignment = TextAlignment.Right,
            FontFamily = new FontFamily("Consolas"),
            FontSize = 11,
            VerticalAlignment = VerticalAlignment.Center,
            Text = "0.000",
        };
        slider.ValueChanged += (_, e) => value.Text = e.NewValue.ToString("0.000", CultureInfo.InvariantCulture);
        // Let go, not every step on the way: each apply restarts the
        // straightening on the machine.
        slider.AddHandler(Thumb.DragCompletedEvent, new DragCompletedEventHandler((_, _) =>
        {
            if (_applied == "hardware") Apply(true);
        }));
        var label = new TextBlock { Text = name, Foreground = Dim, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(0, 0, 6, 0) };
        var panel = (DockPanel)Fill(slider, value);
        DockPanel.SetDock(label, Dock.Left);
        panel.Children.Insert(0, label);
        return panel;
    }

    private void UpdateVisibility()
    {
        _pobBox.Visibility = _mode == 1 ? Visibility.Visible : Visibility.Collapsed;
        _hwBox.Visibility = _mode == 2 ? Visibility.Visible : Visibility.Collapsed;
        _calBox.Visibility = _mode == 2 ? Visibility.Visible : Visibility.Collapsed;
        if (_deviceRow == null) return;
        _deviceRow.Visibility = _kind == 0 ? Visibility.Visible : Visibility.Collapsed;
        _cameraRow.Visibility = _kind == 0 ? Visibility.Visible : Visibility.Collapsed;
        _urlRow.Visibility = _kind == 1 ? Visibility.Visible : Visibility.Collapsed;
    }

    private void Say(string text, bool bad = false)
    {
        _note.Text = text;
        _note.Foreground = bad ? Bad : Dim;
    }

    // ── JSON helpers ────────────────────────────────────────────────────────

    private static JsonObject Child(JsonObject obj, string name)
    {
        if (obj[name] is JsonObject child) return child;
        child = new JsonObject();
        obj[name] = child;
        return child;
    }

    private static string Str(JsonNode? node, string fallback = "")
    {
        if (node is JsonValue v && v.TryGetValue(out string? s) && s != null) return s;
        return fallback;
    }

    private static double Num(JsonNode? node, double fallback = 0)
    {
        if (node is JsonValue v && v.TryGetValue(out double d)) return d;
        return fallback;
    }

    private static string Str(JsonElement? obj, string name, string fallback = "")
    {
        if (obj is JsonElement o && o.ValueKind == JsonValueKind.Object &&
            o.TryGetProperty(name, out JsonElement v) && v.ValueKind == JsonValueKind.String)
            return v.GetString() ?? fallback;
        return fallback;
    }

    private static double Num(JsonElement? obj, string name, double fallback = 0)
    {
        if (obj is JsonElement o && o.ValueKind == JsonValueKind.Object &&
            o.TryGetProperty(name, out JsonElement v) && v.ValueKind == JsonValueKind.Number)
            return v.GetDouble();
        return fallback;
    }

    private static JsonElement? Obj(JsonElement? obj, string name)
    {
        if (obj is JsonElement o && o.ValueKind == JsonValueKind.Object &&
            o.TryGetProperty(name, out JsonElement v) && v.ValueKind == JsonValueKind.Object)
            return v;
        return null;
    }

    private static string Number(double value) =>
        value == Math.Floor(value)
            ? ((long)value).ToString(CultureInfo.InvariantCulture)
            : value.ToString("0.###", CultureInfo.InvariantCulture);

    private static int ParseInt(string text) =>
        int.TryParse(text.Trim(), NumberStyles.Integer, CultureInfo.InvariantCulture, out int n) ? n : 0;

    // ── the cameras ─────────────────────────────────────────────────────────

    // Whether the form has a camera picked — which the core opens for the
    // picture without it being applied.
    private bool Previewing => _mode == 2 && _kind == 0;

    // Whether there is a camera's picture to ask for: the picked camera's, or
    // the running source's.
    private bool HasRaw => Previewing || _applied == "hardware";

    private string PickKey() => Previewing ? "camera " + SelectedDevice() : "running";

    // The camera as picked in the form, added to a request for the core to
    // show it — nothing when the picture is the running source's.
    private Dictionary<string, object?> WithCamera(Dictionary<string, object?> parameters)
    {
        if (Previewing)
        {
            parameters["camera"] = new Dictionary<string, object?>
            {
                ["device"] = SelectedDevice(),
                ["size"] = _size.Text.Trim(),
                ["fps"] = ParseInt(_fps.Text),
            };
        }
        return parameters;
    }

    // The form's camera changed — the mode, the kind of input or the camera
    // itself. A camera picked is a camera shown, before Apply: the picture up
    // is of the one before, so it goes, and the new one is asked for.
    private void PickChanged()
    {
        if (_closed || !_loaded) return;
        string key = PickKey();
        if (key == _pickKey) return;
        _pickKey = key;
        LoadFormats(false);
        _raw.SetImage(null, Previewing ? "Opening the camera…" : (HasRaw ? "" : NoRaw));
        RefreshPictures();
    }

    private string SelectedDevice()
    {
        int row = _device.SelectedIndex;
        return row >= 0 && row < _deviceIds.Count ? _deviceIds[row] : "";
    }

    // Rebuilds the combo: the first camera, the ones found, and the one io.json
    // names even when it is not plugged in right now.
    private void SetDevice(string id)
    {
        _device.Items.Clear();
        _deviceIds.Clear();
        _deviceIds.Add("");
        _device.Items.Add("default");
        int active = 0;
        foreach ((string foundId, string label) in _found)
        {
            if (foundId.Length == 0) continue;
            if (foundId == id) active = _deviceIds.Count;
            _deviceIds.Add(foundId);
            _device.Items.Add(label);
        }
        if (id.Length > 0 && active == 0)
        {
            active = _deviceIds.Count;
            _deviceIds.Add(id);
            _device.Items.Add(id);
        }
        _device.SelectedIndex = active;
    }

    // Reads what the picked camera captures at, once a camera, for the size
    // and rate dropdowns.
    private void LoadFormats(bool again)
    {
        if (!_loaded || !Previewing || _listingFormats) return;
        string device = SelectedDevice();
        if (!again && _formatsDevice == device) return;
        _formatsDevice = device;
        _listingFormats = true;
        CoreBridge.IoRequest("formats", new Dictionary<string, object?> { ["device"] = device }, (reply, error) =>
        {
            _listingFormats = false;
            if (_closed) return;
            _formats.Clear();
            if (error == null && reply is JsonElement r && r.TryGetProperty("formats", out JsonElement list) &&
                list.ValueKind == JsonValueKind.Array)
            {
                foreach (JsonElement f in list.EnumerateArray())
                {
                    var rates = new List<int>();
                    if (f.TryGetProperty("fps", out JsonElement fps) && fps.ValueKind == JsonValueKind.Array)
                        foreach (JsonElement n in fps.EnumerateArray())
                            if (n.TryGetInt32(out int v)) rates.Add(v);
                    _formats.Add((Str(f, "size"), rates.ToArray()));
                }
            }
            string text = _size.Text;
            _size.Items.Clear();
            foreach ((string size, _) in _formats) _size.Items.Add(size);
            _size.Text = text;
            FillFps();
            // The pick moved on while this was out.
            if (SelectedDevice() != device) LoadFormats(false);
        });
    }

    // The rates the size picked takes — or any size takes, with none picked —
    // fastest first.
    private void FillFps()
    {
        string size = _size.Text.Trim();
        var rates = new SortedSet<int>(Comparer<int>.Create((a, b) => b.CompareTo(a)));
        foreach ((string s, int[] fps) in _formats)
            if (size.Length == 0 || s == size)
                rates.UnionWith(fps);
        string text = _fps.Text;
        _fps.Items.Clear();
        foreach (int r in rates) _fps.Items.Add(r.ToString(CultureInfo.InvariantCulture));
        _fps.Text = text;
    }

    // Fills the camera list the first time it is on show.
    private void ListDevicesOnce()
    {
        if (_loaded && Previewing && !_listed) LoadDevices();
    }

    private void LoadDevices()
    {
        _listed = true;
        _refresh.IsEnabled = false;
        CoreBridge.IoRequest("devices", null, (reply, error) =>
        {
            if (_closed) return;
            _refresh.IsEnabled = true;
            if (error != null)
            {
                Say("Cannot list cameras: " + error, true);
                return;
            }
            _found.Clear();
            if (reply is JsonElement r && r.TryGetProperty("devices", out JsonElement list) &&
                list.ValueKind == JsonValueKind.Array)
            {
                foreach (JsonElement dev in list.EnumerateArray())
                {
                    string id = Str(dev, "id");
                    string name = Str(dev, "name", id);
                    _found.Add((id, id == name ? name : $"{name} [{id}]"));
                }
            }
            SetDevice(SelectedDevice());
            if (_found.Count == 0)
                Say("No camera was found — plug one in, and check ffmpeg is installed.", true);
        });
    }

    // ── form <-> config ─────────────────────────────────────────────────────

    private void FillForm(JsonObject cfg)
    {
        _config = cfg;
        _mode = Math.Max(0, Array.IndexOf(Modes, Str(cfg["mode"], "local")));
        _modeButtons[_mode].IsChecked = true;
        _pobUrl.Text = Str((cfg["pob"] as JsonObject)?["url"]);

        var hw = cfg["hardware"] as JsonObject;
        var input = hw?["input"] as JsonObject;
        var output = hw?["output"] as JsonObject;

        _kind = Str(input?["kind"], "webcam") == "url" ? 1 : 0;
        _kindButtons[_kind].IsChecked = true;
        SetDevice(Str(input?["device"]));
        _size.Text = Str(input?["size"]);
        double fps = Num(input?["fps"]);
        _fps.Text = fps > 0 ? Number(fps) : "";
        _inUrl.Text = Str(input?["url"]);
        // No size is guessed: it has to be the target's own, and match the board.
        double sw = 0, sh = 0;
        if (input?["screen"] is JsonArray screen && screen.Count == 2)
        {
            sw = Num(screen[0]);
            sh = Num(screen[1]);
        }
        bool sized = sw > 0 && sh > 0;
        _screenW.Text = sized ? Number(sw) : "";
        _screenH.Text = sized ? Number(sh) : "";
        _k1.Value = Num(input?["k1"]);
        _k2.Value = Num(input?["k2"]);
        if (input?["corners"] is JsonArray corners && corners.Count == 4)
        {
            var points = new Point[4];
            for (int i = 0; i < 4; i++)
                points[i] = new Point(Num(corners[i]?["x"], PictureView.DefaultCorners[i].X),
                                      Num(corners[i]?["y"], PictureView.DefaultCorners[i].Y));
            _raw.SetCorners(points);
        }
        else
        {
            _raw.ResetCorners();
        }
        _outUrl.Text = Str(output?["url"]);
        _mouse = Math.Max(0, Array.IndexOf(Mice, Str(output?["mouse"], "absolute")));
        _mouseButtons[_mouse].IsChecked = true;
        UpdateVisibility();
    }

    // Writes the form into the kept config and hands it back.
    private JsonObject ReadForm()
    {
        JsonObject cfg = _config;
        cfg["mode"] = Modes[_mode];
        Child(cfg, "pob")["url"] = _pobUrl.Text.Trim();
        JsonObject hw = Child(cfg, "hardware");
        JsonObject input = Child(hw, "input");
        JsonObject output = Child(hw, "output");
        input["kind"] = Kinds[_kind];
        input["device"] = SelectedDevice();
        input["size"] = _size.Text.Trim();
        input["fps"] = ParseInt(_fps.Text);
        input["url"] = _inUrl.Text.Trim();
        input["screen"] = new JsonArray(ParseInt(_screenW.Text), ParseInt(_screenH.Text));
        var corners = new JsonArray();
        foreach (Point p in _raw.Corners)
            corners.Add(new JsonObject { ["x"] = p.X, ["y"] = p.Y });
        input["corners"] = corners;
        input["k1"] = _k1.Value;
        input["k2"] = _k2.Value;
        output["url"] = _outUrl.Text.Trim();
        output["mouse"] = Mice[_mouse];
        output.Remove("mouse_scale"); // gone: the board positions absolutely
        return cfg;
    }

    // ── apply and state ─────────────────────────────────────────────────────

    private void OnConfig(JsonElement? reply, string? error)
    {
        if (_closed) return;
        if (error != null)
        {
            Say("Cannot read the IO config: " + error, true);
            return;
        }
        if (Obj(reply, "config") is not JsonElement cfg) return;
        if (JsonNode.Parse(cfg.GetRawText()) is not JsonObject parsed) return;
        FillForm(parsed);
        _kept = JsonNode.Parse(cfg.GetRawText());
        _loaded = true;
        _apply.IsEnabled = true;
        ShowState(Obj(reply, "state"));
        ListDevicesOnce();
        PickChanged();
        RefreshPictures();
    }

    // Writes the form to the machine. Quiet when it is the dialog's own doing
    // — a corner dropped, a lens slider let go — rather than the Apply button.
    private void Apply(bool quiet)
    {
        if (!_loaded) return;
        JsonObject cfg = ReadForm();
        _apply.IsEnabled = false;
        // A copy: the serializer reads it on its way out, and the kept config
        // goes on being edited.
        var parameters = new Dictionary<string, object?> { ["config"] = JsonNode.Parse(cfg.ToJsonString()) };
        CoreBridge.IoRequest("set", parameters, (reply, error) =>
        {
            if (_closed) return;
            _apply.IsEnabled = true;
            if (error != null)
            {
                Say(error, true);
                return;
            }
            // Only what the core holds, not the form: fields typed since are
            // not thrown away by an apply that a corner drop made.
            if (Obj(reply, "config") is JsonElement applied &&
                JsonNode.Parse(applied.GetRawText()) is JsonObject parsed)
                _config = parsed;
            // Apply keeps; what the dialog applies on its own is only tried,
            // and Close takes it back.
            if (quiet)
                _unkept = true;
            else
            {
                _kept = JsonNode.Parse(_config.ToJsonString());
                _unkept = false;
            }
            ShowState(Obj(reply, "state"));
            if (!quiet)
                Say(_applied == "local" ? "Back to the window." : "Applied — the frame now comes from the remote.");
            RefreshPictures();
        });
    }

    private void SetApplied(string mode)
    {
        _applied = mode;
        if (!HasRaw) _raw.SetImage(null, NoRaw);
        if (mode == "hardware") return;
        _out.SetImage(null, "Apply to see the frame.");
        _outCaption.Text = "straightened";
    }

    private void ShowState(JsonElement? state)
    {
        if (state == null) return;
        string mode = Str(state, "mode", "local");
        string label = Str(state, "label");
        string detail = Str(state, "detail");
        string error = Str(state, "error");
        int width = (int)Num(state, "width");
        int height = (int)Num(state, "height");
        string text = mode;
        if (label.Length > 0) text += " — " + label;
        if (width > 0) text += $" — {width}×{height}";
        _state.Text = text;
        _state.ToolTip = detail.Length > 0 ? detail : null;
        _calStatus.Text = error.Length > 0 ? error : detail;
        _calStatus.Foreground = error.Length > 0 ? Bad : Dim;
        SetApplied(mode);
    }

    // ── the other Pob ───────────────────────────────────────────────────────

    private void Probe()
    {
        _probe.IsEnabled = false;
        CoreBridge.IoRequest("probe", new Dictionary<string, object?> { ["url"] = _pobUrl.Text.Trim() }, (reply, error) =>
        {
            if (_closed) return;
            _probe.IsEnabled = true;
            if (error != null)
            {
                Say(error, true);
                return;
            }
            Say($"Found {Str(reply, "instance", "a Pob")} at {Str(reply, "url")}.");
        });
    }

    // ── nudging and cancel ──────────────────────────────────────────────────

    // A ? in a circle: the help for whatever it sits beside, in a popup when
    // clicked, so the form itself is only the form. The text is read when it
    // opens, for help that changes with the form.
    private static FrameworkElement HelpButton(Func<string> text)
    {
        var face = new Grid { Width = 16, Height = 16 };
        face.Children.Add(new System.Windows.Shapes.Ellipse { Stroke = Dim, StrokeThickness = 1.2 });
        face.Children.Add(new TextBlock
        {
            Text = "?",
            FontSize = 11,
            FontWeight = FontWeights.SemiBold,
            Foreground = Dim,
            HorizontalAlignment = HorizontalAlignment.Center,
            VerticalAlignment = VerticalAlignment.Center,
        });
        var button = new Button { Content = face, Tag = "help", ToolTip = "What is this?", Padding = new Thickness(2), VerticalAlignment = VerticalAlignment.Center };
        if (Application.Current.TryFindResource(ToolBar.ButtonStyleKey) is Style flat) button.Style = flat;
        var body = new TextBlock { TextWrapping = TextWrapping.Wrap, MaxWidth = 320, FontSize = 12 };
        var popup = new Popup
        {
            PlacementTarget = button,
            Placement = PlacementMode.Bottom,
            StaysOpen = false,
            AllowsTransparency = true,
            Child = new Border
            {
                Background = SystemColors.WindowBrush,
                BorderBrush = Dim,
                BorderThickness = new Thickness(1),
                Padding = new Thickness(10),
                Child = body,
            },
        };
        button.Click += (_, _) =>
        {
            body.Text = text();
            popup.IsOpen = !popup.IsOpen;
        };
        return button;
    }

    // The arrows work on a corner once one is picked, and there is a picture
    // to count its pixels in.
    private void UpdateNudge()
    {
        bool on = _raw.Selected >= 0 && _raw.Source.Width > 0;
        foreach (RepeatButton arrow in _nudge) arrow.IsEnabled = on;
        _nudgeLabel.Text = _raw.Selected >= 0 ? PictureView.Labels[_raw.Selected] + " —" : "click a corner to nudge it";
    }

    private void Nudge(int dx, int dy)
    {
        if (!_raw.Nudge(dx, dy) || _applied != "hardware") return;
        _nudgeRest.Stop();
        _nudgeRest.Start();
    }

    // Puts back the kept config, then closes.
    private void PutBack()
    {
        if (_puttingBack || _kept == null) return;
        _puttingBack = true;
        var parameters = new Dictionary<string, object?> { ["config"] = JsonNode.Parse(_kept.ToJsonString()) };
        CoreBridge.IoRequest("set", parameters, (_, error) =>
        {
            _puttingBack = false;
            if (_closed) return;
            if (error != null)
            {
                // A second Close closes regardless.
                Say("Cannot put the config back: " + error + " — Close again to leave it.", true);
                _unkept = false;
                return;
            }
            _unkept = false;
            Close();
        });
    }

    // ── the board ───────────────────────────────────────────────────────────

    // Looks for pico-hid boards on the local network. One is put straight into
    // the field; several wait in its dropdown.
    private void Scan()
    {
        _scan.IsEnabled = false;
        _scan.Content = "Scanning…";
        Say("Looking for a pico-hid board on the local network…");
        CoreBridge.IoRequest("scan", null, (reply, error) =>
        {
            if (_closed) return;
            _scan.IsEnabled = true;
            _scan.Content = "Scan";
            if (error != null)
            {
                Say("Cannot scan the network: " + error, true);
                return;
            }
            var boards = new List<Board>();
            if (reply is JsonElement r && r.TryGetProperty("boards", out JsonElement list) &&
                list.ValueKind == JsonValueKind.Array)
            {
                foreach (JsonElement b in list.EnumerateArray())
                    boards.Add(new Board(Str(b, "url"), Str(b, "id")));
            }
            // Emptying the list empties the field with it.
            string typed = _outUrl.Text;
            _outUrl.Items.Clear();
            foreach (Board board in boards) _outUrl.Items.Add(board);
            _outUrl.Text = typed;
            if (boards.Count == 0)
            {
                Say("No pico-hid board was found — check it is powered and on this network.", true);
                return;
            }
            if (boards.Count == 1)
            {
                Board only = boards[0];
                _outUrl.Text = only.Url;
                Say($"Found {(only.Id.Length > 0 ? only.Id : "a pico-hid board")} at {only.Url} — Apply to use it.");
                return;
            }
            Say($"Found {boards.Count} boards — pick one from the Output list.");
        });
    }

    // ── calibration ─────────────────────────────────────────────────────────

    private static BitmapSource? Decode(JsonElement? reply)
    {
        string encoded = Str(reply, "image");
        if (encoded.Length == 0) return null;
        try
        {
            var image = new BitmapImage();
            using var stream = new MemoryStream(Convert.FromBase64String(encoded));
            image.BeginInit();
            image.CacheOption = BitmapCacheOption.OnLoad;
            image.StreamSource = stream;
            image.EndInit();
            image.Freeze();
            return image;
        }
        catch (Exception)
        {
            return null;
        }
    }

    // Both pictures, refetched while the dialog is up, one request of each in
    // flight at a time: the camera's — the one picked in the form, applied or
    // not, or failing that the running source — so it can be aimed with the
    // corners over it, and in hardware mode the straightened one so the
    // corners can be judged.
    private void RefreshPictures()
    {
        if (_closed || !_loaded) return;
        double dpi = VisualTreeHelper.GetDpi(this).DpiScaleX;
        var Params = () => new Dictionary<string, object?>
        {
            ["maxWidth"] = (int)Math.Ceiling(320 * (dpi > 0 ? dpi : 1)),
            ["quality"] = 70,
        };
        if (HasRaw && !_rawBusy)
        {
            _rawBusy = true;
            string asked = PickKey();
            CoreBridge.IoRequest("raw", WithCamera(Params()), (reply, error) =>
            {
                _rawBusy = false;
                // The pick moved on while this was out: it is a picture of
                // the camera before.
                if (_closed || !HasRaw || asked != PickKey()) return;
                BitmapSource? image = error == null ? Decode(reply) : null;
                if (image != null)
                {
                    _raw.SetImage(image, "");
                    _raw.Source = new Size(Num(reply, "sourceWidth", image.PixelWidth), Num(reply, "sourceHeight", image.PixelHeight));
                    UpdateNudge();
                }
                else
                    _raw.SetImage(null, error != null ? "No camera picture: " + error.Trim() : "No camera picture.");
            });
        }
        if (_applied == "hardware" && !_outBusy)
        {
            _outBusy = true;
            CoreBridge.IoRequest("frame", Params(), (reply, error) =>
            {
                _outBusy = false;
                if (_closed || _applied != "hardware") return;
                BitmapSource? image = error == null ? Decode(reply) : null;
                if (image != null)
                {
                    _out.SetImage(image, "");
                    int sw = (int)Num(reply, "sourceWidth");
                    int sh = (int)Num(reply, "sourceHeight");
                    if (sw > 0) _outCaption.Text = $"straightened — {sw}×{sh}";
                }
                else
                {
                    _out.SetImage(null, error != null ? "No frame: " + error.Trim() : "No frame.");
                }
            });
        }
    }

    private void Detect()
    {
        _detect.IsEnabled = false;
        CoreBridge.IoRequest("detect", WithCamera(new Dictionary<string, object?>()), (reply, error) =>
        {
            if (_closed) return;
            _detect.IsEnabled = true;
            if (error != null)
            {
                Say(error, true);
                return;
            }
            var points = new List<Point>();
            if (reply is JsonElement r && r.TryGetProperty("corners", out JsonElement list) &&
                list.ValueKind == JsonValueKind.Array)
            {
                foreach (JsonElement p in list.EnumerateArray())
                    points.Add(new Point(Num(p, "x"), Num(p, "y")));
            }
            if (points.Count != 4)
            {
                Say("Auto-detect did not find four corners.", true);
                return;
            }
            _raw.SetCorners(points.ToArray());
            Say("Corners set to the brightest region — drag them to fit, then Apply.");
            if (_applied == "hardware") Apply(true);
        });
    }
}

// One of the dialog's two pictures: black, with whatever it has fitted into it
// and a line of text when it has nothing. With ShowCorners it is the camera's
// picture with the screen's four corners over it: a press takes the nearest
// corner within reach, a drag moves it, and letting go reports the drop.
public sealed class PictureView : FrameworkElement
{
    public static readonly Point[] DefaultCorners =
    {
        new(0.1, 0.1), new(0.9, 0.1), new(0.9, 0.9), new(0.1, 0.9),
    };
    public static readonly string[] Labels = { "TL", "TR", "BR", "BL" };
    private const double Handle = 9;

    private static readonly Pen QuadUnder = MakePen(Color.FromArgb(179, 0, 0, 0), 3);
    private static readonly Pen QuadOver = MakePen(Colors.White, 1.5);
    private static readonly Pen HandlePen = MakePen(Colors.Black, 1.5);
    private static readonly Brush HandleFill = MakeBrush(Color.FromArgb(230, 255, 255, 255));
    // The selected corner — what the arrows move — in the accent blue.
    private static readonly Brush PickedFill = MakeBrush(Color.FromRgb(0x33, 0x78, 0xF6));
    private static readonly Pen PickedPen = MakePen(Colors.White, 1.5);
    private static readonly Brush EmptyText = MakeBrush(Color.FromArgb(204, 255, 255, 255));

    public bool ShowCorners { get; init; }
    public string Empty { get; set; } = "";
    public Point[] Corners { get; private set; } = (Point[])DefaultCorners.Clone();
    public event Action? CornerDropped;
    // The corner the arrows nudge, or -1: the one last clicked or dragged.
    public int Selected { get; private set; } = -1;
    public event Action? SelectionChanged;
    // The camera picture's own size, which a nudge's one pixel is of.
    public Size Source { get; set; }

    private BitmapSource? _image;
    private int _dragging = -1;
    // Where the press was from the corner it took, so a click on a handle
    // selects it without moving it.
    private Vector _grab;

    private static Pen MakePen(Color color, double width)
    {
        var pen = new Pen(new SolidColorBrush(color), width);
        pen.Freeze();
        return pen;
    }

    private static Brush MakeBrush(Color color)
    {
        var brush = new SolidColorBrush(color);
        brush.Freeze();
        return brush;
    }

    public void SetImage(BitmapSource? image, string empty)
    {
        _image = image;
        Empty = empty;
        InvalidateVisual();
    }

    public void SetCorners(Point[] corners)
    {
        Corners = (Point[])corners.Clone();
        InvalidateVisual();
    }

    public void ResetCorners() => SetCorners(DefaultCorners);

    // Moves the selected corner by a pixel of the camera's picture.
    public bool Nudge(int dx, int dy)
    {
        if (Selected < 0 || Source.Width <= 0 || Source.Height <= 0) return false;
        Point c = Corners[Selected];
        Corners[Selected] = new Point(
            Math.Clamp(c.X + dx / Source.Width, -0.2, 1.2),
            Math.Clamp(c.Y + dy / Source.Height, -0.2, 1.2));
        InvalidateVisual();
        return true;
    }

    // Where the picture sits inside the black box: fitted, centred.
    private bool Fit(out Rect rect)
    {
        rect = Rect.Empty;
        if (_image == null || ActualWidth <= 0 || ActualHeight <= 0 ||
            _image.PixelWidth <= 0 || _image.PixelHeight <= 0)
            return false;
        double scale = Math.Min(ActualWidth / _image.PixelWidth, ActualHeight / _image.PixelHeight);
        double w = _image.PixelWidth * scale, h = _image.PixelHeight * scale;
        rect = new Rect((ActualWidth - w) / 2, (ActualHeight - h) / 2, w, h);
        return true;
    }

    protected override void OnRender(DrawingContext dc)
    {
        dc.DrawRectangle(Brushes.Black, null, new Rect(0, 0, ActualWidth, ActualHeight));
        bool has = Fit(out Rect rect);
        if (has) dc.DrawImage(_image, rect);
        if (Empty.Length > 0)
        {
            var text = new FormattedText(Empty, CultureInfo.CurrentUICulture, FlowDirection.LeftToRight,
                new Typeface("Segoe UI"), 11, EmptyText, VisualTreeHelper.GetDpi(this).PixelsPerDip)
            {
                MaxTextWidth = Math.Max(1, ActualWidth - 16),
                TextAlignment = TextAlignment.Center,
            };
            dc.DrawText(text, new Point(8, Math.Max(0, (ActualHeight - text.Height) / 2)));
        }
        if (!has || !ShowCorners) return;

        var points = new Point[4];
        for (int i = 0; i < 4; i++)
            points[i] = new Point(rect.X + Corners[i].X * rect.Width, rect.Y + Corners[i].Y * rect.Height);
        // The quad: white over black so it reads on any picture.
        var quad = new StreamGeometry();
        using (StreamGeometryContext ctx = quad.Open())
        {
            ctx.BeginFigure(points[0], false, true);
            ctx.PolyLineTo(new[] { points[1], points[2], points[3] }, true, true);
        }
        quad.Freeze();
        dc.DrawGeometry(null, QuadUnder, quad);
        dc.DrawGeometry(null, QuadOver, quad);
        for (int i = 0; i < 4; i++)
        {
            // The corner being dragged shows none: the handle would sit on
            // the very corner it is put on.
            if (i == _dragging) continue;
            bool picked = i == Selected;
            dc.DrawEllipse(picked ? PickedFill : HandleFill, picked ? PickedPen : HandlePen, points[i], Handle, Handle);
            var label = new FormattedText(Labels[i], CultureInfo.InvariantCulture, FlowDirection.LeftToRight,
                new Typeface(new FontFamily("Segoe UI"), FontStyles.Normal, FontWeights.SemiBold, FontStretches.Normal),
                8, picked ? Brushes.White : Brushes.Black, VisualTreeHelper.GetDpi(this).PixelsPerDip);
            dc.DrawText(label, new Point(points[i].X - label.Width / 2, points[i].Y - label.Height / 2));
        }
    }

    protected override void OnMouseLeftButtonDown(MouseButtonEventArgs e)
    {
        if (!ShowCorners || !Fit(out Rect rect)) return;
        Point at = e.GetPosition(this);
        // The nearest handle within reach is the one taken.
        int best = -1;
        double bestDistance = Handle * 2.5;
        for (int i = 0; i < 4; i++)
        {
            double dx = rect.X + Corners[i].X * rect.Width - at.X;
            double dy = rect.Y + Corners[i].Y * rect.Height - at.Y;
            double d = Math.Sqrt(dx * dx + dy * dy);
            if (d <= bestDistance)
            {
                bestDistance = d;
                best = i;
            }
        }
        if (best < 0) return;
        _dragging = best;
        _grab = new Point(rect.X + Corners[best].X * rect.Width, rect.Y + Corners[best].Y * rect.Height) - at;
        if (Selected != best)
        {
            Selected = best;
            SelectionChanged?.Invoke();
        }
        CaptureMouse();
        InvalidateVisual();
        e.Handled = true;
    }

    protected override void OnMouseMove(MouseEventArgs e)
    {
        if (_dragging < 0 || !Fit(out Rect rect)) return;
        Point at = e.GetPosition(this) + _grab;
        // A little past the picture's edge is allowed: a screen corner the
        // camera just misses is still a corner.
        Corners[_dragging] = new Point(
            Math.Clamp((at.X - rect.X) / rect.Width, -0.2, 1.2),
            Math.Clamp((at.Y - rect.Y) / rect.Height, -0.2, 1.2));
        InvalidateVisual();
    }

    protected override void OnMouseLeftButtonUp(MouseButtonEventArgs e)
    {
        if (_dragging < 0) return;
        _dragging = -1;
        ReleaseMouseCapture();
        InvalidateVisual();
        CornerDropped?.Invoke();
    }
}
