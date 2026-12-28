using System.Collections.Generic;
using System.Windows;
using System.Windows.Documents;
using System.Windows.Media;

namespace Pob.Views;

// One toolbar icon, drawn from the path data in ToolbarIcons — the drawings the
// Linux shell uses too, shaped after the SF Symbols on the macOS toolbar. Segoe
// MDL2 has no glyph for half of those and a different picture for others (its
// "target" is a map pin), so the icons are Pob's own rather than a font's.
//
// Takes its color from the inherited Foreground, like the TextBlock glyphs it
// replaces: tinting a button still tints what is on it.
public sealed class ToolIcon : FrameworkElement
{
    // On-screen size in DIPs, the same the Linux shell draws at.
    private const double IconSize = 14;

    public static readonly DependencyProperty KindProperty = DependencyProperty.Register(
        nameof(Kind), typeof(string), typeof(ToolIcon),
        new FrameworkPropertyMetadata("", FrameworkPropertyMetadataOptions.AffectsRender));

    public static readonly DependencyProperty ForegroundProperty =
        TextElement.ForegroundProperty.AddOwner(typeof(ToolIcon),
            new FrameworkPropertyMetadata(SystemColors.ControlTextBrush,
                FrameworkPropertyMetadataOptions.Inherits | FrameworkPropertyMetadataOptions.AffectsRender));

    // A name from ToolbarIcons.Paths.
    public string Kind
    {
        get => (string)GetValue(KindProperty);
        set => SetValue(KindProperty, value);
    }

    public Brush Foreground
    {
        get => (Brush)GetValue(ForegroundProperty);
        set => SetValue(ForegroundProperty, value);
    }

    private static readonly Dictionary<string, (Geometry? Stroke, Geometry? Fill)> Parsed = new();

    private static (Geometry? Stroke, Geometry? Fill) Lookup(string kind)
    {
        if (Parsed.TryGetValue(kind, out var found)) return found;
        (Geometry?, Geometry?) made = (null, null);
        if (ToolbarIcons.Paths.TryGetValue(kind, out var data))
            made = (Parse(data.Stroke), Parse(data.Fill));
        Parsed[kind] = made;
        return made;
    }

    // Geometry.Parse fills even-odd unless told otherwise, which is the rule the
    // drawings are made for (a ring is two circles).
    private static Geometry? Parse(string data)
    {
        if (data.Length == 0) return null;
        var geometry = Geometry.Parse(data);
        geometry.Freeze();
        return geometry;
    }

    protected override Size MeasureOverride(Size availableSize) => new(IconSize, IconSize);

    protected override void OnRender(DrawingContext dc)
    {
        var (stroke, fill) = Lookup(Kind);
        var brush = Foreground;
        double scale = IconSize / ToolbarIcons.Size;
        dc.PushTransform(new ScaleTransform(scale, scale));
        if (fill != null) dc.DrawGeometry(brush, null, fill);
        if (stroke != null)
        {
            var pen = new Pen(brush, ToolbarIcons.StrokeWidth)
            {
                StartLineCap = PenLineCap.Round,
                EndLineCap = PenLineCap.Round,
                LineJoin = PenLineJoin.Round,
            };
            dc.DrawGeometry(null, pen, stroke);
        }
        dc.Pop();
    }
}
