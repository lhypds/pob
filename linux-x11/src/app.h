// Shared application state and cross-module entry points for the Pob
// Linux/X11 shell. Mirrors the macOS shell (macos/Sources): a translucent
// always-on-top overlay window whose perception/operation primitives are
// driven by the Go core (pob-core) over line-delimited JSON-RPC on
// stdin/stdout.
#ifndef POB_APP_H
#define POB_APP_H

#include <gtk/gtk.h>

// Colors copied from the macOS shell (SwiftUI system palette) so both
// platforms render identically. The one exception is the content area's
// background: macOS and Windows wash theirs with Color.gray.opacity(0.2),
// X11 leaves its own clear (see content_view.c's on_draw).
#define POB_COLOR_BLUE_R (0.0 / 255.0) // SwiftUI Color.blue = systemBlue
#define POB_COLOR_BLUE_G (122.0 / 255.0)
#define POB_COLOR_BLUE_B (255.0 / 255.0)

#define POB_ACCENT_CSS "#007AFF"
#define POB_RED_CSS "#FF3B30" // SwiftUI Color.red = systemRed
// The titlebar's own palette: white with black text and buttons, fixed rather
// than taken from the desktop's GTK theme.
#define POB_BAR_BG_CSS "#FFFFFF"
#define POB_BAR_FG_CSS "#000000"
#define POB_BAR_BORDER_CSS "#B4B4B4"
#define POB_BAR_HOVER_CSS "#ECECEC"
#define POB_BAR_PRESSED_CSS "#D8D8D8"
#define POB_BAR_DISABLED_CSS "#A0A0A0"
#define POB_CLOSE_HOVER_CSS "#E81123" // the Windows shell's close hover

// Where the dot a hidden menu leaves behind sits, and how big it is — shared by
// the view that draws it (content_view.c) and the input shape that has to keep
// those pixels live (main.c). Its center is POB_MENU_DOT_INSET from the
// content's top-right corner; the box that takes the click is a good deal wider
// than the dot — it is small on purpose, and the window is dragged by it as
// well as pressed. Logical pixels.
#define POB_MENU_DOT_INSET 14
#define POB_MENU_DOT_DIAMETER 5
#define POB_MENU_DOT_HIT 20

typedef struct AppState {
    GtkApplication *app;
    GtkWindow *window;
    GtkWidget *headerbar;
    GtkWidget *content; // overlay drawing area (the "content view")

    GtkWidget *record_btn;
    GtkWidget *play_btn;
    GtkWidget *target_btn;
    GtkWidget *crop_btn;
    GtkWidget *clickthrough_btn;
    GtkWidget *lock_btn;

    gboolean is_targeting;
    gboolean is_cropping;
    gboolean is_click_through;
    gboolean is_locked;
    gboolean is_recording;
    gboolean is_executing;

    // Fullscreen: the window covers the whole screen with none of its own
    // chrome on it — no headerbar, no window buttons — and the dot in the
    // corner is the one thing left to press, which brings the window back.
    // Switched by the toolbar's Fullscreen button and the dot
    // (app_set_fullscreen), which write it to instance.json as `fullscreen` so
    // the next launch comes back as this one was left. --fullscreen first,
    // then instance.json, then settings.json's `fullscreen` for an instance
    // never switched.
    gboolean is_fullscreen;

    // "Hide Menu": the headerbar comes off the window — toolbar, title and
    // window buttons with it — and a small grey dot in the content's top-right
    // corner is the whole of Pob left on the screen. Like fullscreen it belongs
    // to the run rather than to the instance: nothing is written to
    // instance.json, so the next launch comes up with its toolbar rather than
    // with a dot nobody was told about.
    gboolean is_menu_hidden;
    // The headerbar the frame was wearing when the menu went away: what the
    // frame gives up on the way out and takes back on the way in.
    int hidden_bar_height;

    // The radius the desktop's theme rounds a window's corners by, in logical
    // pixels - read off the headerbar, which the theme rounds along the top.
    // The content area finishes the shape along the bottom with the same
    // number, so it is round where the theme is (Yaru) and square where the
    // theme is (PiXflat), or where it squares a window off itself: maximized,
    // tiled, or with no compositor to put transparent corners on.
    int corner_radius;
} AppState;

extern AppState g_state;

// main.c
// The content area in root device pixels — the box the screenshots are of and
// the clicks are aimed through. What carry_service.c measures a carried window
// against, and what launch_service.c fits a launched one to.
gboolean app_content_rect(GdkRectangle *out);
void app_update_click_through(void);
void app_update_window_lock(void);
void app_set_executing(gboolean executing);  // called from core_bridge (main thread)
// Where this instance answers on the network, or NULL/"" while the server is
// off — what the instance badge hands out. Also from core_bridge.
void app_set_server_url(const char *url);
// Where the live video stream answers (…/live.ts, for VLC), or NULL while it is
// off — what the Stream button lights up for and copies. Also from core_bridge.
void app_set_stream_url(const char *url);
// Where the frame comes from and the clicks go — "local", "pob" or "hardware" —
// and what the remote is in a few words: what the IO button is tinted by and
// says. Also from core_bridge.
void app_set_io_state(const char *mode, const char *label);
void app_set_targeting(gboolean targeting);  // also syncs toolbar + click-through
void app_set_cropping(gboolean cropping);
// Takes the headerbar off the window and puts it back — the "Hide Menu" button
// and the dot it leaves behind (content_view.c) are the two ways in.
void app_set_menu_hidden(gboolean hidden);
// Takes the window to the whole screen and back — the toolbar's Fullscreen
// button one way, the dot (content_view.c) the other.
void app_set_fullscreen(gboolean on);
// Whether the corner dot is on screen: a hidden menu or fullscreen, and
// pressing it undoes whichever of the two it is.
gboolean app_menu_dot_shown(void);
// The lock, click-through and recording as the `pob` CLI asks for them, over
// core_bridge's ui.lock / ui.clickThrough / ui.record. Each does what pressing
// the toolbar button does — icon, tooltip and instance.json included — so a
// window set from a terminal is in every way a window set by hand.
void app_set_locked(gboolean locked);
void app_set_click_through(gboolean on);
void app_set_recording(gboolean recording);
// Whatever the core has to say for itself, with an OK — the settings a macro's
// IF needs and hasn't got, say. Both strings come from the core.
void app_show_alert_dialog(const char *title, const char *message);
const char *app_version(void);

#endif
