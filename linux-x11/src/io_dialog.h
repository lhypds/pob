// The IO dialog: where this instance's frame comes from and where its clicks
// go — the window, another Pob, or a camera pointed at a screen and a pico-hid
// board behind it. The toolbar's IO button puts it up, modal, over the window;
// the macOS shell's twin is Sources/Views/IOSettingsView.swift.
//
// What it edits is the instance's io.json, which the Go core owns: the dialog
// reads it, writes it and asks for the camera's picture through
// core_bridge_io_request, and keeps nothing of its own. See docs/Pob/18_IO.md.
#ifndef POB_IO_DIALOG_H
#define POB_IO_DIALOG_H

// Puts the dialog up, or brings the one already up to the front.
void io_dialog_show(void);
// The core's io.state: the mode on the machine, which can change under the
// dialog (`pob io local` from a terminal). Does nothing while it is not up.
void io_dialog_mode_changed(const char *mode);

#endif
