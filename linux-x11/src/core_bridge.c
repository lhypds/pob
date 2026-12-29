#include "core_bridge.h"
#include "app.h"
#include "app_logger.h"
#include "content_view.h"
#include "frame_channel.h"
#include "io_dialog.h"
#include "launch_service.h"
#include "mouse_service.h"
#include "screenshot_service.h"
#include "settings_service.h"

#include <json-glib/json-glib.h>
#include <string.h>
#include <unistd.h>

static GPid core_pid = 0;
static int stdin_fd = -1;
static GIOChannel *stdout_channel = NULL;
static guint stdout_watch = 0;
static guint child_watch = 0;

static GMutex write_mutex;


// ── writing ─────────────────────────────────────────────────────────────────

static void write_line(const gchar *json) {
    g_mutex_lock(&write_mutex);
    if (stdin_fd >= 0) {
        gsize len = strlen(json);
        gchar *line = g_malloc(len + 1);
        memcpy(line, json, len);
        line[len] = '\n';
        gsize off = 0;
        while (off < len + 1) {
            gssize n = write(stdin_fd, line + off, len + 1 - off);
            if (n <= 0) break;
            off += (gsize)n;
        }
        g_free(line);
    }
    g_mutex_unlock(&write_mutex);
}

static void send_builder(JsonBuilder *builder) {
    JsonNode *root = json_builder_get_root(builder);
    JsonGenerator *gen = json_generator_new();
    json_generator_set_root(gen, root);
    gchar *json = json_generator_to_data(gen, NULL);
    write_line(json);
    g_free(json);
    g_object_unref(gen);
    json_node_unref(root);
    g_object_unref(builder);
}

static JsonBuilder *begin_message(void) {
    JsonBuilder *b = json_builder_new();
    json_builder_begin_object(b);
    json_builder_set_member_name(b, "jsonrpc");
    json_builder_add_string_value(b, "2.0");
    return b;
}

static void notify(const char *method, JsonBuilder *(*add_params)(JsonBuilder *, gpointer), gpointer data) {
    JsonBuilder *b = begin_message();
    json_builder_set_member_name(b, "method");
    json_builder_add_string_value(b, method);
    if (add_params) {
        json_builder_set_member_name(b, "params");
        json_builder_begin_object(b);
        add_params(b, data);
        json_builder_end_object(b);
    }
    json_builder_end_object(b);
    send_builder(b);
}

// ── responders (thread-safe) ────────────────────────────────────────────────

static JsonBuilder *begin_response(const char *id) {
    JsonBuilder *b = begin_message();
    json_builder_set_member_name(b, "id");
    json_builder_add_string_value(b, id);
    json_builder_set_member_name(b, "result");
    json_builder_begin_object(b);
    return b;
}

static void end_response(JsonBuilder *b) {
    json_builder_end_object(b); // result
    json_builder_end_object(b); // root
    send_builder(b);
}

void core_bridge_respond_position(const char *id) {
    double x, y;
    mouse_get_virtual_pos(&x, &y);
    JsonBuilder *b = begin_response(id);
    json_builder_set_member_name(b, "x");
    json_builder_add_double_value(b, x);
    json_builder_set_member_name(b, "y");
    json_builder_add_double_value(b, y);
    end_response(b);
}

void core_bridge_respond_empty(const char *id) {
    JsonBuilder *b = begin_response(id);
    end_response(b);
}

// What came of a launch(): the application the shell opened, and whether its
// window ended up in the frame. See launch_service.c.
void core_bridge_respond_launch(const char *id, const char *app, int pid,
                                gboolean fitted, const char *note) {
    JsonBuilder *b = begin_response(id);
    json_builder_set_member_name(b, "app");
    json_builder_add_string_value(b, app ? app : "");
    json_builder_set_member_name(b, "pid");
    json_builder_add_int_value(b, pid);
    json_builder_set_member_name(b, "fitted");
    json_builder_add_boolean_value(b, fitted);
    json_builder_set_member_name(b, "note");
    json_builder_add_string_value(b, note ? note : "");
    end_response(b);
}

void core_bridge_respond_image(const char *id, const char *image_base64,
                               const char *meta_json) {
    JsonBuilder *b = begin_response(id);
    // The same sizes the frame channel carries beside the picture, so a
    // caller reads them the same way whichever channel answered.
    if (meta_json && *meta_json) {
        JsonParser *parser = json_parser_new();
        if (json_parser_load_from_data(parser, meta_json, -1, NULL)) {
            JsonNode *root = json_parser_get_root(parser);
            if (root && JSON_NODE_HOLDS_OBJECT(root)) {
                JsonObject *meta = json_node_get_object(root);
                GList *names = json_object_get_members(meta);
                for (GList *n = names; n; n = n->next) {
                    const gchar *name = n->data;
                    json_builder_set_member_name(b, name);
                    json_builder_add_int_value(
                        b, json_object_get_int_member_with_default(meta, name, 0));
                }
                g_list_free(names);
            }
        }
        g_object_unref(parser);
    }
    json_builder_set_member_name(b, "image");
    json_builder_add_string_value(b, image_base64);
    end_response(b);
}

void core_bridge_respond_error(const char *id, const char *message) {
    JsonBuilder *b = begin_message();
    json_builder_set_member_name(b, "id");
    json_builder_add_string_value(b, id);
    json_builder_set_member_name(b, "error");
    json_builder_begin_object(b);
    json_builder_set_member_name(b, "code");
    json_builder_add_int_value(b, -32603);
    json_builder_set_member_name(b, "message");
    json_builder_add_string_value(b, message);
    json_builder_end_object(b);
    json_builder_end_object(b);
    send_builder(b);
}

// ── commands (shell -> Go) ──────────────────────────────────────────────────

static JsonBuilder *add_recording(JsonBuilder *b, gpointer data) {
    json_builder_set_member_name(b, "recording");
    json_builder_add_boolean_value(b, GPOINTER_TO_INT(data));
    return b;
}

static JsonBuilder *add_nothing(JsonBuilder *b, gpointer data) {
    (void)data;
    return b;
}

void core_bridge_run_macro(void) {
    notify("run.macro", add_nothing, NULL);
}

void core_bridge_stop_execution(void) {
    notify("run.stop", add_nothing, NULL);
}

void core_bridge_recording_changed(gboolean recording) {
    notify("recording.changed", add_recording, GINT_TO_POINTER(recording));
}

void core_bridge_user_input(void) {
    notify("user.input", add_nothing, NULL);
}

static JsonBuilder *add_ui_state(JsonBuilder *b, gpointer data) {
    const CoreBridgeUIState *st = data;
    const struct { const char *name; gboolean value; } flags[] = {
        {"locked", st->locked},         {"click_through", st->click_through},
        {"fullscreen", st->fullscreen}, {"menu_hidden", st->menu_hidden},
        {"targeting", st->targeting},   {"cropping", st->cropping},
        {"recording", st->recording},   {"has_macro", st->has_macro},
    };
    for (gsize i = 0; i < G_N_ELEMENTS(flags); i++) {
        json_builder_set_member_name(b, flags[i].name);
        json_builder_add_boolean_value(b, flags[i].value);
    }
    json_builder_set_member_name(b, "io");
    json_builder_add_string_value(b, st->io ? st->io : "local");
    return b;
}

void core_bridge_report_ui_state(const CoreBridgeUIState *state) {
    notify("ui.state", add_ui_state, (gpointer)state);
}

// Toolbar screenshot button: the Go core flashes, captures and saves the
// shot, and records a takeScreenshot() macro line while recording.
void core_bridge_take_screenshot(void) {
    notify("screenshot.take", add_nothing, NULL);
}

// Toolbar Stream button: the Go core starts or stops the live video stream
// and answers with stream.state either way.
void core_bridge_toggle_stream(void) {
    notify("stream.toggle", add_nothing, NULL);
}

// ── the IO dialog's questions ───────────────────────────────────────────────

typedef struct {
    CoreBridgeIOReply reply;
    gpointer data;
} IORequest;

// The questions still waiting for their io.reply, by id. Main thread only.
static GHashTable *io_requests = NULL;
static gint64 io_request_seq = 0;

void core_bridge_io_request(const char *op, JsonObject *params, CoreBridgeIOReply reply, gpointer data) {
    if (!io_requests)
        io_requests = g_hash_table_new_full(g_direct_hash, g_direct_equal, NULL, g_free);
    gint64 id = ++io_request_seq;
    IORequest *req = g_new0(IORequest, 1);
    req->reply = reply;
    req->data = data;
    g_hash_table_insert(io_requests, GINT_TO_POINTER((gint)id), req);

    if (!params) params = json_object_new();
    json_object_set_int_member(params, "id", id);
    json_object_set_string_member(params, "op", op);
    JsonObject *root = json_object_new();
    json_object_set_string_member(root, "jsonrpc", "2.0");
    json_object_set_string_member(root, "method", "io.request");
    json_object_set_object_member(root, "params", params);

    JsonNode *node = json_node_new(JSON_NODE_OBJECT);
    json_node_take_object(node, root);
    JsonGenerator *gen = json_generator_new();
    json_generator_set_root(gen, node);
    gchar *json = json_generator_to_data(gen, NULL);
    write_line(json);
    g_free(json);
    g_object_unref(gen);
    json_node_unref(node);
}

static void io_reply(JsonObject *params) {
    if (!params || !io_requests) return;
    gint id = (gint)json_object_get_int_member_with_default(params, "id", 0);
    IORequest *req = g_hash_table_lookup(io_requests, GINT_TO_POINTER(id));
    if (!req) return;
    CoreBridgeIOReply reply = req->reply;
    gpointer data = req->data;
    g_hash_table_remove(io_requests, GINT_TO_POINTER(id));
    const gchar *error = json_object_get_string_member_with_default(params, "error", NULL);
    if (reply) reply(params, error, data);
}

// ── dispatch (main thread) ──────────────────────────────────────────────────

static double member_double(JsonObject *obj, const char *name, double fallback) {
    if (!obj || !json_object_has_member(obj, name)) return fallback;
    return json_object_get_double_member_with_default(obj, name, fallback);
}

static void dispatch(JsonObject *msg) {
    const gchar *method = NULL;
    if (json_object_has_member(msg, "method"))
        method = json_object_get_string_member_with_default(msg, "method", NULL);
    if (!method) return;

    JsonObject *params = NULL;
    if (json_object_has_member(msg, "params")) {
        JsonNode *p = json_object_get_member(msg, "params");
        if (JSON_NODE_HOLDS_OBJECT(p)) params = json_node_get_object(p);
    }

    const gchar *id = NULL;
    if (json_object_has_member(msg, "id"))
        id = json_object_get_string_member_with_default(msg, "id", NULL);

    if (g_str_equal(method, "session.state")) {
        gboolean executing = params &&
            json_object_get_boolean_member_with_default(params, "executing", FALSE);
        app_set_executing(executing);

    } else if (g_str_equal(method, "mcp.state")) {
        gboolean active = params &&
            json_object_get_boolean_member_with_default(params, "active", FALSE);
        // Park the cursor at its home position so it is visible the moment a
        // client takes hold, rather than sitting on the top-left corner where it
        // reads as "no cursor at all" — and start the overlay there too, so it
        // does not sit at a stale spot until the client's first move.
        if (active) {
            mouse_reset_cursor();
            content_view_reset_anim();
        }

    } else if (g_str_equal(method, "server.state")) {
        gboolean running = params &&
            json_object_get_boolean_member_with_default(params, "running", FALSE);
        const gchar *url = params
            ? json_object_get_string_member_with_default(params, "url", NULL)
            : NULL;
        app_set_server_url(running ? url : NULL);

    } else if (g_str_equal(method, "stream.state")) {
        gboolean streaming = params &&
            json_object_get_boolean_member_with_default(params, "streaming", FALSE);
        const gchar *url = params
            ? json_object_get_string_member_with_default(params, "url", NULL)
            : NULL;
        app_set_stream_url(streaming ? url : NULL);

    } else if (g_str_equal(method, "screenshot.capture")) {
        if (!id) return;
        gboolean with_cursor = params
            ? json_object_get_boolean_member_with_default(params, "withCursor", TRUE)
            : TRUE;
        gboolean has_crop = FALSE;
        double cx = 0, cy = 0, cw = 0, ch = 0;
        if (params && json_object_has_member(params, "crop")) {
            JsonNode *cn = json_object_get_member(params, "crop");
            if (JSON_NODE_HOLDS_OBJECT(cn)) {
                JsonObject *crop = json_node_get_object(cn);
                cx = member_double(crop, "x", 0);
                cy = member_double(crop, "y", 0);
                cw = member_double(crop, "width", 0);
                ch = member_double(crop, "height", 0);
                has_crop = TRUE;
            }
        }
        const gchar *format = params
            ? json_object_get_string_member_with_default(params, "format", "png")
            : "png";
        int max_width = (int)member_double(params, "maxWidth", 0);
        int quality = (int)member_double(params, "quality", 0);
        // Absent means the caller wants Pob out of the picture — the agent's
        // capture, and what every capture was before the view page asked
        // otherwise.
        gboolean keep_window = params
            ? json_object_get_boolean_member_with_default(params, "keepWindow", FALSE)
            : FALSE;
        screenshot_handle_capture(id, with_cursor, has_crop, cx, cy, cw, ch,
                                  format, max_width, quality, keep_window);

    } else if (g_str_equal(method, "frames.channel")) {
        int port = (int)member_double(params, "port", 0);
        const gchar *token = params
            ? json_object_get_string_member_with_default(params, "token", NULL)
            : NULL;
        if (port > 0 && token) frame_channel_connect(port, token);

    } else if (g_str_equal(method, "cursor.reset")) {
        if (!id) return;
        mouse_reset_cursor();
        core_bridge_respond_position(id);

    } else if (g_str_equal(method, "cursor.move")) {
        if (!id) return;
        mouse_move_by(member_double(params, "dx", 0), member_double(params, "dy", 0));
        core_bridge_respond_position(id);

    } else if (g_str_equal(method, "mouse.click")) {
        if (id) mouse_enqueue_job(MOUSE_JOB_CLICK, id, 0, 0, NULL);

    } else if (g_str_equal(method, "mouse.rightClick")) {
        if (id) mouse_enqueue_job(MOUSE_JOB_RIGHT_CLICK, id, 0, 0, NULL);

    } else if (g_str_equal(method, "mouse.doubleClick")) {
        if (id) mouse_enqueue_job(MOUSE_JOB_DOUBLE_CLICK, id, 0, 0, NULL);

    } else if (g_str_equal(method, "mouse.drag")) {
        // Hold and stay ride in the job's text, as "hold,stay" in ms.
        if (id) {
            gchar *timing = g_strdup_printf("%d,%d",
                                            (int)member_double(params, "hold", 50),
                                            (int)member_double(params, "stay", 0));
            mouse_enqueue_job(MOUSE_JOB_DRAG, id,
                              member_double(params, "dx", 0),
                              member_double(params, "dy", 0), timing);
            g_free(timing);
        }

    } else if (g_str_equal(method, "mouse.dragPath")) {
        const gchar *path = params
            ? json_object_get_string_member_with_default(params, "path", "")
            : "";
        if (id) mouse_enqueue_job(MOUSE_JOB_DRAG_PATH, id, 0, 0, path);

    } else if (g_str_equal(method, "mouse.scroll")) {
        if (id) mouse_enqueue_job(MOUSE_JOB_SCROLL, id,
                                  member_double(params, "dx", 0),
                                  member_double(params, "dy", 0), NULL);

    } else if (g_str_equal(method, "keyboard.type")) {
        const gchar *text = params
            ? json_object_get_string_member_with_default(params, "text", "")
            : "";
        if (id) mouse_enqueue_job(MOUSE_JOB_TYPE, id, 0, 0, text);

    } else if (g_str_equal(method, "keyboard.keyPress")) {
        const gchar *key = params
            ? json_object_get_string_member_with_default(params, "key", "")
            : "";
        if (id) mouse_enqueue_job(MOUSE_JOB_KEY_PRESS, id, 0, 0, key);

    } else if (g_str_equal(method, "app.launch")) {
        if (!id) return;
        launch_service_handle(id,
            params ? json_object_get_string_member_with_default(params, "target", "") : "",
            (int)member_double(params, "gap", 0));

    } else if (g_str_equal(method, "ui.flash")) {
        content_view_flash();
        if (id) core_bridge_respond_empty(id);

    // The toolbar Screenshot button's capture, saved; put on the clipboard so
    // it pastes straight away. Never sent for a macro's takeScreenshot().
    } else if (g_str_equal(method, "ui.copyImage")) {
        const gchar *path = params
            ? json_object_get_string_member_with_default(params, "path", "")
            : "";
        GError *err = NULL;
        GdkPixbuf *pixbuf = gdk_pixbuf_new_from_file(path, &err);
        if (pixbuf) {
            GtkClipboard *cb = gtk_clipboard_get(GDK_SELECTION_CLIPBOARD);
            gtk_clipboard_set_image(cb, pixbuf);
            gtk_clipboard_store(cb);
            g_object_unref(pixbuf);
        } else {
            app_logger_error("Screenshot: could not read %s to copy it: %s", path, err ? err->message : "?");
            g_clear_error(&err);
        }
        if (id) core_bridge_respond_empty(id);

    // The three the `pob` CLI sets. Each does what the toolbar button does; the
    // reply says only that this shell knows the method, which is the answer the
    // terminal is waiting on — an older shell falls through to the error below.
    } else if (g_str_equal(method, "ui.lock")) {
        app_set_locked(params && json_object_get_boolean_member_with_default(params, "locked", FALSE));
        if (id) core_bridge_respond_empty(id);

    } else if (g_str_equal(method, "ui.clickThrough")) {
        app_set_click_through(params && json_object_get_boolean_member_with_default(params, "enabled", FALSE));
        if (id) core_bridge_respond_empty(id);

    } else if (g_str_equal(method, "ui.record")) {
        app_set_recording(params && json_object_get_boolean_member_with_default(params, "recording", FALSE));
        if (id) core_bridge_respond_empty(id);

    // Where the frame comes from and the clicks go, as the core has it now:
    // what the IO button is tinted by, and what the IO dialog's pictures are of.
    } else if (g_str_equal(method, "io.state")) {
        const gchar *mode = params
            ? json_object_get_string_member_with_default(params, "mode", "local")
            : "local";
        const gchar *label = params
            ? json_object_get_string_member_with_default(params, "label", "")
            : "";
        app_set_io_state(mode, label);
        io_dialog_mode_changed(mode);

    } else if (g_str_equal(method, "io.reply")) {
        io_reply(params);

    // The rest of the toolbar, for the menu page.
    } else if (g_str_equal(method, "ui.fullscreen")) {
        app_set_fullscreen(params && json_object_get_boolean_member_with_default(params, "on", FALSE));
        if (id) core_bridge_respond_empty(id);

    } else if (g_str_equal(method, "ui.menuHidden")) {
        app_set_menu_hidden(params && json_object_get_boolean_member_with_default(params, "hidden", FALSE));
        if (id) core_bridge_respond_empty(id);

    } else if (g_str_equal(method, "ui.target")) {
        app_set_targeting(params && json_object_get_boolean_member_with_default(params, "on", FALSE));
        if (id) core_bridge_respond_empty(id);

    } else if (g_str_equal(method, "ui.crop")) {
        app_set_cropping(params && json_object_get_boolean_member_with_default(params, "on", FALSE));
        if (id) core_bridge_respond_empty(id);

    // The buttons that open something, pressed from somewhere else — the menu
    // page: a file or a folder, which is the settings service's to know, or
    // the IO dialog.
    } else if (g_str_equal(method, "ui.open")) {
        const gchar *what = params
            ? json_object_get_string_member_with_default(params, "what", "")
            : "";
        gboolean known = TRUE;
        if (g_str_equal(what, "io")) io_dialog_show();
        else if (g_str_equal(what, "settings")) settings_open_settings_file();
        else if (g_str_equal(what, "instance")) settings_open_instance_folder();
        else if (g_str_equal(what, "logs")) settings_open_logs_folder();
        else if (g_str_equal(what, "log")) settings_open_instance_log();
        else if (g_str_equal(what, "applog")) settings_open_app_log();
        else if (g_str_equal(what, "macro")) settings_open_macro_file();
        else known = FALSE;
        if (known) {
            if (id) core_bridge_respond_empty(id);
        } else if (id) {
            gchar *msg_text = g_strdup_printf("nothing to open called %s", what);
            core_bridge_respond_error(id, msg_text);
            g_free(msg_text);
        }

    } else if (g_str_equal(method, "ui.alert")) {
        const gchar *title = params
            ? json_object_get_string_member_with_default(params, "title", "Pob")
            : "Pob";
        const gchar *message = params
            ? json_object_get_string_member_with_default(params, "message", "")
            : "";
        app_show_alert_dialog(title, message);
        if (id) core_bridge_respond_empty(id);

    } else {
        if (id) {
            gchar *msg_text = g_strdup_printf("Unknown method: %s", method);
            core_bridge_respond_error(id, msg_text);
            g_free(msg_text);
        }
    }
}

// ── reading ─────────────────────────────────────────────────────────────────

static gboolean on_stdout(GIOChannel *channel, GIOCondition cond, gpointer data) {
    (void)data;
    if (cond & G_IO_IN) {
        for (;;) {
            gchar *line = NULL;
            gsize len = 0;
            GIOStatus status = g_io_channel_read_line(channel, &line, &len, NULL, NULL);
            if (status != G_IO_STATUS_NORMAL || !line) {
                g_free(line);
                if (status == G_IO_STATUS_EOF) return FALSE;
                break; // AGAIN: wait for more data
            }
            JsonParser *parser = json_parser_new();
            if (json_parser_load_from_data(parser, line, (gssize)len, NULL)) {
                JsonNode *root = json_parser_get_root(parser);
                if (root && JSON_NODE_HOLDS_OBJECT(root))
                    dispatch(json_node_get_object(root));
            }
            g_object_unref(parser);
            g_free(line);
        }
    }
    if (cond & (G_IO_HUP | G_IO_ERR)) return FALSE;
    return TRUE;
}

static void on_child_exit(GPid pid, gint status, gpointer data) {
    (void)status;
    (void)data;
    app_logger_event("CoreBridge: pob-core exited");
    g_spawn_close_pid(pid);
    core_pid = 0;
    app_set_executing(FALSE);
}

// ── lifecycle ───────────────────────────────────────────────────────────────

// Packaged install: pob-core sits next to the shell binary.
// Dev workflow: walk up from the shell binary towards the repository root
// and use <root>/core/bin/pob-core built by the dev scripts.
static gchar *locate_core_binary(void) {
    gchar *self = g_file_read_link("/proc/self/exe", NULL);
    if (!self) return NULL;

    gchar *dir = g_path_get_dirname(self);
    g_free(self);

    gchar *bundled = g_build_filename(dir, "pob-core", NULL);
    if (g_file_test(bundled, G_FILE_TEST_IS_EXECUTABLE)) {
        g_free(dir);
        return bundled;
    }
    g_free(bundled);

    for (int i = 0; i < 6; i++) {
        gchar *candidate = g_build_filename(dir, "core", "bin", "pob-core", NULL);
        if (g_file_test(candidate, G_FILE_TEST_IS_EXECUTABLE)) {
            g_free(dir);
            return candidate;
        }
        g_free(candidate);
        gchar *parent = g_path_get_dirname(dir);
        g_free(dir);
        dir = parent;
    }
    g_free(dir);
    return NULL;
}

void core_bridge_start(void) {
    const char *root = settings_project_root();
    gchar *binary = locate_core_binary();
    if (!binary) {
        app_logger_error("CoreBridge: pob-core binary not found — run ./linux-x11/setup.sh");
        return;
    }

    gchar *argv[] = {binary, "--root", (gchar *)root,
                     "--instance", (gchar *)settings_instance_id(), NULL};
    gint child_stdin = -1, child_stdout = -1;
    GError *error = NULL;
    gboolean ok = g_spawn_async_with_pipes(
        root, argv, NULL, G_SPAWN_DO_NOT_REAP_CHILD, NULL, NULL, &core_pid,
        &child_stdin, &child_stdout, NULL, &error);

    if (!ok) {
        app_logger_error("CoreBridge: failed to start pob-core: %s",
                         error ? error->message : "unknown error");
        g_clear_error(&error);
        g_free(binary);
        return;
    }

    stdin_fd = child_stdin;
    stdout_channel = g_io_channel_unix_new(child_stdout);
    g_io_channel_set_encoding(stdout_channel, NULL, NULL);
    g_io_channel_set_flags(stdout_channel, G_IO_FLAG_NONBLOCK, NULL);
    stdout_watch = g_io_add_watch(stdout_channel, G_IO_IN | G_IO_HUP | G_IO_ERR,
                                  on_stdout, NULL);
    child_watch = g_child_watch_add(core_pid, on_child_exit, NULL);

    app_logger_event("CoreBridge: pob-core started (%s)", binary);
    g_free(binary);

    // What the IO button is tinted by. The core says it whenever it changes,
    // but the first time can be before anybody here was listening.
    notify("io.query", add_nothing, NULL);
}

void core_bridge_stop(void) {
    if (stdout_watch) {
        g_source_remove(stdout_watch);
        stdout_watch = 0;
    }
    if (child_watch) {
        g_source_remove(child_watch);
        child_watch = 0;
    }
    if (stdout_channel) {
        g_io_channel_shutdown(stdout_channel, FALSE, NULL);
        g_io_channel_unref(stdout_channel);
        stdout_channel = NULL;
    }
    g_mutex_lock(&write_mutex);
    if (stdin_fd >= 0) {
        close(stdin_fd); // core exits on stdin EOF
        stdin_fd = -1;
    }
    g_mutex_unlock(&write_mutex);
    core_pid = 0;
}
