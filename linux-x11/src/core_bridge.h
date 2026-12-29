// Spawns and talks to the Go core (pob-core) over stdin/stdout using
// line-delimited JSON-RPC, mirroring the macOS CoreBridge. The Go side owns
// the agent loop, LLM calls, logs and the MCP server; this bridge answers
// its perception/operation requests (screenshot, mouse, keyboard, UI
// dialogs) and forwards user commands (run / stop / recording) the other way.
#ifndef POB_CORE_BRIDGE_H
#define POB_CORE_BRIDGE_H

#include <glib.h>
#include <json-glib/json-glib.h>

void core_bridge_start(void); // main thread, after the window is realized
void core_bridge_stop(void);

// Commands (shell -> Go notifications).
void core_bridge_run_macro(void);
void core_bridge_stop_execution(void);
void core_bridge_recording_changed(gboolean recording);
void core_bridge_take_screenshot(void);
// The person at the machine pressed something Pob did not synthesise: the
// core stops a macro that is operating this machine and writes the moment down
// for the other instances on it. See user_input.c.
void core_bridge_user_input(void);

// The toolbar's state, for /status and the menu page: what the toggles are, so
// a button pressed from a phone flips from where the window really is.
typedef struct {
    gboolean locked, click_through, fullscreen, menu_hidden;
    gboolean targeting, cropping, recording, has_macro;
    const char *io; // the IO mode: "local", or what the frame comes from
} CoreBridgeUIState;
void core_bridge_report_ui_state(const CoreBridgeUIState *state);
void core_bridge_toggle_stream(void);

// A question for the Go core from the IO dialog — its config, a camera picture,
// the list of cameras. `op` is one of config, set, devices, detect, probe, raw
// and frame (see ioShell.request in the core); `params` is what the op takes,
// or NULL, and is consumed. The answer comes back on the main thread: `reply`
// is the core's io.reply params, and `error` is non-NULL when it failed.
//
// This line only carries notifications from the shell, so the question is one
// with an id in it and the answer is a notification with the same id.
typedef void (*CoreBridgeIOReply)(JsonObject *reply, const char *error, gpointer data);
void core_bridge_io_request(const char *op, JsonObject *params, CoreBridgeIOReply reply, gpointer data);


// Thread-safe JSON-RPC responders, usable from the mouse worker thread.
void core_bridge_respond_position(const char *id); // {"x": .., "y": ..}
void core_bridge_respond_empty(const char *id);    // {}
// The fallback for a captured frame, used when the frame channel is not up:
// the picture as base64 on this line, with meta_json's whole-number members
// (the picture's size, and its source's) folded in beside it.
void core_bridge_respond_image(const char *id, const char *image_base64,
                               const char *meta_json);
// What came of a launch(): the application opened, and whether its window
// ended up in the frame.
void core_bridge_respond_launch(const char *id, const char *app, int pid,
                                gboolean fitted, const char *note);
void core_bridge_respond_error(const char *id, const char *message);

#endif
