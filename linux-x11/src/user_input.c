// What counts is a press — a mouse button, a key, a turn of the wheel, which
// X reports as buttons 4 to 7. Moving the pointer does not: a nudged mouse is
// not someone taking the machine back, and the press that follows a move that
// was meant is on its way.
//
// The presses are read as XInput 2 raw events off the root window, which is
// the one place they can be had whatever window they are meant for and
// whoever has grabbed the pointer. Raw events also say which device they came
// from, and that is the whole of how a person is told from a program: every
// click and keystroke Pob synthesises — this instance's and any other's —
// goes through XTest, and the server delivers those as events from its own
// "XTEST" devices. Anything else is somebody's hand.
#include "user_input.h"

#include <string.h>

#include <X11/Xlib.h>
#include <X11/extensions/XInput2.h>
#include <glib-unix.h>
#include <glib.h>

#include "app_logger.h"
#include "core_bridge.h"

// As often as the core is told. It writes a time down and compares it against
// seconds, so this only has to be well inside that.
#define REPORT_EVERY_USEC (250 * 1000)

static Display *g_dpy = NULL;
static int g_xi_opcode = 0;
static guint g_watch = 0;
static gint64 g_last_report = 0;

// Which devices a person can be behind: device id → TRUE. A device missing
// from it is one of the server's own — a master, which is where the events of
// every slave end up and so says nothing about where one came from, or an
// XTEST device, which is a program.
static GHashTable *g_human = NULL;

static void load_devices(void) {
    g_hash_table_remove_all(g_human);
    int n = 0;
    XIDeviceInfo *devices = XIQueryDevice(g_dpy, XIAllDevices, &n);
    if (!devices) return;
    for (int i = 0; i < n; i++) {
        const XIDeviceInfo *d = &devices[i];
        if (d->use != XISlavePointer && d->use != XISlaveKeyboard && d->use != XIFloatingSlave) continue;
        if (d->name && strstr(d->name, "XTEST")) continue;
        g_hash_table_add(g_human, GINT_TO_POINTER(d->deviceid));
    }
    XIFreeDeviceInfo(devices);
}

static void report(void) {
    gint64 now = g_get_monotonic_time();
    if (g_last_report != 0 && now - g_last_report < REPORT_EVERY_USEC) return;
    g_last_report = now;
    core_bridge_user_input();
}

static gboolean on_readable(gint fd, GIOCondition condition, gpointer data) {
    (void)fd;
    (void)data;
    if (condition & (G_IO_HUP | G_IO_ERR)) {
        g_watch = 0;
        return G_SOURCE_REMOVE;
    }
    while (XPending(g_dpy) > 0) {
        XEvent ev;
        XNextEvent(g_dpy, &ev);
        if (ev.type != GenericEvent || ev.xcookie.extension != g_xi_opcode) continue;
        if (!XGetEventData(g_dpy, &ev.xcookie)) continue;
        switch (ev.xcookie.evtype) {
        case XI_HierarchyChanged:
            // A mouse plugged in, a keyboard taken out: the ids are handed
            // out again, so the list is read again.
            load_devices();
            break;
        case XI_RawButtonPress:
        case XI_RawKeyPress: {
            const XIRawEvent *raw = ev.xcookie.data;
            // The device the event started at. A server from before XInput
            // 2.1 leaves sourceid at zero and says only where it ended up.
            int source = raw->sourceid != 0 ? raw->sourceid : raw->deviceid;
            if (g_hash_table_contains(g_human, GINT_TO_POINTER(source))) report();
            break;
        }
        default:
            break;
        }
        XFreeEventData(g_dpy, &ev.xcookie);
    }
    return G_SOURCE_CONTINUE;
}

void user_input_init(void) {
    if (g_dpy) return;
    g_dpy = XOpenDisplay(NULL);
    if (!g_dpy) {
        app_logger_error("UserInput: cannot open the display");
        return;
    }
    int event = 0, error = 0;
    int major = 2, minor = 2;
    if (!XQueryExtension(g_dpy, "XInputExtension", &g_xi_opcode, &event, &error) ||
        XIQueryVersion(g_dpy, &major, &minor) != Success) {
        app_logger_error("UserInput: no XInput 2 — a macro will not stop when the mouse or keyboard is used");
        XCloseDisplay(g_dpy);
        g_dpy = NULL;
        return;
    }

    g_human = g_hash_table_new(g_direct_hash, g_direct_equal);
    load_devices();

    Window root = DefaultRootWindow(g_dpy);
    unsigned char raw_bits[XIMaskLen(XI_LASTEVENT)];
    unsigned char hierarchy_bits[XIMaskLen(XI_LASTEVENT)];
    memset(raw_bits, 0, sizeof raw_bits);
    memset(hierarchy_bits, 0, sizeof hierarchy_bits);
    XISetMask(raw_bits, XI_RawButtonPress);
    XISetMask(raw_bits, XI_RawKeyPress);
    XISetMask(hierarchy_bits, XI_HierarchyChanged);
    // Raw events are selected on the masters, where every slave's arrive, and
    // the hierarchy on all devices, which is the only way it can be asked for.
    XIEventMask masks[2] = {
        {.deviceid = XIAllMasterDevices, .mask_len = sizeof raw_bits, .mask = raw_bits},
        {.deviceid = XIAllDevices, .mask_len = sizeof hierarchy_bits, .mask = hierarchy_bits},
    };
    XISelectEvents(g_dpy, root, masks, 2);
    XFlush(g_dpy);

    g_watch = g_unix_fd_add(ConnectionNumber(g_dpy), G_IO_IN | G_IO_HUP | G_IO_ERR, on_readable, NULL);
}

void user_input_shutdown(void) {
    if (g_watch) {
        g_source_remove(g_watch);
        g_watch = 0;
    }
    if (g_human) {
        g_hash_table_destroy(g_human);
        g_human = NULL;
    }
    if (g_dpy) {
        XCloseDisplay(g_dpy);
        g_dpy = NULL;
    }
}
