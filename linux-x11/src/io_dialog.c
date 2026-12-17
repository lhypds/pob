#include "io_dialog.h"

#include <math.h>
#include <stdlib.h>
#include <string.h>

#include <json-glib/json-glib.h>

#include "app.h"
#include "core_bridge.h"

#define PICTURE_W 300
#define PICTURE_H 188
#define HANDLE_R 9.0
#define REFRESH_MS 500

typedef struct {
    GtkWidget *dialog;
    GtkWidget *state_label;
    GtkWidget *mode_btn[3];
    GtkWidget *hint;
    GtkWidget *pob_box, *hw_box, *cal_box;

    GtkWidget *pob_url, *probe_btn;

    GtkWidget *kind_btn[2];
    GtkWidget *device_row, *device_combo, *refresh_btn;
    GtkWidget *camera_row, *size, *fps; // the entries of the two combos below
    GtkWidget *size_combo, *fps_combo;
    // What the camera captures at, as the core read it, and which camera that
    // is of; a request out for it.
    JsonArray *formats;
    gchar *formats_device;
    gboolean listing_formats;
    GtkWidget *url_row, *in_url;
    GtkWidget *screen_w, *screen_h;
    GtkWidget *out_combo, *out_url, *scan_btn;
    GtkWidget *mouse_btn[3], *mouse_hint;

    GtkWidget *cal_status;
    GtkWidget *raw_area, *out_area, *out_caption;
    GtkWidget *detect_btn;
    GtkWidget *k1, *k2;
    GtkWidget *nudge_btn[4], *nudge_label;

    GtkWidget *note;

    // The config as the core last gave it, edited in place on Apply so what
    // the form does not show goes back as it came.
    JsonObject *config;
    // The ids behind the camera combo's rows, in order; row 0 is "" — the
    // first camera.
    GPtrArray *device_ids;
    GPtrArray *found_ids, *found_labels;

    int mode;        // index into MODES: what the form has picked
    int kind;        // index into KINDS
    int mouse;       // index into MICE
    gchar *applied;  // the mode on the machine, which is what the straightened picture is of
    // What the camera's picture is of — the camera picked in the form, or
    // the running source — and what the request in flight asked for.
    gchar *pick_key, *raw_asked;
    double corners[4][2];

    GdkPixbuf *raw, *out;
    gchar *raw_empty, *out_empty;
    int dragging;
    // The corner the arrows nudge, or -1: the one last clicked or dragged.
    int selected;
    // Where the press was from the corner it took, so a click on a handle
    // selects it without moving it.
    double grab_x, grab_y;
    // The camera picture's own size, which a nudge's one pixel is of.
    int raw_w, raw_h;
    // An arrow held down repeats; a nudge applies once the arrows rest.
    guint repeat_timer, nudge_timer;
    int repeat_dir;
    // The config as it was when the dialog opened or Apply was last pressed,
    // for Close to put back, and whether the dialog has applied anything on
    // its own since — a corner dropped or nudged, a lens slider let go.
    gchar *kept;
    gboolean unkept;
    gboolean loaded, raw_busy, out_busy;
    // Whether the cameras have been asked for, which happens by itself once in
    // the life of the dialog; after that it is the Refresh button's.
    gboolean listed;
    guint timer;
    guint gen;
} IODialog;

static IODialog *D = NULL;
// Every dialog has its own number, handed to the core's answers as their user
// data: an answer that arrives after its dialog has gone, or for the one
// before this, finds a number that is not the current one and is dropped.
static guint generation = 0;

static const char *const MODES[3] = {"local", "pob", "hardware"};
static const char *const MODE_LABELS[3] = {"Local", "Pob", "Hardware"};
static const char *const MODE_HINTS[3] = {
    "The window: the frame is what the window stands over, and the clicks are this machine's. The default.",
    "Another Pob's view and control, by its address. The frame is read from it, and every click and key is sent to it.",
    "A camera pointed at a screen and a pico-hid board plugged into the machine behind it. The camera's picture is straightened into that screen's own pixels.",
};
static const char *const KINDS[2] = {"webcam", "url"};
static const char *const KIND_LABELS[2] = {"Webcam", "Image URL"};
static const char *const MICE[3] = {"absolute", "relative", "follow"};
static const char *const MOUSE_LABELS[3] = {"Absolute", "Relative", "Follow"};
static const char *const MOUSE_HINTS[3] = {
    "The board puts the pointer at the point it is sent. It needs MOUSE_ABSOLUTE=1, and the Screen above as SCREEN_WIDTH and SCREEN_HEIGHT, in its settings.toml.",
    "The board moves the pointer by so much, as any USB mouse does: nothing to set on the board. Turn pointer acceleration off on the machine behind it, so a move lands where it is meant to.",
    "The pointer follows your own mouse over the picture, with yours hidden there. Only the macOS window shows the picture so far; here it positions as Absolute does, and the board needs the same settings.toml.",
};
static const double DEFAULT_CORNERS[4][2] = {{0.1, 0.1}, {0.9, 0.1}, {0.9, 0.9}, {0.1, 0.9}};
static const char *const CORNER_LABELS[4] = {"TL", "TR", "BR", "BL"};

static gboolean alive(gpointer data) {
    return D != NULL && D->gen == GPOINTER_TO_UINT(data);
}

static gboolean applied_is(const char *mode) {
    return D->applied != NULL && g_str_equal(D->applied, mode);
}

#define NO_RAW "Apply to see the camera."

static void pick_changed(void);
static void update_nudge(void);

// Whether the form has a camera picked — which the core opens for the picture
// without it being applied.
static gboolean previewing(void) {
    return D->mode == 2 && D->kind == 0;
}

// Whether there is a camera's picture to ask for: the picked camera's, or the
// running source's.
static gboolean has_raw(void) {
    return previewing() || applied_is("hardware");
}

// ── small helpers ───────────────────────────────────────────────────────────

static void say(const char *text, gboolean bad) {
    gtk_label_set_text(GTK_LABEL(D->note), text ? text : "");
    GtkStyleContext *ctx = gtk_widget_get_style_context(D->note);
    if (bad)
        gtk_style_context_add_class(ctx, "pob-recording");
    else
        gtk_style_context_remove_class(ctx, "pob-recording");
}

static gchar *entry_text(GtkWidget *entry) {
    return g_strstrip(g_strdup(gtk_entry_get_text(GTK_ENTRY(entry))));
}

static JsonObject *child_object(JsonObject *obj, const char *name) {
    if (!json_object_has_member(obj, name) ||
        !JSON_NODE_HOLDS_OBJECT(json_object_get_member(obj, name)))
        json_object_set_object_member(obj, name, json_object_new());
    return json_object_get_object_member(obj, name);
}

static const char *str_member(JsonObject *obj, const char *name, const char *fallback) {
    if (!obj || !json_object_has_member(obj, name)) return fallback;
    JsonNode *node = json_object_get_member(obj, name);
    if (!JSON_NODE_HOLDS_VALUE(node) || json_node_get_value_type(node) != G_TYPE_STRING) return fallback;
    return json_node_get_string(node);
}

static double num_member(JsonObject *obj, const char *name, double fallback) {
    if (!obj || !json_object_has_member(obj, name)) return fallback;
    JsonNode *node = json_object_get_member(obj, name);
    if (!JSON_NODE_HOLDS_VALUE(node)) return fallback;
    GType type = json_node_get_value_type(node);
    if (type != G_TYPE_INT64 && type != G_TYPE_DOUBLE) return fallback;
    return json_node_get_double(node);
}

static JsonObject *obj_member(JsonObject *obj, const char *name) {
    if (!obj || !json_object_has_member(obj, name)) return NULL;
    JsonNode *node = json_object_get_member(obj, name);
    return JSON_NODE_HOLDS_OBJECT(node) ? json_node_get_object(node) : NULL;
}

static JsonArray *arr_member(JsonObject *obj, const char *name) {
    if (!obj || !json_object_has_member(obj, name)) return NULL;
    JsonNode *node = json_object_get_member(obj, name);
    return JSON_NODE_HOLDS_ARRAY(node) ? json_node_get_array(node) : NULL;
}

static void set_entry_number(GtkWidget *entry, double value) {
    gchar buf[G_ASCII_DTOSTR_BUF_SIZE];
    if (value == floor(value))
        g_snprintf(buf, sizeof buf, "%d", (int)value);
    else
        g_ascii_formatd(buf, sizeof buf, "%g", value);
    gtk_entry_set_text(GTK_ENTRY(entry), buf);
}

static void clear_pixbuf(GdkPixbuf **slot) {
    if (*slot) g_object_unref(*slot);
    *slot = NULL;
}

static void set_text(gchar **slot, const char *text) {
    g_free(*slot);
    *slot = g_strdup(text ? text : "");
}

// The dialog is as big as what it is showing needs and no bigger: asking for
// 1×1 has GTK settle on the natural size of whatever is visible now.
static void fit_dialog(void) {
    gtk_window_resize(GTK_WINDOW(D->dialog), 1, 1);
}

static void update_visibility(void) {
    gtk_label_set_text(GTK_LABEL(D->hint), MODE_HINTS[D->mode]);
    gtk_widget_set_visible(D->pob_box, D->mode == 1);
    gtk_widget_set_visible(D->hw_box, D->mode == 2);
    gtk_widget_set_visible(D->cal_box, D->mode == 2);
    gtk_widget_set_visible(D->device_row, D->kind == 0);
    gtk_widget_set_visible(D->camera_row, D->kind == 0);
    gtk_widget_set_visible(D->url_row, D->kind == 1);
    gtk_label_set_text(GTK_LABEL(D->mouse_hint), MOUSE_HINTS[D->mouse]);
    fit_dialog();
}

// ── the cameras ─────────────────────────────────────────────────────────────

static gchar *selected_device(void) {
    int row = gtk_combo_box_get_active(GTK_COMBO_BOX(D->device_combo));
    if (row < 0 || (guint)row >= D->device_ids->len) return g_strdup("");
    return g_strdup(g_ptr_array_index(D->device_ids, row));
}

// Rebuilds the combo: the first camera, the ones found, and the one io.json
// names even when it is not plugged in right now.
static void set_device(const char *id) {
    gtk_combo_box_text_remove_all(GTK_COMBO_BOX_TEXT(D->device_combo));
    g_ptr_array_set_size(D->device_ids, 0);
    g_ptr_array_add(D->device_ids, g_strdup(""));
    gtk_combo_box_text_append_text(GTK_COMBO_BOX_TEXT(D->device_combo), "default");
    int active = 0;
    for (guint i = 0; i < D->found_ids->len; i++) {
        const char *found = g_ptr_array_index(D->found_ids, i);
        if (!*found) continue;
        if (id && g_str_equal(found, id)) active = (int)D->device_ids->len;
        g_ptr_array_add(D->device_ids, g_strdup(found));
        gtk_combo_box_text_append_text(GTK_COMBO_BOX_TEXT(D->device_combo),
                                       g_ptr_array_index(D->found_labels, i));
    }
    if (id && *id && active == 0) {
        active = (int)D->device_ids->len;
        g_ptr_array_add(D->device_ids, g_strdup(id));
        gtk_combo_box_text_append_text(GTK_COMBO_BOX_TEXT(D->device_combo), id);
    }
    gtk_combo_box_set_active(GTK_COMBO_BOX(D->device_combo), active);
}

static void on_devices(JsonObject *reply, const char *error, gpointer data) {
    if (!alive(data)) return;
    gtk_widget_set_sensitive(D->refresh_btn, TRUE);
    if (error) {
        gchar *msg = g_strdup_printf("Cannot list cameras: %s", error);
        say(msg, TRUE);
        g_free(msg);
        return;
    }
    g_ptr_array_set_size(D->found_ids, 0);
    g_ptr_array_set_size(D->found_labels, 0);
    JsonArray *list = arr_member(reply, "devices");
    for (guint i = 0; list && i < json_array_get_length(list); i++) {
        JsonNode *node = json_array_get_element(list, i);
        if (!JSON_NODE_HOLDS_OBJECT(node)) continue;
        JsonObject *dev = json_node_get_object(node);
        const char *id = str_member(dev, "id", "");
        const char *name = str_member(dev, "name", id);
        g_ptr_array_add(D->found_ids, g_strdup(id));
        g_ptr_array_add(D->found_labels,
                        g_str_equal(id, name) ? g_strdup(name) : g_strdup_printf("%s [%s]", name, id));
    }
    gchar *current = selected_device();
    set_device(current);
    g_free(current);
    if (D->found_ids->len == 0)
        say("No camera was found — plug one in, and check ffmpeg is installed.", TRUE);
}

static void load_devices(void) {
    D->listed = TRUE;
    gtk_widget_set_sensitive(D->refresh_btn, FALSE);
    core_bridge_io_request("devices", NULL, on_devices, GUINT_TO_POINTER(D->gen));
}

// Fills the camera list the first time it is on show.
static void list_devices_once(void) {
    if (D->loaded && previewing() && !D->listed) load_devices();
}

// The rates the size typed takes — or any size takes, with none typed —
// fastest first, without repeats.
static void fill_fps(void) {
    gchar *size = entry_text(D->size);
    gtk_combo_box_text_remove_all(GTK_COMBO_BOX_TEXT(D->fps_combo));
    GArray *rates = g_array_new(FALSE, FALSE, sizeof(int));
    for (guint i = 0; D->formats && i < json_array_get_length(D->formats); i++) {
        JsonNode *node = json_array_get_element(D->formats, i);
        if (!JSON_NODE_HOLDS_OBJECT(node)) continue;
        JsonObject *f = json_node_get_object(node);
        if (*size && !g_str_equal(str_member(f, "size", ""), size)) continue;
        JsonArray *fps = arr_member(f, "fps");
        for (guint j = 0; fps && j < json_array_get_length(fps); j++) {
            int r = (int)json_array_get_int_element(fps, j);
            gboolean seen = FALSE;
            for (guint k = 0; k < rates->len; k++)
                if (g_array_index(rates, int, k) == r) seen = TRUE;
            if (!seen) g_array_append_val(rates, r);
        }
    }
    for (guint i = 1; i < rates->len; i++) // insertion sort, fastest first
        for (guint k = i; k > 0 && g_array_index(rates, int, k) > g_array_index(rates, int, k - 1); k--) {
            int t = g_array_index(rates, int, k);
            g_array_index(rates, int, k) = g_array_index(rates, int, k - 1);
            g_array_index(rates, int, k - 1) = t;
        }
    for (guint i = 0; i < rates->len; i++) {
        gchar *text = g_strdup_printf("%d", g_array_index(rates, int, i));
        gtk_combo_box_text_append_text(GTK_COMBO_BOX_TEXT(D->fps_combo), text);
        g_free(text);
    }
    g_array_free(rates, TRUE);
    g_free(size);
}

static void fill_sizes(void) {
    gtk_combo_box_text_remove_all(GTK_COMBO_BOX_TEXT(D->size_combo));
    for (guint i = 0; D->formats && i < json_array_get_length(D->formats); i++) {
        JsonNode *node = json_array_get_element(D->formats, i);
        if (JSON_NODE_HOLDS_OBJECT(node))
            gtk_combo_box_text_append_text(GTK_COMBO_BOX_TEXT(D->size_combo),
                                           str_member(json_node_get_object(node), "size", ""));
    }
    fill_fps();
}

static void load_formats(gboolean again);

static void on_formats(JsonObject *reply, const char *error, gpointer data) {
    if (!alive(data)) return;
    D->listing_formats = FALSE;
    gchar *asked = g_strdup(D->formats_device);
    if (D->formats) json_array_unref(D->formats);
    D->formats = NULL;
    JsonArray *list = error ? NULL : arr_member(reply, "formats");
    if (list) D->formats = json_array_ref(list);
    fill_sizes();
    // The pick moved on while this was out.
    gchar *now = selected_device();
    if (g_strcmp0(now, asked) != 0) load_formats(FALSE);
    g_free(now);
    g_free(asked);
}

// Reads what the picked camera captures at, once a camera, for the size and
// rate dropdowns; empty in either is still the camera's own.
static void load_formats(gboolean again) {
    if (!D->loaded || !previewing() || D->listing_formats) return;
    gchar *device = selected_device();
    if (!again && D->formats_device && g_str_equal(device, D->formats_device)) {
        g_free(device);
        return;
    }
    g_free(D->formats_device);
    D->formats_device = device;
    D->listing_formats = TRUE;
    JsonObject *params = json_object_new();
    json_object_set_string_member(params, "device", device);
    core_bridge_io_request("formats", params, on_formats, GUINT_TO_POINTER(D->gen));
}

static void on_size_changed(GtkComboBox *combo, gpointer data) {
    (void)combo; (void)data;
    if (D) fill_fps();
}

static void on_refresh_clicked(GtkButton *b, gpointer d) {
    (void)b; (void)d;
    say("", FALSE);
    load_devices();
    load_formats(TRUE);
}

// ── form <-> config ─────────────────────────────────────────────────────────

static void fill(JsonObject *cfg) {
    if (D->config) json_object_unref(D->config);
    D->config = json_object_ref(cfg);

    const char *mode = str_member(cfg, "mode", "local");
    D->mode = 0;
    for (int i = 0; i < 3; i++)
        if (g_str_equal(mode, MODES[i])) D->mode = i;
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(D->mode_btn[D->mode]), TRUE);

    gtk_entry_set_text(GTK_ENTRY(D->pob_url), str_member(obj_member(cfg, "pob"), "url", ""));

    JsonObject *hw = obj_member(cfg, "hardware");
    JsonObject *in = obj_member(hw, "input");
    JsonObject *out = obj_member(hw, "output");

    D->kind = g_str_equal(str_member(in, "kind", "webcam"), "url") ? 1 : 0;
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(D->kind_btn[D->kind]), TRUE);
    set_device(str_member(in, "device", ""));
    gtk_entry_set_text(GTK_ENTRY(D->size), str_member(in, "size", ""));
    double fps = num_member(in, "fps", 0);
    if (fps > 0)
        set_entry_number(D->fps, fps);
    else
        gtk_entry_set_text(GTK_ENTRY(D->fps), "");
    gtk_entry_set_text(GTK_ENTRY(D->in_url), str_member(in, "url", ""));

    // No size is guessed: it has to be the target's own, and match the board.
    double sw = 0, sh = 0;
    JsonArray *screen = arr_member(in, "screen");
    if (screen && json_array_get_length(screen) == 2) {
        sw = json_array_get_double_element(screen, 0);
        sh = json_array_get_double_element(screen, 1);
    }
    if (sw > 0 && sh > 0) {
        set_entry_number(D->screen_w, sw);
        set_entry_number(D->screen_h, sh);
    } else {
        gtk_entry_set_text(GTK_ENTRY(D->screen_w), "");
        gtk_entry_set_text(GTK_ENTRY(D->screen_h), "");
    }

    gtk_range_set_value(GTK_RANGE(D->k1), num_member(in, "k1", 0));
    gtk_range_set_value(GTK_RANGE(D->k2), num_member(in, "k2", 0));

    memcpy(D->corners, DEFAULT_CORNERS, sizeof D->corners);
    JsonArray *corners = arr_member(in, "corners");
    if (corners && json_array_get_length(corners) == 4) {
        for (guint i = 0; i < 4; i++) {
            JsonNode *node = json_array_get_element(corners, i);
            if (!JSON_NODE_HOLDS_OBJECT(node)) continue;
            D->corners[i][0] = num_member(json_node_get_object(node), "x", DEFAULT_CORNERS[i][0]);
            D->corners[i][1] = num_member(json_node_get_object(node), "y", DEFAULT_CORNERS[i][1]);
        }
    }

    gtk_entry_set_text(GTK_ENTRY(D->out_url), str_member(out, "url", ""));
    const char *mouse = str_member(out, "mouse", "absolute");
    D->mouse = g_str_equal(mouse, "relative") ? 1 : g_str_equal(mouse, "follow") ? 2 : 0;
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(D->mouse_btn[D->mouse]), TRUE);

    update_visibility();
    gtk_widget_queue_draw(D->raw_area);
}

// Writes the form into the kept config and hands it back.
static JsonObject *read_form(void) {
    JsonObject *cfg = D->config;
    json_object_set_string_member(cfg, "mode", MODES[D->mode]);

    gchar *text = entry_text(D->pob_url);
    json_object_set_string_member(child_object(cfg, "pob"), "url", text);
    g_free(text);

    JsonObject *hw = child_object(cfg, "hardware");
    JsonObject *in = child_object(hw, "input");
    JsonObject *out = child_object(hw, "output");

    json_object_set_string_member(in, "kind", KINDS[D->kind]);
    text = selected_device();
    json_object_set_string_member(in, "device", text);
    g_free(text);
    text = entry_text(D->size);
    json_object_set_string_member(in, "size", text);
    g_free(text);
    text = entry_text(D->fps);
    json_object_set_int_member(in, "fps", atoi(text));
    g_free(text);
    text = entry_text(D->in_url);
    json_object_set_string_member(in, "url", text);
    g_free(text);

    JsonArray *screen = json_array_new();
    text = entry_text(D->screen_w);
    json_array_add_int_element(screen, atoi(text));
    g_free(text);
    text = entry_text(D->screen_h);
    json_array_add_int_element(screen, atoi(text));
    g_free(text);
    json_object_set_array_member(in, "screen", screen);

    JsonArray *corners = json_array_new();
    for (int i = 0; i < 4; i++) {
        JsonObject *point = json_object_new();
        json_object_set_double_member(point, "x", D->corners[i][0]);
        json_object_set_double_member(point, "y", D->corners[i][1]);
        json_array_add_object_element(corners, point);
    }
    json_object_set_array_member(in, "corners", corners);
    json_object_set_double_member(in, "k1", gtk_range_get_value(GTK_RANGE(D->k1)));
    json_object_set_double_member(in, "k2", gtk_range_get_value(GTK_RANGE(D->k2)));

    text = entry_text(D->out_url);
    json_object_set_string_member(out, "url", text);
    g_free(text);
    json_object_set_string_member(out, "mouse", MICE[D->mouse]);
    return cfg;
}

// ── state ───────────────────────────────────────────────────────────────────

static void set_applied(const char *mode) {
    set_text(&D->applied, mode);
    if (!has_raw()) {
        clear_pixbuf(&D->raw);
        set_text(&D->raw_empty, NO_RAW);
    }
    if (!applied_is("hardware")) {
        clear_pixbuf(&D->out);
        set_text(&D->out_empty, "Apply to see the frame.");
        gtk_label_set_text(GTK_LABEL(D->out_caption), "straightened");
    }
    gtk_widget_queue_draw(D->raw_area);
    gtk_widget_queue_draw(D->out_area);
}

static void show_state(JsonObject *state) {
    if (!state) return;
    const char *mode = str_member(state, "mode", "local");
    const char *label = str_member(state, "label", "");
    const char *detail = str_member(state, "detail", "");
    const char *error = str_member(state, "error", "");
    int width = (int)num_member(state, "width", 0);
    int height = (int)num_member(state, "height", 0);

    GString *text = g_string_new(mode);
    if (*label) g_string_append_printf(text, " — %s", label);
    if (width > 0) g_string_append_printf(text, " — %d×%d", width, height);
    gtk_label_set_text(GTK_LABEL(D->state_label), text->str);
    g_string_free(text, TRUE);
    gtk_widget_set_tooltip_text(D->state_label, *detail ? detail : NULL);

    gtk_label_set_text(GTK_LABEL(D->cal_status), *error ? error : detail);
    GtkStyleContext *ctx = gtk_widget_get_style_context(D->cal_status);
    if (*error)
        gtk_style_context_add_class(ctx, "pob-recording");
    else
        gtk_style_context_remove_class(ctx, "pob-recording");

    set_applied(mode);
}

// ── the pictures ────────────────────────────────────────────────────────────

static GdkPixbuf *decode_image(JsonObject *reply) {
    const char *encoded = str_member(reply, "image", "");
    if (!*encoded) return NULL;
    gsize len = 0;
    guchar *bytes = g_base64_decode(encoded, &len);
    GdkPixbufLoader *loader = gdk_pixbuf_loader_new();
    GdkPixbuf *pixbuf = NULL;
    if (gdk_pixbuf_loader_write(loader, bytes, len, NULL) && gdk_pixbuf_loader_close(loader, NULL)) {
        pixbuf = gdk_pixbuf_loader_get_pixbuf(loader);
        if (pixbuf) g_object_ref(pixbuf);
    } else {
        gdk_pixbuf_loader_close(loader, NULL);
    }
    g_object_unref(loader);
    g_free(bytes);
    return pixbuf;
}

static void on_raw(JsonObject *reply, const char *error, gpointer data) {
    if (!alive(data)) return;
    D->raw_busy = FALSE;
    // The pick moved on while this was out: it is a picture of the camera
    // before.
    if (!has_raw() || g_strcmp0(D->raw_asked, D->pick_key) != 0) return;
    GdkPixbuf *pixbuf = error ? NULL : decode_image(reply);
    if (pixbuf) {
        clear_pixbuf(&D->raw);
        D->raw = pixbuf;
        set_text(&D->raw_empty, "");
        D->raw_w = (int)num_member(reply, "sourceWidth", gdk_pixbuf_get_width(pixbuf));
        D->raw_h = (int)num_member(reply, "sourceHeight", gdk_pixbuf_get_height(pixbuf));
        update_nudge();
    } else {
        gchar *msg = g_strdup_printf("No camera picture%s%s", error ? ": " : ".", error ? error : "");
        set_text(&D->raw_empty, msg);
        g_free(msg);
    }
    gtk_widget_queue_draw(D->raw_area);
}

static void on_out(JsonObject *reply, const char *error, gpointer data) {
    if (!alive(data)) return;
    D->out_busy = FALSE;
    if (!applied_is("hardware")) return;
    GdkPixbuf *pixbuf = error ? NULL : decode_image(reply);
    if (pixbuf) {
        clear_pixbuf(&D->out);
        D->out = pixbuf;
        set_text(&D->out_empty, "");
        int sw = (int)num_member(reply, "sourceWidth", 0);
        int sh = (int)num_member(reply, "sourceHeight", 0);
        if (sw > 0) {
            gchar *caption = g_strdup_printf("straightened — %d×%d", sw, sh);
            gtk_label_set_text(GTK_LABEL(D->out_caption), caption);
            g_free(caption);
        }
    } else {
        gchar *msg = g_strdup_printf("No frame%s%s", error ? ": " : ".", error ? error : "");
        set_text(&D->out_empty, msg);
        g_free(msg);
    }
    gtk_widget_queue_draw(D->out_area);
}

static JsonObject *picture_params(void) {
    int scale = gtk_widget_get_scale_factor(D->dialog);
    JsonObject *params = json_object_new();
    json_object_set_int_member(params, "maxWidth", PICTURE_W * (scale > 0 ? scale : 1));
    json_object_set_int_member(params, "quality", 70);
    return params;
}

// The camera as picked in the form, added to a request for the core to show
// it — nothing when the picture is the running source's.
static JsonObject *with_camera(JsonObject *params) {
    if (!previewing()) return params;
    if (!params) params = json_object_new();
    JsonObject *camera = json_object_new();
    gchar *text = selected_device();
    json_object_set_string_member(camera, "device", text);
    g_free(text);
    text = entry_text(D->size);
    json_object_set_string_member(camera, "size", text);
    g_free(text);
    text = entry_text(D->fps);
    json_object_set_int_member(camera, "fps", atoi(text));
    g_free(text);
    json_object_set_object_member(params, "camera", camera);
    return params;
}

// What the camera's picture is of right now, to tell a picture that arrives
// after the pick has moved on.
static gchar *pick_key(void) {
    if (!previewing()) return g_strdup("running");
    gchar *device = selected_device();
    gchar *key = g_strdup_printf("camera %s", device);
    g_free(device);
    return key;
}

// Both pictures, refetched while the dialog is up, one request of each in
// flight at a time: the camera's — the one picked in the form, applied or
// not, or failing that the running source — so it can be aimed with the
// corners over it, and in hardware mode the straightened one so the corners
// can be judged.
static gboolean refresh_pictures(gpointer data) {
    (void)data;
    if (!D || !D->loaded) return G_SOURCE_CONTINUE;
    if (has_raw() && !D->raw_busy) {
        D->raw_busy = TRUE;
        g_free(D->raw_asked);
        D->raw_asked = pick_key();
        core_bridge_io_request("raw", with_camera(picture_params()), on_raw, GUINT_TO_POINTER(D->gen));
    }
    if (!applied_is("hardware")) return G_SOURCE_CONTINUE;
    if (!D->out_busy) {
        D->out_busy = TRUE;
        core_bridge_io_request("frame", picture_params(), on_out, GUINT_TO_POINTER(D->gen));
    }
    return G_SOURCE_CONTINUE;
}

// Where a picture sits inside its black box: fitted, centred.
static gboolean fit_rect(GtkWidget *area, GdkPixbuf *pixbuf, double *x, double *y, double *w, double *h) {
    if (!pixbuf) return FALSE;
    double aw = gtk_widget_get_allocated_width(area);
    double ah = gtk_widget_get_allocated_height(area);
    double pw = gdk_pixbuf_get_width(pixbuf);
    double ph = gdk_pixbuf_get_height(pixbuf);
    if (aw <= 0 || ah <= 0 || pw <= 0 || ph <= 0) return FALSE;
    double scale = MIN(aw / pw, ah / ph);
    *w = pw * scale;
    *h = ph * scale;
    *x = (aw - *w) / 2;
    *y = (ah - *h) / 2;
    return TRUE;
}

static void draw_picture(GtkWidget *area, cairo_t *cr, GdkPixbuf *pixbuf, const char *empty) {
    double aw = gtk_widget_get_allocated_width(area);
    double ah = gtk_widget_get_allocated_height(area);
    cairo_set_source_rgb(cr, 0, 0, 0);
    cairo_paint(cr);

    double x, y, w, h;
    if (fit_rect(area, pixbuf, &x, &y, &w, &h)) {
        cairo_save(cr);
        cairo_translate(cr, x, y);
        cairo_scale(cr, w / gdk_pixbuf_get_width(pixbuf), h / gdk_pixbuf_get_height(pixbuf));
        gdk_cairo_set_source_pixbuf(cr, pixbuf, 0, 0);
        cairo_paint(cr);
        cairo_restore(cr);
    }
    if (empty && *empty) {
        PangoLayout *layout = gtk_widget_create_pango_layout(area, empty);
        pango_layout_set_width(layout, (int)((aw - 16) * PANGO_SCALE));
        pango_layout_set_wrap(layout, PANGO_WRAP_WORD_CHAR);
        pango_layout_set_alignment(layout, PANGO_ALIGN_CENTER);
        int tw, th;
        pango_layout_get_pixel_size(layout, &tw, &th);
        cairo_set_source_rgba(cr, 1, 1, 1, 0.8);
        cairo_move_to(cr, 8, (ah - th) / 2);
        pango_cairo_show_layout(cr, layout);
        g_object_unref(layout);
    }
}

static gboolean on_raw_draw(GtkWidget *area, cairo_t *cr, gpointer data) {
    (void)data;
    draw_picture(area, cr, D->raw, D->raw_empty);
    double x, y, w, h;
    if (!fit_rect(area, D->raw, &x, &y, &w, &h)) return FALSE;

    // The quad: white over black so it reads on any picture.
    for (int i = 0; i < 4; i++) {
        double px = x + D->corners[i][0] * w, py = y + D->corners[i][1] * h;
        if (i == 0)
            cairo_move_to(cr, px, py);
        else
            cairo_line_to(cr, px, py);
    }
    cairo_close_path(cr);
    cairo_set_source_rgba(cr, 0, 0, 0, 0.7);
    cairo_set_line_width(cr, 3);
    cairo_stroke_preserve(cr);
    cairo_set_source_rgb(cr, 1, 1, 1);
    cairo_set_line_width(cr, 1.5);
    cairo_stroke(cr);

    cairo_select_font_face(cr, "sans-serif", CAIRO_FONT_SLANT_NORMAL, CAIRO_FONT_WEIGHT_BOLD);
    cairo_set_font_size(cr, 8);
    for (int i = 0; i < 4; i++) {
        // The corner being dragged shows none: the handle would sit on the
        // very corner it is put on.
        if (i == D->dragging) continue;
        double px = x + D->corners[i][0] * w, py = y + D->corners[i][1] * h;
        gboolean picked = i == D->selected;
        cairo_arc(cr, px, py, HANDLE_R, 0, 2 * G_PI);
        // The selected one — what the arrows move — in the accent blue.
        if (picked)
            cairo_set_source_rgb(cr, 0.2, 0.47, 0.96);
        else
            cairo_set_source_rgba(cr, 1, 1, 1, 0.9);
        cairo_fill_preserve(cr);
        if (picked)
            cairo_set_source_rgb(cr, 1, 1, 1);
        else
            cairo_set_source_rgb(cr, 0, 0, 0);
        cairo_set_line_width(cr, 1.5);
        cairo_stroke(cr);
        cairo_text_extents_t ext;
        cairo_text_extents(cr, CORNER_LABELS[i], &ext);
        cairo_move_to(cr, px - ext.width / 2 - ext.x_bearing, py - ext.height / 2 - ext.y_bearing);
        cairo_show_text(cr, CORNER_LABELS[i]);
    }
    return FALSE;
}

static gboolean on_out_draw(GtkWidget *area, cairo_t *cr, gpointer data) {
    (void)data;
    draw_picture(area, cr, D->out, D->out_empty);
    return FALSE;
}

// ── apply ───────────────────────────────────────────────────────────────────

// Remembers cfg as what Close puts back.
static void keep(JsonObject *cfg) {
    if (!cfg) return;
    JsonNode *node = json_node_new(JSON_NODE_OBJECT);
    json_node_set_object(node, cfg);
    g_free(D->kept);
    D->kept = json_to_string(node, FALSE);
    json_node_unref(node);
}

static void on_set(JsonObject *reply, const char *error, gpointer data) {
    // The low bit of the data says whether the apply was the dialog's own
    // doing; the rest is the dialog's number.
    gboolean quiet = GPOINTER_TO_UINT(data) & 1;
    if (!alive(GUINT_TO_POINTER(GPOINTER_TO_UINT(data) >> 1))) return;
    gtk_dialog_set_response_sensitive(GTK_DIALOG(D->dialog), GTK_RESPONSE_APPLY, TRUE);
    if (error) {
        say(error, TRUE);
        return;
    }
    // Only what the core holds, not the form: fields typed since are not
    // thrown away by an apply that a corner drop made.
    JsonObject *cfg = obj_member(reply, "config");
    if (cfg) {
        json_object_ref(cfg);
        json_object_unref(D->config);
        D->config = cfg;
    }
    // Apply keeps; what the dialog applies on its own is only tried, and
    // Close takes it back.
    if (quiet)
        D->unkept = TRUE;
    else {
        keep(D->config);
        D->unkept = FALSE;
    }
    show_state(obj_member(reply, "state"));
    if (!quiet)
        say(applied_is("local") ? "Back to the window." : "Applied — the frame now comes from the remote.", FALSE);
    refresh_pictures(NULL);
}

// Writes the form to the machine. Quiet when it is the dialog's own doing — a
// corner dropped, a lens slider let go — rather than the Apply button.
static void apply(gboolean quiet) {
    if (!D->loaded) return;
    JsonObject *params = json_object_new();
    json_object_set_object_member(params, "config", json_object_ref(read_form()));
    gtk_dialog_set_response_sensitive(GTK_DIALOG(D->dialog), GTK_RESPONSE_APPLY, FALSE);
    core_bridge_io_request("set", params, on_set, GUINT_TO_POINTER((D->gen << 1) | (quiet ? 1 : 0)));
}

static void on_config(JsonObject *reply, const char *error, gpointer data) {
    if (!alive(data)) return;
    if (error) {
        gchar *msg = g_strdup_printf("Cannot read the IO config: %s", error);
        say(msg, TRUE);
        g_free(msg);
        return;
    }
    JsonObject *cfg = obj_member(reply, "config");
    if (!cfg) return;
    fill(cfg);
    keep(cfg);
    D->loaded = TRUE;
    gtk_dialog_set_response_sensitive(GTK_DIALOG(D->dialog), GTK_RESPONSE_APPLY, TRUE);
    show_state(obj_member(reply, "state"));
    list_devices_once();
    pick_changed();
    refresh_pictures(NULL);
}

// ── the other Pob ───────────────────────────────────────────────────────────

static void on_probe(JsonObject *reply, const char *error, gpointer data) {
    if (!alive(data)) return;
    gtk_widget_set_sensitive(D->probe_btn, TRUE);
    if (error) {
        say(error, TRUE);
        return;
    }
    gchar *msg = g_strdup_printf("Found %s at %s.", str_member(reply, "instance", "a Pob"),
                                 str_member(reply, "url", ""));
    say(msg, FALSE);
    g_free(msg);
}

static void on_probe_clicked(GtkButton *b, gpointer d) {
    (void)b; (void)d;
    JsonObject *params = json_object_new();
    gchar *url = entry_text(D->pob_url);
    json_object_set_string_member(params, "url", url);
    g_free(url);
    gtk_widget_set_sensitive(D->probe_btn, FALSE);
    core_bridge_io_request("probe", params, on_probe, GUINT_TO_POINTER(D->gen));
}

// ── the board ───────────────────────────────────────────────────────────────

// The dropdown's rows name the board; what picking one puts in the field is
// the address alone, which is the row's id.
static gchar *on_board_text(GtkComboBox *combo, const gchar *path, gpointer data) {
    (void)path; (void)data;
    return g_strdup(gtk_combo_box_get_active_id(combo));
}

// One board is put straight into the field; several wait in its dropdown.
static void on_scan(JsonObject *reply, const char *error, gpointer data) {
    if (!alive(data)) return;
    gtk_widget_set_sensitive(D->scan_btn, TRUE);
    gtk_button_set_label(GTK_BUTTON(D->scan_btn), "Scan");
    if (error) {
        gchar *msg = g_strdup_printf("Cannot scan the network: %s", error);
        say(msg, TRUE);
        g_free(msg);
        return;
    }
    JsonArray *boards = arr_member(reply, "boards");
    guint count = boards ? json_array_get_length(boards) : 0;
    gtk_combo_box_text_remove_all(GTK_COMBO_BOX_TEXT(D->out_combo));
    for (guint i = 0; i < count; i++) {
        JsonObject *board = json_array_get_object_element(boards, i);
        const char *url = str_member(board, "url", "");
        const char *id = str_member(board, "id", "");
        gchar *label = *id ? g_strdup_printf("%s — %s", id, url) : g_strdup(url);
        gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(D->out_combo), url, label);
        g_free(label);
    }
    if (count == 0) {
        say("No pico-hid board was found — check it is powered and on this network.", TRUE);
        return;
    }
    if (count == 1) {
        JsonObject *board = json_array_get_object_element(boards, 0);
        const char *url = str_member(board, "url", "");
        const char *id = str_member(board, "id", "");
        gtk_entry_set_text(GTK_ENTRY(D->out_url), url);
        gchar *msg = g_strdup_printf("Found %s at %s — Apply to use it.", *id ? id : "a pico-hid board", url);
        say(msg, FALSE);
        g_free(msg);
        return;
    }
    gchar *msg = g_strdup_printf("Found %u boards — pick one from the Output list.", count);
    say(msg, FALSE);
    g_free(msg);
}

static void on_scan_clicked(GtkButton *b, gpointer d) {
    (void)b; (void)d;
    gtk_widget_set_sensitive(D->scan_btn, FALSE);
    gtk_button_set_label(GTK_BUTTON(D->scan_btn), "Scanning…");
    say("Looking for a pico-hid board on the local network…", FALSE);
    core_bridge_io_request("scan", NULL, on_scan, GUINT_TO_POINTER(D->gen));
}

// ── calibration ─────────────────────────────────────────────────────────────

static const int NUDGE_DIRS[4][2] = {{-1, 0}, {0, -1}, {0, 1}, {1, 0}};
static const char *const NUDGE_ICONS[4] = {"go-previous-symbolic", "go-up-symbolic", "go-down-symbolic", "go-next-symbolic"};

// The arrows work on a corner once one is picked, and there is a picture to
// count its pixels in.
static void update_nudge(void) {
    gboolean on = D->selected >= 0 && D->raw != NULL;
    for (int i = 0; i < 4; i++) gtk_widget_set_sensitive(D->nudge_btn[i], on);
    gchar *text = D->selected >= 0 ? g_strdup_printf("%s —", CORNER_LABELS[D->selected])
                                   : g_strdup("click a corner to nudge it");
    gtk_label_set_text(GTK_LABEL(D->nudge_label), text);
    g_free(text);
}

static gboolean on_nudge_rested(gpointer data) {
    (void)data;
    D->nudge_timer = 0;
    if (applied_is("hardware")) apply(TRUE);
    return G_SOURCE_REMOVE;
}

// Moves the selected corner by a pixel of the camera's picture.
static void nudge(int dir) {
    if (D->selected < 0 || D->raw_w <= 0 || D->raw_h <= 0) return;
    double *c = D->corners[D->selected];
    c[0] = CLAMP(c[0] + NUDGE_DIRS[dir][0] / (double)D->raw_w, -0.2, 1.2);
    c[1] = CLAMP(c[1] + NUDGE_DIRS[dir][1] / (double)D->raw_h, -0.2, 1.2);
    gtk_widget_queue_draw(D->raw_area);
    if (D->nudge_timer) g_source_remove(D->nudge_timer);
    D->nudge_timer = g_timeout_add(400, on_nudge_rested, NULL);
}

static gboolean on_repeat(gpointer data) {
    (void)data;
    nudge(D->repeat_dir);
    return G_SOURCE_CONTINUE;
}

// A pause before repeating, as a key has, so one click is one step.
static gboolean on_repeat_start(gpointer data) {
    (void)data;
    D->repeat_timer = g_timeout_add(50, on_repeat, NULL);
    return G_SOURCE_REMOVE;
}

static void stop_repeat(void) {
    if (D->repeat_timer) g_source_remove(D->repeat_timer);
    D->repeat_timer = 0;
}

static gboolean on_nudge_press(GtkWidget *button, GdkEventButton *event, gpointer data) {
    (void)button;
    if (event->button != 1 || event->type != GDK_BUTTON_PRESS) return FALSE;
    stop_repeat();
    D->repeat_dir = GPOINTER_TO_INT(data);
    nudge(D->repeat_dir);
    D->repeat_timer = g_timeout_add(400, on_repeat_start, NULL);
    return FALSE; // the button still draws itself pressed
}

static gboolean on_nudge_release(GtkWidget *button, GdkEventButton *event, gpointer data) {
    (void)button; (void)event; (void)data;
    stop_repeat();
    return FALSE;
}

static gboolean on_raw_press(GtkWidget *area, GdkEventButton *event, gpointer data) {
    (void)data;
    double x, y, w, h;
    if (event->button != 1 || !fit_rect(area, D->raw, &x, &y, &w, &h)) return FALSE;
    // The nearest handle within reach is the one taken.
    int best = -1;
    double best_d = HANDLE_R * 2.5;
    for (int i = 0; i < 4; i++) {
        double d = hypot(x + D->corners[i][0] * w - event->x, y + D->corners[i][1] * h - event->y);
        if (d <= best_d) {
            best_d = d;
            best = i;
        }
    }
    D->dragging = best;
    if (best >= 0) {
        D->selected = best;
        D->grab_x = x + D->corners[best][0] * w - event->x;
        D->grab_y = y + D->corners[best][1] * h - event->y;
        update_nudge();
        gtk_widget_queue_draw(area);
    }
    return TRUE;
}

static gboolean on_raw_motion(GtkWidget *area, GdkEventMotion *event, gpointer data) {
    (void)data;
    double x, y, w, h;
    if (D->dragging < 0 || !fit_rect(area, D->raw, &x, &y, &w, &h)) return FALSE;
    // A little past the picture's edge is allowed: a screen corner the camera
    // just misses is still a corner.
    D->corners[D->dragging][0] = CLAMP((event->x + D->grab_x - x) / w, -0.2, 1.2);
    D->corners[D->dragging][1] = CLAMP((event->y + D->grab_y - y) / h, -0.2, 1.2);
    gtk_widget_queue_draw(area);
    return TRUE;
}

// A drop applies on its own while the machine is in hardware mode, so the
// straightened picture beside it shows the result as it is made.
static gboolean on_raw_release(GtkWidget *area, GdkEventButton *event, gpointer data) {
    (void)event; (void)data;
    if (D->dragging < 0) return FALSE;
    D->dragging = -1;
    gtk_widget_queue_draw(area);
    if (applied_is("hardware")) apply(TRUE);
    return TRUE;
}

static gboolean on_lens_release(GtkWidget *scale, GdkEventButton *event, gpointer data) {
    (void)scale; (void)event; (void)data;
    if (D && applied_is("hardware")) apply(TRUE);
    return FALSE;
}

static void on_reset_clicked(GtkButton *b, gpointer d) {
    (void)b; (void)d;
    memcpy(D->corners, DEFAULT_CORNERS, sizeof D->corners);
    gtk_widget_queue_draw(D->raw_area);
}

static void on_detect(JsonObject *reply, const char *error, gpointer data) {
    if (!alive(data)) return;
    gtk_widget_set_sensitive(D->detect_btn, TRUE);
    if (error) {
        say(error, TRUE);
        return;
    }
    JsonArray *corners = arr_member(reply, "corners");
    if (!corners || json_array_get_length(corners) != 4) {
        say("Auto-detect did not find four corners.", TRUE);
        return;
    }
    for (guint i = 0; i < 4; i++) {
        JsonNode *node = json_array_get_element(corners, i);
        if (!JSON_NODE_HOLDS_OBJECT(node)) continue;
        D->corners[i][0] = num_member(json_node_get_object(node), "x", D->corners[i][0]);
        D->corners[i][1] = num_member(json_node_get_object(node), "y", D->corners[i][1]);
    }
    gtk_widget_queue_draw(D->raw_area);
    say("Corners set to the brightest region — drag them to fit, then Apply.", FALSE);
    if (applied_is("hardware")) apply(TRUE);
}

static void on_detect_clicked(GtkButton *b, gpointer d) {
    (void)b; (void)d;
    gtk_widget_set_sensitive(D->detect_btn, FALSE);
    core_bridge_io_request("detect", with_camera(NULL), on_detect, GUINT_TO_POINTER(D->gen));
}

// ── building ────────────────────────────────────────────────────────────────

// The form's camera changed — the mode, the kind of input or the camera
// itself. A camera picked is a camera shown, before Apply: the picture up is
// of the one before, so it goes, and the new one is asked for.
static void pick_changed(void) {
    if (!D || !D->loaded) return;
    gchar *key = pick_key();
    if (g_strcmp0(key, D->pick_key) == 0) {
        g_free(key);
        return;
    }
    g_free(D->pick_key);
    D->pick_key = key;
    load_formats(FALSE);
    clear_pixbuf(&D->raw);
    set_text(&D->raw_empty, previewing() ? "Opening the camera…" : (has_raw() ? "" : NO_RAW));
    gtk_widget_queue_draw(D->raw_area);
    refresh_pictures(NULL);
}

static void on_mode_toggled(GtkToggleButton *button, gpointer data) {
    if (!D || !gtk_toggle_button_get_active(button)) return;
    D->mode = GPOINTER_TO_INT(data);
    update_visibility();
    list_devices_once();
    pick_changed();
}

static void on_kind_toggled(GtkToggleButton *button, gpointer data) {
    if (!D || !gtk_toggle_button_get_active(button)) return;
    D->kind = GPOINTER_TO_INT(data);
    update_visibility();
    list_devices_once();
    pick_changed();
}

static void on_mouse_toggled(GtkToggleButton *button, gpointer data) {
    if (!D || !gtk_toggle_button_get_active(button)) return;
    D->mouse = GPOINTER_TO_INT(data);
    update_visibility();
}

static void on_device_changed(GtkComboBox *combo, gpointer data) {
    (void)combo; (void)data;
    // The combo is emptied and refilled when the cameras are listed; only
    // where it settles is a pick.
    if (D && gtk_combo_box_get_active(GTK_COMBO_BOX(D->device_combo)) >= 0) pick_changed();
}

// A row of radio buttons drawn as one segmented control.
static GtkWidget *segments(const char *const labels[], int count, GtkWidget *out[], GCallback toggled) {
    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(box), "linked");
    GtkWidget *first = NULL;
    for (int i = 0; i < count; i++) {
        GtkWidget *btn = gtk_radio_button_new_with_label_from_widget(
            first ? GTK_RADIO_BUTTON(first) : NULL, labels[i]);
        if (!first) first = btn;
        gtk_toggle_button_set_mode(GTK_TOGGLE_BUTTON(btn), FALSE);
        g_signal_connect(btn, "toggled", toggled, GINT_TO_POINTER(i));
        gtk_box_pack_start(GTK_BOX(box), btn, TRUE, TRUE, 0);
        out[i] = btn;
    }
    return box;
}

static GtkWidget *hint_label(const char *text) {
    GtkWidget *label = gtk_label_new(text);
    gtk_label_set_line_wrap(GTK_LABEL(label), TRUE);
    gtk_label_set_xalign(GTK_LABEL(label), 0);
    gtk_label_set_max_width_chars(GTK_LABEL(label), 80);
    gtk_style_context_add_class(gtk_widget_get_style_context(label), "dim-label");
    return label;
}

// A ? in a circle: the help for whatever it sits beside, in a popover when
// clicked, so the form itself is only the form. *label_out, when asked for, is
// the popover's text, for help that changes with the form.
static GtkWidget *help_button(const char *text, GtkWidget **label_out) {
    GtkWidget *button = gtk_menu_button_new();
    gtk_button_set_relief(GTK_BUTTON(button), GTK_RELIEF_NONE);
    gtk_button_set_image(GTK_BUTTON(button),
                         gtk_image_new_from_icon_name("dialog-question-symbolic", GTK_ICON_SIZE_BUTTON));
    gtk_widget_set_tooltip_text(button, "What is this?");
    gtk_widget_set_valign(button, GTK_ALIGN_CENTER);
    GtkWidget *label = gtk_label_new(text);
    gtk_label_set_line_wrap(GTK_LABEL(label), TRUE);
    gtk_label_set_xalign(GTK_LABEL(label), 0);
    gtk_label_set_max_width_chars(GTK_LABEL(label), 50);
    g_object_set(label, "margin", 10, NULL);
    gtk_widget_show(label);
    GtkWidget *popover = gtk_popover_new(button);
    gtk_container_add(GTK_CONTAINER(popover), label);
    gtk_menu_button_set_popover(GTK_MENU_BUTTON(button), popover);
    if (label_out) *label_out = label;
    return button;
}

// One labelled row: the name on the left, whatever it sets beside it.
static GtkWidget *row(GtkWidget *parent, const char *name) {
    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *label = gtk_label_new(name);
    gtk_label_set_xalign(GTK_LABEL(label), 1);
    gtk_widget_set_size_request(label, 80, -1);
    gtk_style_context_add_class(gtk_widget_get_style_context(label), "dim-label");
    gtk_box_pack_start(GTK_BOX(box), label, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(parent), box, FALSE, FALSE, 0);
    return box;
}

static GtkWidget *entry(GtkWidget *parent, const char *placeholder, int width_chars, gboolean expand) {
    GtkWidget *e = gtk_entry_new();
    gtk_entry_set_placeholder_text(GTK_ENTRY(e), placeholder);
    if (width_chars > 0) gtk_entry_set_width_chars(GTK_ENTRY(e), width_chars);
    gtk_box_pack_start(GTK_BOX(parent), e, expand, expand, 0);
    return e;
}

static GtkWidget *picture(GtkWidget *parent, const char *caption, GtkWidget **caption_out, GCallback draw) {
    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 4);
    GtkWidget *area = gtk_drawing_area_new();
    gtk_widget_set_size_request(area, PICTURE_W, PICTURE_H);
    g_signal_connect(area, "draw", draw, NULL);
    GtkWidget *label = hint_label(caption);
    gtk_box_pack_start(GTK_BOX(box), area, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(box), label, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(parent), box, TRUE, TRUE, 0);
    if (caption_out) *caption_out = label;
    return area;
}

// One of the two lens sliders, its name before it, side by side in one row.
static GtkWidget *lens_scale(GtkWidget *r, const char *name) {
    GtkWidget *label = gtk_label_new(name);
    gtk_style_context_add_class(gtk_widget_get_style_context(label), "dim-label");
    gtk_box_pack_start(GTK_BOX(r), label, FALSE, FALSE, 0);
    GtkWidget *scale = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, -0.5, 0.5, 0.005);
    gtk_scale_set_digits(GTK_SCALE(scale), 3);
    gtk_scale_set_value_pos(GTK_SCALE(scale), GTK_POS_RIGHT);
    gtk_range_set_value(GTK_RANGE(scale), 0);
    g_signal_connect(scale, "button-release-event", G_CALLBACK(on_lens_release), NULL);
    gtk_box_pack_start(GTK_BOX(r), scale, TRUE, TRUE, 0);
    return scale;
}

static void on_put_back(JsonObject *reply, const char *error, gpointer data) {
    (void)reply;
    if (!alive(data)) return;
    gtk_dialog_set_response_sensitive(GTK_DIALOG(D->dialog), GTK_RESPONSE_CLOSE, TRUE);
    if (error) {
        // A second Close closes regardless.
        gchar *msg = g_strdup_printf("Cannot put the config back: %s — Close again to leave it.", error);
        say(msg, TRUE);
        g_free(msg);
        D->unkept = FALSE;
        return;
    }
    gtk_widget_destroy(D->dialog);
}

static void on_response(GtkDialog *dialog, gint response, gpointer data) {
    (void)data;
    if (response == GTK_RESPONSE_APPLY) {
        apply(FALSE);
        return;
    }
    // Close — the button, Esc or the window's own — drops a nudge still
    // waiting, and puts back the kept config if the dialog has applied
    // anything on its own since.
    stop_repeat();
    if (D->nudge_timer) g_source_remove(D->nudge_timer);
    D->nudge_timer = 0;
    JsonNode *kept = D->unkept && D->kept ? json_from_string(D->kept, NULL) : NULL;
    if (kept && JSON_NODE_HOLDS_OBJECT(kept)) {
        JsonObject *params = json_object_new();
        json_object_set_object_member(params, "config", json_object_ref(json_node_get_object(kept)));
        json_node_unref(kept);
        gtk_dialog_set_response_sensitive(dialog, GTK_RESPONSE_CLOSE, FALSE);
        core_bridge_io_request("set", params, on_put_back, GUINT_TO_POINTER(D->gen));
        return;
    }
    if (kept) json_node_unref(kept);
    gtk_widget_destroy(GTK_WIDGET(dialog));
}

static void on_destroy(GtkWidget *widget, gpointer data) {
    (void)widget; (void)data;
    if (!D) return;
    if (D->timer) g_source_remove(D->timer);
    if (D->repeat_timer) g_source_remove(D->repeat_timer);
    if (D->nudge_timer) g_source_remove(D->nudge_timer);
    g_free(D->kept);
    if (D->formats) json_array_unref(D->formats);
    g_free(D->formats_device);
    if (D->config) json_object_unref(D->config);
    g_ptr_array_unref(D->device_ids);
    g_ptr_array_unref(D->found_ids);
    g_ptr_array_unref(D->found_labels);
    clear_pixbuf(&D->raw);
    clear_pixbuf(&D->out);
    g_free(D->raw_empty);
    g_free(D->out_empty);
    g_free(D->applied);
    g_free(D->pick_key);
    g_free(D->raw_asked);
    g_free(D);
    D = NULL;
}

void io_dialog_show(void) {
    if (D) {
        gtk_window_present(GTK_WINDOW(D->dialog));
        return;
    }
    D = g_new0(IODialog, 1);
    D->gen = ++generation;
    D->dragging = -1;
    D->selected = -1;
    D->applied = g_strdup("local");
    D->raw_empty = g_strdup(NO_RAW);
    D->out_empty = g_strdup("Apply to see the frame.");
    D->device_ids = g_ptr_array_new_with_free_func(g_free);
    D->found_ids = g_ptr_array_new_with_free_func(g_free);
    D->found_labels = g_ptr_array_new_with_free_func(g_free);
    memcpy(D->corners, DEFAULT_CORNERS, sizeof D->corners);

    D->dialog = gtk_dialog_new_with_buttons(
        "IO", g_state.window, GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT,
        "Close", GTK_RESPONSE_CLOSE, "Apply", GTK_RESPONSE_APPLY, NULL);
    gtk_dialog_set_default_response(GTK_DIALOG(D->dialog), GTK_RESPONSE_APPLY);
    gtk_dialog_set_response_sensitive(GTK_DIALOG(D->dialog), GTK_RESPONSE_APPLY, FALSE);
    gtk_window_set_resizable(GTK_WINDOW(D->dialog), FALSE);
    g_signal_connect(D->dialog, "response", G_CALLBACK(on_response), NULL);
    g_signal_connect(D->dialog, "destroy", G_CALLBACK(on_destroy), NULL);

    // The dialog is as tall as the mode it is showing needs — nothing scrolls
    // — up to what the screen has: the hardware form is taller than a small
    // display (the microVM's is 768 high), and only then does it scroll.
    GtkWidget *scroller = gtk_scrolled_window_new(NULL, NULL);
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroller), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    gtk_scrolled_window_set_propagate_natural_height(GTK_SCROLLED_WINDOW(scroller), TRUE);
    gtk_scrolled_window_set_propagate_natural_width(GTK_SCROLLED_WINDOW(scroller), TRUE);
    int room = 600;
    GdkDisplay *display = gtk_widget_get_display(GTK_WIDGET(g_state.window));
    GdkWindow *parent_window = gtk_widget_get_window(GTK_WIDGET(g_state.window));
    GdkMonitor *monitor = parent_window
        ? gdk_display_get_monitor_at_window(display, parent_window)
        : gdk_display_get_primary_monitor(display);
    if (monitor) {
        GdkRectangle area;
        gdk_monitor_get_workarea(monitor, &area);
        // Less the dialog's own buttons and the window manager's titlebar.
        room = MAX(300, area.height - 130);
    }
    gtk_scrolled_window_set_max_content_height(GTK_SCROLLED_WINDOW(scroller), room);
    gtk_box_pack_start(GTK_BOX(gtk_dialog_get_content_area(GTK_DIALOG(D->dialog))), scroller, TRUE, TRUE, 0);

    GtkWidget *content = gtk_box_new(GTK_ORIENTATION_VERTICAL, 10);
    gtk_container_set_border_width(GTK_CONTAINER(content), 16);
    gtk_container_add(GTK_CONTAINER(scroller), content);

    D->state_label = gtk_label_new("");
    gtk_label_set_xalign(GTK_LABEL(D->state_label), 1);
    gtk_label_set_ellipsize(GTK_LABEL(D->state_label), PANGO_ELLIPSIZE_MIDDLE);
    gtk_style_context_add_class(gtk_widget_get_style_context(D->state_label), "dim-label");
    gtk_box_pack_start(GTK_BOX(content), D->state_label, FALSE, FALSE, 0);

    GtkWidget *modes = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    gtk_box_pack_start(GTK_BOX(modes), segments(MODE_LABELS, 3, D->mode_btn, G_CALLBACK(on_mode_toggled)),
                       TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(modes), help_button(MODE_HINTS[0], &D->hint), FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), modes, FALSE, FALSE, 0);

    // Pob.
    D->pob_box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
    GtkWidget *r = row(D->pob_box, "Address");
    D->pob_url = entry(r, "http://192.168.1.41:8033", 0, TRUE);
    D->probe_btn = gtk_button_new_with_label("Check");
    g_signal_connect(D->probe_btn, "clicked", G_CALLBACK(on_probe_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(r), D->probe_btn, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(r),
                       help_button("The other machine's instance address — what its toolbar badge copies and `pob status` prints. Its frame is read from there and every click and key is sent there.", NULL),
                       FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), D->pob_box, FALSE, FALSE, 0);

    // Hardware.
    D->hw_box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
    r = row(D->hw_box, "Input");
    gtk_box_pack_start(GTK_BOX(r), segments(KIND_LABELS, 2, D->kind_btn, G_CALLBACK(on_kind_toggled)),
                       FALSE, FALSE, 0);

    D->device_row = row(D->hw_box, "Camera");
    D->device_combo = gtk_combo_box_text_new();
    gtk_box_pack_start(GTK_BOX(D->device_row), D->device_combo, TRUE, TRUE, 0);
    D->refresh_btn = gtk_button_new_with_label("Refresh");
    gtk_widget_set_tooltip_text(D->refresh_btn, "Look for cameras again");
    g_signal_connect(D->refresh_btn, "clicked", G_CALLBACK(on_refresh_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(D->device_row), D->refresh_btn, FALSE, FALSE, 0);
    set_device("");
    g_signal_connect(D->device_combo, "changed", G_CALLBACK(on_device_changed), NULL);

    D->camera_row = row(D->hw_box, "Size / fps");
    // Dropdowns of what the camera says it captures at, still typed into:
    // empty is its own choice.
    D->size_combo = gtk_combo_box_text_new_with_entry();
    D->size = gtk_bin_get_child(GTK_BIN(D->size_combo));
    gtk_entry_set_placeholder_text(GTK_ENTRY(D->size), "auto");
    gtk_entry_set_width_chars(GTK_ENTRY(D->size), 12);
    g_signal_connect(D->size_combo, "changed", G_CALLBACK(on_size_changed), NULL);
    gtk_box_pack_start(GTK_BOX(D->camera_row), D->size_combo, FALSE, FALSE, 0);
    D->fps_combo = gtk_combo_box_text_new_with_entry();
    D->fps = gtk_bin_get_child(GTK_BIN(D->fps_combo));
    gtk_entry_set_placeholder_text(GTK_ENTRY(D->fps), "auto");
    gtk_entry_set_width_chars(GTK_ENTRY(D->fps), 6);
    gtk_box_pack_start(GTK_BOX(D->camera_row), D->fps_combo, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(D->camera_row),
                       help_button("What the camera captures at, as it says it can. Empty is its own choice, which for a capture card may be less than it can do: pick the largest size for the sharpest picture of the screen. The list is read from the camera when it is picked.", NULL),
                       FALSE, FALSE, 0);

    D->url_row = row(D->hw_box, "Picture");
    D->in_url = entry(D->url_row, "http://camera.local/snapshot.jpg — or an MJPEG stream", 0, TRUE);

    r = row(D->hw_box, "Screen");
    D->screen_w = entry(r, "1920", 8, FALSE);
    gtk_box_pack_start(GTK_BOX(r), gtk_label_new("×"), FALSE, FALSE, 0);
    D->screen_h = entry(r, "1080", 8, FALSE);
    gtk_box_pack_start(GTK_BOX(r),
                       help_button("Required: the resolution of the screen the camera is looking at. The straightened frame is rendered at exactly this size, so a pixel in the frame is a pixel on that screen, and the board puts the pointer in those pixels — its SCREEN_WIDTH and SCREEN_HEIGHT must be the same.", NULL),
                       FALSE, FALSE, 0);

    r = row(D->hw_box, "Output");
    D->out_combo = gtk_combo_box_text_new_with_entry();
    g_signal_connect(D->out_combo, "format-entry-text", G_CALLBACK(on_board_text), NULL);
    gtk_box_pack_start(GTK_BOX(r), D->out_combo, TRUE, TRUE, 0);
    D->out_url = gtk_bin_get_child(GTK_BIN(D->out_combo));
    gtk_entry_set_placeholder_text(GTK_ENTRY(D->out_url), "http://192.168.1.50 — the pico-hid board's address");
    D->scan_btn = gtk_button_new_with_label("Scan");
    gtk_widget_set_tooltip_text(D->scan_btn, "Look for pico-hid boards on the local network");
    g_signal_connect(D->scan_btn, "clicked", G_CALLBACK(on_scan_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(r), D->scan_btn, FALSE, FALSE, 0);

    r = row(D->hw_box, "Mouse");
    gtk_box_pack_start(GTK_BOX(r), segments(MOUSE_LABELS, 3, D->mouse_btn, G_CALLBACK(on_mouse_toggled)),
                       FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(r), help_button(MOUSE_HINTS[0], &D->mouse_hint), FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), D->hw_box, FALSE, FALSE, 0);

    // Calibration.
    D->cal_box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
    GtkWidget *head = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *title = gtk_label_new(NULL);
    gtk_label_set_markup(GTK_LABEL(title), "<b>Calibration</b>");
    gtk_box_pack_start(GTK_BOX(head), title, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(head), help_button("Put the four corners on the four corners of the screen in the camera's picture — top-left, top-right, bottom-right, bottom-left — and the picture on the right is what the agent sees. Drag a corner to move it, or click it and use the arrows to nudge it a camera pixel at a time; hold an arrow to keep going. A wide lens bows the screen's edges outward; a little negative k1 bows them back. Auto-detect finds the brightest large region, which is nearly always the screen, and is a start to nudge.", NULL), FALSE, FALSE, 0);
    D->cal_status = gtk_label_new("");
    gtk_label_set_xalign(GTK_LABEL(D->cal_status), 0);
    gtk_label_set_ellipsize(GTK_LABEL(D->cal_status), PANGO_ELLIPSIZE_END);
    gtk_box_pack_start(GTK_BOX(head), D->cal_status, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(D->cal_box), head, FALSE, FALSE, 0);

    GtkWidget *pictures = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12);
    D->raw_area = picture(pictures, "camera — drag the corners onto the screen's", NULL, G_CALLBACK(on_raw_draw));
    gtk_widget_add_events(D->raw_area, GDK_BUTTON_PRESS_MASK | GDK_BUTTON_RELEASE_MASK | GDK_BUTTON1_MOTION_MASK);
    g_signal_connect(D->raw_area, "button-press-event", G_CALLBACK(on_raw_press), NULL);
    g_signal_connect(D->raw_area, "motion-notify-event", G_CALLBACK(on_raw_motion), NULL);
    g_signal_connect(D->raw_area, "button-release-event", G_CALLBACK(on_raw_release), NULL);
    D->out_area = picture(pictures, "straightened", &D->out_caption, G_CALLBACK(on_out_draw));
    gtk_box_pack_start(GTK_BOX(D->cal_box), pictures, FALSE, FALSE, 0);

    r = row(D->cal_box, "Corners");
    D->detect_btn = gtk_button_new_with_label("Auto-detect");
    g_signal_connect(D->detect_btn, "clicked", G_CALLBACK(on_detect_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(r), D->detect_btn, FALSE, FALSE, 0);
    GtkWidget *reset = gtk_button_new_with_label("Reset");
    g_signal_connect(reset, "clicked", G_CALLBACK(on_reset_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(r), reset, FALSE, FALSE, 0);
    GtkWidget *arrows = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(arrows), "linked");
    for (int i = 0; i < 4; i++) {
        D->nudge_btn[i] = gtk_button_new_from_icon_name(NUDGE_ICONS[i], GTK_ICON_SIZE_BUTTON);
        g_signal_connect(D->nudge_btn[i], "button-press-event", G_CALLBACK(on_nudge_press), GINT_TO_POINTER(i));
        g_signal_connect(D->nudge_btn[i], "button-release-event", G_CALLBACK(on_nudge_release), NULL);
        gtk_box_pack_start(GTK_BOX(arrows), D->nudge_btn[i], FALSE, FALSE, 0);
    }
    gtk_box_pack_end(GTK_BOX(r), arrows, FALSE, FALSE, 0);
    D->nudge_label = gtk_label_new("");
    gtk_style_context_add_class(gtk_widget_get_style_context(D->nudge_label), "dim-label");
    gtk_box_pack_end(GTK_BOX(r), D->nudge_label, FALSE, FALSE, 0);
    r = row(D->cal_box, "Lens");
    D->k1 = lens_scale(r, "k1");
    D->k2 = lens_scale(r, "k2");
    gtk_box_pack_start(GTK_BOX(content), D->cal_box, FALSE, FALSE, 0);

    D->note = gtk_label_new("");
    gtk_label_set_xalign(GTK_LABEL(D->note), 0);
    gtk_label_set_line_wrap(GTK_LABEL(D->note), TRUE);
    gtk_label_set_max_width_chars(GTK_LABEL(D->note), 80);
    gtk_label_set_selectable(GTK_LABEL(D->note), TRUE);
    gtk_box_pack_start(GTK_BOX(content), D->note, FALSE, FALSE, 0);

    gtk_widget_show_all(D->dialog);
    update_visibility();
    update_nudge();

    D->timer = g_timeout_add(REFRESH_MS, refresh_pictures, NULL);
    core_bridge_io_request("config", NULL, on_config, GUINT_TO_POINTER(D->gen));
}

void io_dialog_mode_changed(const char *mode) {
    if (!D || !D->loaded || !mode || applied_is(mode)) return;
    set_applied(mode);
}
