#!/usr/bin/env python3
"""The toolbar icons of the Windows and Linux shells, drawn once.

macOS takes its toolbar icons from SF Symbols, which exist nowhere else; the
nearest glyph in Segoe MDL2 or in a GTK icon theme is often a different picture
altogether (a map pin for "target"). So the other two shells draw their own:
this script holds the drawings, shaped after the symbols the macOS toolbar
uses, and writes them out as path data for both.

    python3 assets/icon/toolbar_icons.py              # rewrite the two files
    python3 assets/icon/toolbar_icons.py --preview p.png   # and a picture (needs Pillow)

Writes:
    win/src/Views/ToolbarIcons.g.cs
    linux-x11/src/toolbar_icons.h

Every icon lives in a 16-unit square and is two paths: one stroked (round caps
and joins, STROKE units wide) and one filled (even-odd). The path data is
absolute M / L / C / Z only — the subset WPF's Geometry.Parse and a twenty-line
parser on the cairo side both read, so no arcs: circles are four Béziers.
"""

import math
import os
import sys

SIZE = 16
STROKE = 1.25


# ── path building ────────────────────────────────────────────────────────────

def n(v):
    s = f"{v:.2f}".rstrip("0").rstrip(".")
    return "0" if s == "-0" else s


def pt(p):
    return f"{n(p[0])} {n(p[1])}"


def line(*pts):
    return "M" + pt(pts[0]) + "".join(" L" + pt(p) for p in pts[1:])


def arc(cx, cy, r, a0, a1, move=True):
    """Arc from angle a0 to a1 in degrees; y points down, so angles grow clockwise."""
    steps = max(1, math.ceil(abs(a1 - a0) / 90))
    d = math.radians(a1 - a0) / steps
    k = 4 / 3 * math.tan(d / 4)
    a = math.radians(a0)
    p = (cx + r * math.cos(a), cy + r * math.sin(a))
    out = ("M" if move else "L") + pt(p)
    for _ in range(steps):
        b = a + d
        q = (cx + r * math.cos(b), cy + r * math.sin(b))
        c1 = (p[0] - k * r * math.sin(a), p[1] + k * r * math.cos(a))
        c2 = (q[0] + k * r * math.sin(b), q[1] - k * r * math.cos(b))
        out += f" C{pt(c1)} {pt(c2)} {pt(q)}"
        a, p = b, q
    return out


def circle(cx, cy, r):
    return arc(cx, cy, r, 0, 360) + " Z"


def rpoly(pts, r, closed=True):
    """Polygon (or open polyline) through pts with its corners rounded by r."""
    count = len(pts)
    out = ""
    for i, c in enumerate(pts):
        if not closed and i in (0, count - 1):
            out += ("M" if i == 0 else " L") + pt(c)
            continue
        a, b = pts[i - 1], pts[(i + 1) % count]

        def toward(o):
            dist = math.hypot(o[0] - c[0], o[1] - c[1])
            cut = min(r, dist / 2)
            return (c[0] + (o[0] - c[0]) * cut / dist, c[1] + (o[1] - c[1]) * cut / dist)

        p1, p2 = toward(a), toward(b)
        c1 = (p1[0] + (c[0] - p1[0]) * 2 / 3, p1[1] + (c[1] - p1[1]) * 2 / 3)
        c2 = (p2[0] + (c[0] - p2[0]) * 2 / 3, p2[1] + (c[1] - p2[1]) * 2 / 3)
        out += ("M" if i == 0 else " L") + pt(p1) + f" C{pt(c1)} {pt(c2)} {pt(p2)}"
    return out + (" Z" if closed else "")


def rrect(x, y, w, h, r):
    return rpoly([(x, y), (x + w, y), (x + w, y + h), (x, y + h)], r)


def join(*parts):
    return " ".join(p for p in parts if p)


# ── the icons ────────────────────────────────────────────────────────────────
# name → (stroked path, filled path). The comment names the SF Symbol each one
# stands in for on macOS.

ICONS = {}


def icon(name, stroke="", fill=""):
    ICONS[name] = (stroke, fill)


def gear():  # gearshape
    teeth, outer, inner = 8, 6.7, 5.1
    pts = []
    for i in range(teeth):
        mid = 360 / teeth * i - 90
        for off, rad in ((-15, inner), (-9, outer), (9, outer), (15, inner)):
            a = math.radians(mid + off)
            pts.append((8 + rad * math.cos(a), 8 + rad * math.sin(a)))
    return join(rpoly(pts, 0.5), circle(8, 8, 2.3))


icon("gear", gear())

# folder
icon("folder", rpoly([(1.6, 3.0), (6.0, 3.0), (7.6, 4.8), (14.4, 4.8),
                      (14.4, 13.0), (1.6, 13.0)], 1.3))

# doc.text
icon("doc", join(
    rpoly([(3.4, 1.6), (8.8, 1.6), (12.6, 5.4), (12.6, 14.4), (3.4, 14.4)], 1.4),
    line((8.8, 2.0), (8.8, 5.4), (12.2, 5.4)),
    line((5.8, 8.4), (10.2, 8.4)),
    line((5.8, 11.0), (10.2, 11.0))))


def wand():  # wand.and.rays
    # The stick, bottom-left to its tip, as a thin rotated box.
    ax, ay, bx, by, half = 2.3, 13.7, 8.9, 7.1, 1.15
    ux, uy = (bx - ax) / math.hypot(bx - ax, by - ay), (by - ay) / math.hypot(bx - ax, by - ay)
    px, py = -uy * half, ux * half
    stick = rpoly([(ax + px, ay + py), (bx + px, by + py),
                   (bx - px, by - py), (ax - px, ay - py)], 0.5)
    # The band that marks the tip off from the handle.
    tx, ty = bx - ux * 2.4, by - uy * 2.4
    band = line((tx + px, ty + py), (tx - px, ty - py))
    rays = []
    for ang, r0, r1 in ((-90, 3.0, 5.2), (-45, 3.4, 5.4), (0, 3.0, 5.2),
                        (45, 3.2, 4.8), (-135, 3.2, 4.8)):
        a = math.radians(ang)
        rays.append(line((9.4 + r0 * math.cos(a), 6.6 + r0 * math.sin(a)),
                         (9.4 + r1 * math.cos(a), 6.6 + r1 * math.sin(a))))
    return join(stick, band, *rays)


icon("wand", wand())

# record.circle / record.circle.fill
icon("record", circle(8, 8, 6.4), circle(8, 8, 3.3))
icon("record.fill", "", join(circle(8, 8, 7.0), circle(8, 8, 5.0), circle(8, 8, 3.7)))

# play.fill / stop.fill
icon("play", "", rpoly([(4.4, 2.6), (13.4, 8.0), (4.4, 13.4)], 1.1))
icon("stop", "", rrect(3.2, 3.2, 9.6, 9.6, 1.7))

# scope — a ring with four ticks across it, not a pin
icon("scope", join(
    circle(8, 8, 4.9),
    line((8, 1.2), (8, 5.4)), line((8, 10.6), (8, 14.8)),
    line((1.2, 8), (5.4, 8)), line((10.6, 8), (14.8, 8))))

# crop
icon("crop", join(line((4.4, 1.4), (4.4, 11.6), (14.6, 11.6)),
                  line((1.4, 4.4), (11.6, 4.4), (11.6, 14.6))))

# camera
icon("camera", join(
    rpoly([(1.4, 4.6), (4.9, 4.6), (6.1, 2.7), (9.9, 2.7), (11.1, 4.6),
           (14.6, 4.6), (14.6, 13.2), (1.4, 13.2)], 1.3),
    circle(8, 8.8, 2.6)))

# dot.radiowaves.left.and.right
icon("stream", join(
    arc(8, 8, 3.7, -52, 52), arc(8, 8, 3.7, 128, 232),
    arc(8, 8, 6.5, -52, 52), arc(8, 8, 6.5, 128, 232)),
    circle(8, 8, 1.5))


def hand():  # hand.raised
    # Four fingers side by side, each 2.2 wide with a round top, over a palm
    # that rounds off at the bottom; the thumb leaves the palm at the left.
    edges = [3.6, 5.8, 8.0, 10.2, 12.4]
    tops = [4.4, 2.7, 3.1, 4.9]  # centre of each fingertip's arc
    r = 1.1
    out = "M" + pt((edges[0], 9.4))
    for i, cy in enumerate(tops):
        out += " " + arc(edges[i] + r, cy, r, 180, 360, move=False)
    out += " L" + pt((12.4, 10.0))
    out += f" C{pt((12.4, 13.0))} {pt((10.6, 14.6))} {pt((8.0, 14.6))}"
    out += f" C{pt((6.2, 14.6))} {pt((5.0, 13.8))} {pt((4.0, 12.4))}"
    out += " L" + pt((1.5, 9.0))
    out += f" C{pt((0.9, 8.1))} {pt((2.2, 7.1))} {pt((2.9, 8.0))}"
    out += " Z"
    gaps = [line((edges[i + 1], max(tops[i], tops[i + 1])), (edges[i + 1], 8.4))
            for i in range(3)]
    return join(out, *gaps)


SLASH = line((2.0, 2.0), (14.0, 14.0))
icon("hand", hand())
icon("hand.slash", join(hand(), SLASH))  # hand.raised.slash

# lock.fill / lock.open
icon("lock", join(arc(8, 5.0, 2.6, 180, 360), line((5.4, 5.0), (5.4, 7.2)),
                  line((10.6, 5.0), (10.6, 7.2))),
     rrect(3.2, 7.0, 9.6, 7.6, 1.7))
icon("lock.open", join(
    line((10.6, 7.4), (10.6, 4.2)) + " " + arc(8, 4.2, 2.6, 360, 180, move=False)
    + " L" + pt((5.4, 5.4)),
    rrect(3.4, 7.4, 9.2, 7.0, 1.6)))


def head(tip, direction, length=3.0, spread=42):
    """A chevron arrowhead at tip, pointing along direction (degrees)."""
    back = direction + 180
    a, b = math.radians(back - spread), math.radians(back + spread)
    return line((tip[0] + length * math.cos(a), tip[1] + length * math.sin(a)), tip,
                (tip[0] + length * math.cos(b), tip[1] + length * math.sin(b)))


def reset():  # arrow.counterclockwise
    cx, cy, r, start = 8, 8.5, 5.7, -112
    a = math.radians(start)
    tip = (cx + r * math.cos(a), cy + r * math.sin(a))
    # Travelling against the clock, the arc leaves its end heading this way.
    return join(arc(cx, cy, r, start, 160), head(tip, start - 90 - 8, 3.1))


icon("reset", reset())

# arrow.up.left.and.arrow.down.right
icon("fullscreen", join(
    line((2.4, 2.4), (6.6, 6.6)), line((2.4, 6.0), (2.4, 2.4), (6.0, 2.4)),
    line((13.6, 13.6), (9.4, 9.4)), line((13.6, 10.0), (13.6, 13.6), (10.0, 13.6))))

# chevron.up
icon("chevron.up", line((3.2, 10.6), (8.0, 5.8), (12.8, 10.6)))


# ── output ───────────────────────────────────────────────────────────────────

ROOT = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", ".."))
NOTE = "Generated by assets/icon/toolbar_icons.py — edit the drawings there, not here."


def write_csharp():
    rows = "\n".join(
        f'        ["{name}"] = ("{stroke}", "{fill}"),' for name, (stroke, fill) in ICONS.items())
    text = f"""// {NOTE}

using System.Collections.Generic;

namespace Pob.Views;

// The toolbar's icons as path data, shared with the Linux shell: a {SIZE}-unit
// square each, one path to stroke and one to fill. Drawn by ToolIcon.
internal static class ToolbarIcons
{{
    public const double Size = {SIZE};
    public const double StrokeWidth = {STROKE};

    public static readonly Dictionary<string, (string Stroke, string Fill)> Paths = new()
    {{
{rows}
    }};
}}
"""
    path = os.path.join(ROOT, "win", "src", "Views", "ToolbarIcons.g.cs")
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)


def write_c():
    rows = "\n".join(
        f'    {{"{name}",\n     "{stroke}",\n     "{fill}"}},' for name, (stroke, fill) in ICONS.items())
    text = f"""// {NOTE}

#ifndef POB_TOOLBAR_ICONS_H
#define POB_TOOLBAR_ICONS_H

// The toolbar's icons as path data, shared with the Windows shell: a
// {SIZE}-unit square each, one path to stroke and one to fill (even-odd). The
// data is absolute M / L / C / Z only.
#define POB_TOOLBAR_ICON_UNITS {SIZE}.0
#define POB_TOOLBAR_ICON_STROKE {STROKE}

typedef struct {{
    const char *name;
    const char *stroke;
    const char *fill;
}} ToolbarIcon;

static const ToolbarIcon TOOLBAR_ICONS[] = {{
{rows}
    {{NULL, NULL, NULL}},
}};

#endif
"""
    with open(os.path.join(ROOT, "linux-x11", "src", "toolbar_icons.h"), "w") as f:
        f.write(text)


def flatten(data):
    """Path data → list of (points, closed) polylines, for the preview."""
    tokens = data.replace("M", " M ").replace("L", " L ").replace("C", " C ").replace("Z", " Z ").split()
    subs, cur, i = [], [], 0
    while i < len(tokens):
        t = tokens[i]
        if t == "M":
            if cur:
                subs.append((cur, False))
            cur = [(float(tokens[i + 1]), float(tokens[i + 2]))]
            i += 3
        elif t == "L":
            cur.append((float(tokens[i + 1]), float(tokens[i + 2])))
            i += 3
        elif t == "C":
            p0 = cur[-1]
            c = [float(v) for v in tokens[i + 1:i + 7]]
            for s in range(1, 13):
                u = s / 12
                w = (1 - u) ** 3, 3 * u * (1 - u) ** 2, 3 * u * u * (1 - u), u ** 3
                cur.append((w[0] * p0[0] + w[1] * c[0] + w[2] * c[2] + w[3] * c[4],
                            w[0] * p0[1] + w[1] * c[1] + w[2] * c[3] + w[3] * c[5]))
            i += 7
        else:  # Z
            subs.append((cur, True))
            cur = []
            i += 1
    if cur:
        subs.append((cur, False))
    return subs


def write_preview(path):
    from PIL import Image, ImageChops, ImageDraw, ImageFont

    def render(name, px, ss=8):
        stroke, fill = ICONS[name]
        k = px * ss / SIZE
        img = Image.new("L", (px * ss, px * ss), 0)
        for pts, _ in flatten(fill):  # even-odd: XOR each subpath in
            layer = Image.new("L", img.size, 0)
            ImageDraw.Draw(layer).polygon([(x * k, y * k) for x, y in pts], fill=255)
            img = ImageChops.difference(img, layer)
        d = ImageDraw.Draw(img)
        w = STROKE * k
        for pts, closed in flatten(stroke):
            pp = [(x * k, y * k) for x, y in pts] + ([(pts[0][0] * k, pts[0][1] * k)] if closed else [])
            d.line(pp, fill=255, width=round(w))
            for x, y in pp:
                d.ellipse((x - w / 2, y - w / 2, x + w / 2, y + w / 2), fill=255)
        return img.resize((px, px), Image.LANCZOS)

    names = list(ICONS)
    cell, big = 34, 96
    sheet = Image.new("RGB", (len(names) * big, big + 3 * cell + 20), (242, 242, 242))
    d = ImageDraw.Draw(sheet)
    font = ImageFont.load_default()
    for i, name in enumerate(names):
        ink = Image.new("RGB", (big, big), (64, 64, 64))
        sheet.paste(ink, (i * big, 0), render(name, big))
        for row, px in enumerate((14, 28, 14)):
            # Third row: the size it is shown at, blown up 2× to look at.
            m = render(name, px)
            if row == 2:
                m = m.resize((28, 28), Image.NEAREST)
            sheet.paste(Image.new("RGB", m.size, (64, 64, 64)),
                        (i * big + 8, big + row * cell + 4), m)
        d.text((i * big + 4, big + 3 * cell + 4), name, fill=(120, 120, 120), font=font)
    sheet.save(path)


if __name__ == "__main__":
    write_csharp()
    write_c()
    if "--preview" in sys.argv:
        write_preview(sys.argv[sys.argv.index("--preview") + 1])
    print(f"{len(ICONS)} icons written.")
