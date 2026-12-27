// Tells the core when the person at the machine uses it.
//
// Every Pob instance on a machine clicks with its one pointer and types into
// its one focus, and so does the person sitting at it. They come first: the
// core stops a macro that is operating the machine when they take it back, and
// no instance starts operating until they have left it alone for a while
// (`user_idle` in settings.json). This is where that starts — a `user.input`
// notification for input Pob did not synthesise. The Linux counterpart of
// macos/Sources/Services/UserInputMonitor.swift.
#ifndef POB_USER_INPUT_H
#define POB_USER_INPUT_H

// Starts watching, on an X connection of its own. Without XInput 2 there is
// nothing to watch with, which is logged and otherwise changes nothing: the
// machine's lock still keeps the instances apart.
void user_input_init(void);
void user_input_shutdown(void);

#endif
