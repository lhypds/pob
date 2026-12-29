#include "content_view.h"
#include "app.h"

#include <math.h>
#include <string.h>

// ── view state ──────────────────────────────────────────────────────────────

static GtkWidget *view = NULL;

// Targeting: last pointer position in widget (logical) coordinates.
static gboolean has_mouse_pos = FALSE;
static double mouse_x = 0, mouse_y = 0;

// Cropping drag, widget coordinates.
static gboolean crop_dragging = FALSE;
static gboolean has_crop_rect = FALSE;
static double crop_start_x = 0, crop_start_y = 0;
static double crop_cur_x = 0, crop_cur_y = 0;

// Virtual cursor animation (screenshot/device pixels).
static double anim_x = 20, anim_y = 20;
static double anim_from_x = 20, anim_from_y = 20;
static double anim_to_x = 20, anim_to_y = 20;
static gint64 anim_start_us = 0;
static gboolean animating = FALSE;

// Screenshot flash.
static double flash_opacity = 0;
static gint64 flash_start_us = 0;
static gboolean flashing = FALSE;

static guint tick_id = 0;

#define ANIM_DURATION_US (100 * 1000)  // matches .easeOut(duration: 0.1)
#define FLASH_DURATION_US (400 * 1000) // matches .easeOut(duration: 0.4)

// ── animation plumbing ──────────────────────────────────────────────────────

static gboolean on_tick(GtkWidget *widget, GdkFrameClock *clock, gpointer data) {
    (void)clock;
    (void)data;
    gint64 now = g_get_monotonic_time();
    gboolean active = FALSE;

    if (animating) {
        double t = (double)(now - anim_start_us) / ANIM_DURATION_US;
        if (t >= 1.0) {
            anim_x = anim_to_x;
            anim_y = anim_to_y;
            animating = FALSE;
        } else {
            double e = 1.0 - pow(1.0 - t, 3); // ease-out cubic
            anim_x = anim_from_x + (anim_to_x - anim_from_x) * e;
            anim_y = anim_from_y + (anim_to_y - anim_from_y) * e;
            active = TRUE;
        }
    }

    if (flashing) {
        double t = (double)(now - flash_start_us) / FLASH_DURATION_US;
        if (t >= 1.0) {
            flash_opacity = 0;
            flashing = FALSE;
        } else {
            double e = 1.0 - pow(1.0 - t, 3);
            flash_opacity = 0.5 * (1.0 - e);
            active = TRUE;
        }
    }

    gtk_widget_queue_draw(widget);
    if (!active) {
        tick_id = 0;
        return G_SOURCE_REMOVE;
    }
    return G_SOURCE_CONTINUE;
}

static void ensure_tick(void) {
    if (!tick_id && view)
        tick_id = gtk_widget_add_tick_callback(view, on_tick, NULL, NULL);
}

void content_view_cursor_target_changed(double x, double y) {
    anim_from_x = anim_x;
    anim_from_y = anim_y;
    anim_to_x = x;
    anim_to_y = y;
    anim_start_us = g_get_monotonic_time();
    animating = TRUE;
    ensure_tick();
}

void content_view_reset_anim(void) {
    anim_x = anim_from_x = anim_to_x = 20;
    anim_y = anim_from_y = anim_to_y = 20;
    animating = FALSE;
    if (view) gtk_widget_queue_draw(view);
}

// ── capture mode ────────────────────────────────────────────────────────────
//
// On while the window is off the screen for a capture (screenshot_service.c
// takes it to opacity 0, which is what also takes its compositor shadow with
// it). Nothing here would be visible then anyway — but with no compositor
// running, opacity 0 does nothing at all, and drawing nothing is the only
// thing standing between the gray tint and the shot.
static gboolean capture_hidden = FALSE;

// A flash asked for while hidden, waiting for something to show it on.
static gboolean flash_pending = FALSE;
static gint64 flash_pending_us = 0;

// Past this, the shutter has nothing left to confirm — a stream can hold the
// view hidden far longer than anyone would connect a flash to a screenshot.
#define FLASH_DEFER_MAX_US (2 * G_USEC_PER_SEC)

void content_view_flash(void) {
    if (capture_hidden) {
        flash_pending = TRUE;
        flash_pending_us = g_get_monotonic_time();
        return;
    }
    flash_opacity = 0.5;
    flash_start_us = g_get_monotonic_time();
    flashing = TRUE;
    ensure_tick();
}

void content_view_set_capture_hidden(gboolean hidden) {
    if (capture_hidden == hidden) return;
    capture_hidden = hidden;

    if (!hidden && flash_pending) {
        flash_pending = FALSE;
        if (g_get_monotonic_time() - flash_pending_us < FLASH_DEFER_MAX_US)
            content_view_flash();
    }
    if (view) gtk_widget_queue_draw(view);
}

// ── transient toast message ─────────────────────────────────────────────────

static gchar *toast_text = NULL;
static guint toast_timeout = 0;

static gboolean toast_expired(gpointer data) {
    (void)data;
    toast_timeout = 0;
    g_clear_pointer(&toast_text, g_free);
    if (view) gtk_widget_queue_draw(view);
    return G_SOURCE_REMOVE;
}

void content_view_show_message(const char *text) {
    g_clear_pointer(&toast_text, g_free);
    toast_text = g_strdup(text);
    if (toast_timeout) g_source_remove(toast_timeout);
    toast_timeout = g_timeout_add(2000, toast_expired, NULL);
    if (view) gtk_widget_queue_draw(view);
}

// ── drawing helpers ─────────────────────────────────────────────────────────

static void rounded_rect(cairo_t *cr, double x, double y, double w, double h, double r) {
    cairo_new_sub_path(cr);
    cairo_arc(cr, x + w - r, y + r, r, -G_PI / 2, 0);
    cairo_arc(cr, x + w - r, y + h - r, r, 0, G_PI / 2);
    cairo_arc(cr, x + r, y + h - r, r, G_PI / 2, G_PI);
    cairo_arc(cr, x + r, y + r, r, G_PI, 3 * G_PI / 2);
    cairo_close_path(cr);
}

// Black 75% pill with white 11 px monospaced text, centered at (cx, cy) —
// the same style as the macOS coordinate labels.
static void draw_label(cairo_t *cr, double cx, double cy, const char *text) {
    cairo_save(cr);
    cairo_select_font_face(cr, "monospace", CAIRO_FONT_SLANT_NORMAL,
                           CAIRO_FONT_WEIGHT_BOLD);
    cairo_set_font_size(cr, 11);

    cairo_text_extents_t ext;
    cairo_text_extents(cr, text, &ext);
    double pad_h = 6, pad_v = 3;
    double w = ext.width + pad_h * 2;
    double h = 11 + pad_v * 2;
    double x = cx - w / 2, y = cy - h / 2;

    cairo_set_source_rgba(cr, 0, 0, 0, 0.75);
    rounded_rect(cr, x, y, w, h, 4);
    cairo_fill(cr);

    cairo_set_source_rgb(cr, 1, 1, 1);
    cairo_move_to(cr, x + pad_h - ext.x_bearing, cy + 11.0 / 2 - 2);
    cairo_show_text(cr, text);
    cairo_restore(cr);
}

static int widget_scale(void) {
    return view ? gtk_widget_get_scale_factor(view) : 1;
}

// System arrow cursor for the overlay; shares the fallback shape with the
// screenshot compositor but at natural (logical) size.
static cairo_surface_t *overlay_cursor(double *hot_x, double *hot_y,
                                       double *w, double *h) {
    static cairo_surface_t *cached = NULL;
    static double chx = 0, chy = 0, cw = 0, chh = 0;
    if (!cached) {
        GdkCursor *cursor =
            gdk_cursor_new_from_name(gdk_display_get_default(), "default");
        if (cursor) {
            double hx = 0, hy = 0;
            cairo_surface_t *surf = gdk_cursor_get_surface(cursor, &hx, &hy);
            if (surf && cairo_surface_get_type(surf) == CAIRO_SURFACE_TYPE_IMAGE) {
                cached = surf;
                chx = hx;
                chy = hy;
                cw = cairo_image_surface_get_width(surf);
                chh = cairo_image_surface_get_height(surf);
            } else if (surf) {
                cairo_surface_destroy(surf);
            }
            g_object_unref(cursor);
        }
    }
    if (!cached) {
        cached = cairo_image_surface_create(CAIRO_FORMAT_ARGB32, 24, 36);
        cairo_t *cr = cairo_create(cached);
        cairo_move_to(cr, 0, 0);
        cairo_line_to(cr, 0, 26);
        cairo_line_to(cr, 6, 20);
        cairo_line_to(cr, 10, 30);
        cairo_line_to(cr, 14, 28);
        cairo_line_to(cr, 10, 19);
        cairo_line_to(cr, 18, 18);
        cairo_close_path(cr);
        cairo_set_source_rgb(cr, 0, 0, 0);
        cairo_fill_preserve(cr);
        cairo_set_source_rgb(cr, 1, 1, 1);
        cairo_set_line_width(cr, 1.5);
        cairo_stroke(cr);
        cairo_destroy(cr);
        chx = 0;
        chy = 0;
        cw = 24;
        chh = 36;
    }
    *hot_x = chx;
    *hot_y = chy;
    *w = cw;
    *h = chh;
    return cached;
}

// ── draw ────────────────────────────────────────────────────────────────────

static gboolean on_draw(GtkWidget *widget, cairo_t *cr, gpointer data) {
    (void)data;
    GtkAllocation alloc;
    gtk_widget_get_allocation(widget, &alloc);
    double W = alloc.width, H = alloc.height;
    int scale = widget_scale();

    // A capture is reading these pixels: the cursor, the overlays and the
    // toast below this point would all land in it. Clear to nothing and stop,
    // with OPERATOR_SOURCE so the theme's own background goes too.
    if (capture_hidden) {
        cairo_save(cr);
        cairo_set_operator(cr, CAIRO_OPERATOR_SOURCE);
        cairo_set_source_rgba(cr, 0, 0, 0, 0);
        cairo_paint(cr);
        cairo_restore(cr);
        return FALSE;
    }

    // Nothing at all: the content area is a hole in the window, and what
    // shows through it is the app being driven, untinted. macOS and Windows
    // wash theirs with Color.gray.opacity(0.2); X11 does not, because the
    // wash is not the only thing that lands on those pixels — a compositor
    // drop shadow sits behind the window and shows through anything less than
    // opaque, and a faint gray on top of that reads as a dirty window rather
    // than as Pob's own tint (see disable_compositor_shadow in main.c).
    //
    // Still painted rather than skipped, and with OPERATOR_SOURCE: some
    // themes (e.g. PiXflat) fill the window with an opaque background-image
    // that CSS overrides miss, and clearing to zero alpha is what takes it
    // off. Skipping the paint would leave the theme's background, which is
    // the opposite of transparent.
    cairo_save(cr);
    cairo_set_operator(cr, CAIRO_OPERATOR_SOURCE);
    cairo_set_source_rgba(cr, 0, 0, 0, 0);
    cairo_paint(cr);
    cairo_restore(cr);

    // Everything drawn from here on stays inside the window's shape: the
    // bottom corners are rounded by what the theme rounds the headerbar's top
    // ones by, or the screenshot flash and the crop wash would square off a
    // window the theme made round. The clip starts one radius above the top
    // edge - the headerbar is glued on there, and a notch would show. Not in
    // fullscreen: a display has no corners of its own to round.
    double radius = g_state.is_fullscreen ? 0 : g_state.corner_radius;
    radius = MIN(radius, MIN(W, H) / 2);
    cairo_save(cr);
    if (radius > 0) {
        rounded_rect(cr, 0, -radius, W, H + radius, radius);
        cairo_clip(cr);
    }

    // Self-diagnosis: transparency needs a compositor AND a 32-bit ARGB
    // visual. Draw what is missing as top-centered black pills with white
    // text — the same message style as the macOS shell.
    {
        const char *hints[2];
        int n = 0;
        if (!gdk_screen_is_composited(gtk_widget_get_screen(widget)))
            hints[n++] = "No compositor \xE2\x80\x94 transparency unavailable "
                         "(run: xcompmgr, or: picom --backend xrender -b)";
        GdkWindow *gdkwin = gtk_widget_get_window(widget);
        if (gdkwin && gdk_visual_get_depth(gdk_window_get_visual(gdkwin)) != 32)
            hints[n++] = "No ARGB visual \xE2\x80\x94 the window has no alpha channel";
        for (int i = 0; i < n; i++)
            draw_label(cr, W / 2, 20 + i * 24, hints[i]);
    }

    // Transient action feedback, along the bottom edge.
    if (toast_text)
        draw_label(cr, W / 2, H - 20, toast_text);

    // Crop selection rectangle + size label.
    if (g_state.is_cropping && has_crop_rect) {
        double min_x = MIN(crop_start_x, crop_cur_x);
        double min_y = MIN(crop_start_y, crop_cur_y);
        double w = fabs(crop_cur_x - crop_start_x);
        double h = fabs(crop_cur_y - crop_start_y);

        cairo_set_source_rgba(cr, POB_COLOR_BLUE_R, POB_COLOR_BLUE_G,
                              POB_COLOR_BLUE_B, 0.08);
        cairo_rectangle(cr, min_x, min_y, w, h);
        cairo_fill(cr);

        cairo_set_source_rgb(cr, POB_COLOR_BLUE_R, POB_COLOR_BLUE_G,
                             POB_COLOR_BLUE_B);
        cairo_set_line_width(cr, 1);
        cairo_rectangle(cr, min_x + 0.5, min_y + 0.5, w, h);
        cairo_stroke(cr);

        gchar *text = g_strdup_printf(
            "(%d, %d) %d\xC3\x97%d", (int)(min_x * scale), (int)(min_y * scale),
            (int)(w * scale), (int)(h * scale));

        // Same clamping as the macOS view: prefer below the box, then above.
        double label_w = 180, label_h = 22, margin = 6;
        double cx = CLAMP(min_x + w / 2, label_w / 2 + margin,
                          W - label_w / 2 - margin);
        double below_y = min_y + h + 2 + label_h / 2;
        double above_y = min_y - 2 - label_h / 2;
        double min_allowed = margin + label_h / 2;
        double max_allowed = H - margin - label_h / 2;
        double cy;
        if (below_y <= max_allowed) cy = below_y;
        else if (above_y >= min_allowed) cy = above_y;
        else cy = CLAMP(below_y, min_allowed, max_allowed);

        draw_label(cr, cx, cy, text);
        g_free(text);
    }

    // Targeting coordinate label following the pointer.
    if (g_state.is_targeting && has_mouse_pos) {
        gchar *text = g_strdup_printf("(%d, %d)", (int)(mouse_x * scale),
                                      (int)(mouse_y * scale));
        double est_w = 100, margin = 6;
        double raw_x = mouse_x + 55;
        double cx = MAX(est_w / 2 + margin, MIN(raw_x, W - est_w / 2 - margin));
        double cy = MAX(14, mouse_y - 14);
        draw_label(cr, cx, cy, text);
        g_free(text);
    }

    // Virtual cursor overlay. On screen from launch, parked at its home
    // corner: it is what every screenshot shows and what all the clicks are
    // aimed with, so where it sits is worth seeing before anything starts
    // driving it.
    {
        double hx, hy, cw, ch;
        cairo_surface_t *surf = overlay_cursor(&hx, &hy, &cw, &ch);
        if (surf) {
            double vx = anim_x / scale, vy = anim_y / scale;
            cairo_save(cr);
            cairo_set_source_surface(cr, surf, vx - hx, vy - hy);
            cairo_paint(cr);
            cairo_restore(cr);
        }
    }

    // What a hidden menu or fullscreen leaves on screen: a small grey dot in
    // the top-right corner, and the only way back to the toolbar. Solid
    // #8E8EA0, with a faint white ring so it can be found over a dark window.
    // The macOS shell leaves the ring off — its windows have a shadow.
    if (app_menu_dot_shown()) {
        double cx = W - POB_MENU_DOT_INSET, cy = POB_MENU_DOT_INSET;
        double r = POB_MENU_DOT_DIAMETER / 2.0;
        cairo_set_source_rgb(cr, 0x8E / 255.0, 0x8E / 255.0, 0xA0 / 255.0);
        cairo_arc(cr, cx, cy, r, 0, 2 * G_PI);
        cairo_fill(cr);
        cairo_set_source_rgba(cr, 1, 1, 1, 0.5);
        cairo_set_line_width(cr, 1);
        cairo_arc(cr, cx, cy, r - 0.5, 0, 2 * G_PI);
        cairo_stroke(cr);
    }

    // Screenshot flash.
    if (flash_opacity > 0) {
        cairo_set_source_rgba(cr, 1, 1, 1, flash_opacity);
        cairo_paint(cr);
    }
    cairo_restore(cr);
    return FALSE;
}

// ── the dot a hidden menu leaves behind ─────────────────────────────────────
//
// It is the only way back to the toolbar, and — since the headerbar that used
// to be dragged is part of what went away — the only way to move the window. A
// press that goes nowhere shows the menu; a press that travels takes the window
// with it, exactly as dragging the headerbar did, so a locked frame carries the
// windows below along with it (carry_service.c watches the frame, and a drag is
// a move with a button on it).

// Where the pointer and the frame stood when the dot was pressed, and whether
// that press has since become a drag.
static gboolean dot_pressed = FALSE;
static gboolean dot_dragging = FALSE;
static gboolean dot_hovered = FALSE;
static double dot_start_root_x, dot_start_root_y;
static int dot_start_win_x, dot_start_win_y;

// How far the pointer travels before a press counts as a drag rather than a
// click. A dot this small is pressed with a hand that is never perfectly still,
// and a menu that refused to come back because the pointer moved a pixel would
// be a menu with no way back at all.
#define DOT_DRAG_THRESHOLD 3.0

// Whether a click at (x, y), in the content's own logical pixels, landed on the
// dot a hidden menu left behind.
static gboolean on_menu_dot(GtkWidget *widget, double x, double y) {
    if (!app_menu_dot_shown()) return FALSE;
    GtkAllocation alloc;
    gtk_widget_get_allocation(widget, &alloc);
    double dx = x - (alloc.width - POB_MENU_DOT_INSET);
    double dy = y - POB_MENU_DOT_INSET;
    return fabs(dx) <= POB_MENU_DOT_HIT / 2.0 && fabs(dy) <= POB_MENU_DOT_HIT / 2.0;
}

// ── input ───────────────────────────────────────────────────────────────────

static void copy_to_clipboard(const char *text) {
    GtkClipboard *cb = gtk_clipboard_get(GDK_SELECTION_CLIPBOARD);
    gtk_clipboard_set_text(cb, text, -1);
    gtk_clipboard_store(cb);
}

static gboolean on_button_press(GtkWidget *widget, GdkEventButton *ev, gpointer data) {
    (void)data;
    if (ev->button != 1) return FALSE;

    // The dot goes first: with the menu hidden it is the only button Pob has
    // left, so nothing else on the content area may take its press — a mode
    // left running from before the menu went away included. What the press
    // turns out to mean is settled on release: a menu, or a move.
    if (on_menu_dot(widget, ev->x, ev->y)) {
        dot_pressed = TRUE;
        dot_dragging = FALSE;
        // Root coordinates on both sides, so the arithmetic is not measured
        // against a widget that is travelling with the window.
        dot_start_root_x = ev->x_root;
        dot_start_root_y = ev->y_root;
        gtk_window_get_position(g_state.window, &dot_start_win_x, &dot_start_win_y);
        return TRUE;
    }

    if (g_state.is_targeting) {
        int scale = widget_scale();
        gchar *text = g_strdup_printf("%d, %d", (int)(ev->x * scale),
                                      (int)(ev->y * scale));
        copy_to_clipboard(text);
        gchar *msg = g_strdup_printf("Copied %s", text);
        content_view_show_message(msg);
        g_free(msg);
        g_free(text);
        has_mouse_pos = FALSE;
        app_set_targeting(FALSE);
        return TRUE;
    }

    if (g_state.is_cropping) {
        crop_dragging = TRUE;
        has_crop_rect = FALSE;
        crop_start_x = crop_cur_x = ev->x;
        crop_start_y = crop_cur_y = ev->y;
        return TRUE;
    }

    // Plain click: bring the overlay window forward (macOS onTapGesture).
    gtk_window_present(g_state.window);
    return FALSE;
}

static gboolean on_motion(GtkWidget *widget, GdkEventMotion *ev, gpointer data) {
    (void)data;

    // Moving the window by the dot. The frame is moved by the pointer's own
    // delta rather than by each step's, so a drag the window manager rounds
    // does not walk the frame away from the pointer a fraction at a time.
    if (dot_pressed) {
        // Fullscreen is held to the screen, so its dot is a button and no more.
        if (g_state.is_fullscreen) return TRUE;
        double dx = ev->x_root - dot_start_root_x;
        double dy = ev->y_root - dot_start_root_y;
        if (!dot_dragging &&
            fabs(dx) < DOT_DRAG_THRESHOLD && fabs(dy) < DOT_DRAG_THRESHOLD)
            return TRUE;
        dot_dragging = TRUE;
        gtk_window_move(g_state.window, dot_start_win_x + (int)dx,
                        dot_start_win_y + (int)dy);
        return TRUE;
    }

    // Over the dot: the hand says there is something there to press, on a
    // window whose every other pixel is a hole.
    if (app_menu_dot_shown() && !g_state.is_cropping) {
        gboolean over = on_menu_dot(widget, ev->x, ev->y);
        if (over != dot_hovered) {
            dot_hovered = over;
            GdkWindow *win = gtk_widget_get_window(widget);
            if (win) {
                GdkCursor *hand =
                    over ? gdk_cursor_new_from_name(gdk_display_get_default(), "pointer")
                         : NULL;
                gdk_window_set_cursor(win, hand);
                if (hand) g_object_unref(hand);
            }
        }
    }

    if (g_state.is_targeting) {
        has_mouse_pos = TRUE;
        mouse_x = ev->x;
        mouse_y = ev->y;
        gtk_widget_queue_draw(widget);
    } else if (g_state.is_cropping && crop_dragging) {
        has_crop_rect = TRUE;
        crop_cur_x = ev->x;
        crop_cur_y = ev->y;
        gtk_widget_queue_draw(widget);
    }
    return FALSE;
}

static gboolean on_button_release(GtkWidget *widget, GdkEventButton *ev, gpointer data) {
    (void)widget;
    (void)data;

    // What the press on the dot turned out to mean: a window moved, or a menu
    // asked for.
    if (dot_pressed && ev->button == 1) {
        gboolean was_drag = dot_dragging;
        dot_pressed = FALSE;
        dot_dragging = FALSE;
        if (was_drag) return TRUE;
        if (g_state.is_fullscreen) app_set_fullscreen(FALSE);
        else app_set_menu_hidden(FALSE);
        return TRUE;
    }

    if (ev->button != 1 || !g_state.is_cropping || !crop_dragging) return FALSE;
    crop_dragging = FALSE;

    double min_x = MIN(crop_start_x, ev->x);
    double min_y = MIN(crop_start_y, ev->y);
    double w = fabs(ev->x - crop_start_x);
    double h = fabs(ev->y - crop_start_y);
    has_crop_rect = FALSE;

    if (w > 2 && h > 2) {
        int scale = widget_scale();
        gchar *text = g_strdup_printf(
            "%d, %d, %d, %d", (int)(min_x * scale), (int)(min_y * scale),
            (int)(w * scale), (int)(h * scale));
        copy_to_clipboard(text);
        gchar *msg = g_strdup_printf("Copied %s", text);
        content_view_show_message(msg);
        g_free(msg);
        g_free(text);
        app_set_cropping(FALSE);
    } else {
        gtk_widget_queue_draw(widget);
    }
    return TRUE;
}

static gboolean on_leave(GtkWidget *widget, GdkEventCrossing *ev, gpointer data) {
    (void)ev;
    (void)data;
    // The cursor is somebody else's again. Put it back with the flag, so the
    // two never disagree: a hand left set here is a hand the next entry — over
    // the content rather than over the dot — would have no reason to clear.
    if (dot_hovered) {
        dot_hovered = FALSE;
        GdkWindow *win = gtk_widget_get_window(widget);
        if (win && !g_state.is_cropping) gdk_window_set_cursor(win, NULL);
    }
    if (g_state.is_targeting) {
        has_mouse_pos = FALSE;
        gtk_widget_queue_draw(widget);
    }
    return FALSE;
}

void content_view_update_cursor_style(void) {
    if (!view) return;
    GdkWindow *win = gtk_widget_get_window(view);
    if (!win) return;
    if (g_state.is_cropping) {
        GdkCursor *crosshair =
            gdk_cursor_new_from_name(gdk_display_get_default(), "crosshair");
        gdk_window_set_cursor(win, crosshair);
        if (crosshair) g_object_unref(crosshair);
    } else {
        gdk_window_set_cursor(win, NULL);
    }
    has_mouse_pos = FALSE;
    has_crop_rect = FALSE;
    crop_dragging = FALSE;
    dot_hovered = FALSE;
    dot_pressed = FALSE;
    dot_dragging = FALSE;
    gtk_widget_queue_draw(view);
}

// ── construction ────────────────────────────────────────────────────────────

GtkWidget *content_view_new(void) {
    view = gtk_drawing_area_new();
    gtk_widget_set_size_request(view, 400, 300); // macOS: minWidth/minHeight
    gtk_widget_add_events(view, GDK_BUTTON_PRESS_MASK | GDK_BUTTON_RELEASE_MASK |
                                    GDK_POINTER_MOTION_MASK |
                                    GDK_LEAVE_NOTIFY_MASK);
    g_signal_connect(view, "draw", G_CALLBACK(on_draw), NULL);
    g_signal_connect(view, "button-press-event", G_CALLBACK(on_button_press), NULL);
    g_signal_connect(view, "motion-notify-event", G_CALLBACK(on_motion), NULL);
    g_signal_connect(view, "button-release-event", G_CALLBACK(on_button_release), NULL);
    g_signal_connect(view, "leave-notify-event", G_CALLBACK(on_leave), NULL);
    return view;
}
