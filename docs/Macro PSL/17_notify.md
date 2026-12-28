notify
======

`notify(target, message)` sends a notification to a server:

```
once (:: a new message is on screen ::) {
    notify("gift", "new message in the chat window")
}
```

It is how a macro says something to somebody who is not at the machine. The server is a
[gift](https://github.com/lhypds/gift) hooks server, which puts the notification at the top of its
dashboard and pushes it on to the phones registered with it.


The target
----------

The first argument names a server in [`settings.json`](../Pob/06_Settings.md), under `notify`:

```json
"notify": {
  "gift": "http://gcc3.com:3999/notify",
  "home": "10.0.0.2:3999"
}
```

Each value is the URL of a gift server's `POST /notify`. One written without a path is the server
itself and gets `/notify`; one written without a scheme is `http`. The macro holds the name and the
machine holds the address, so the same file notifies whichever server the machine it runs on has
called `gift`.


The message
-----------

One string. Its first line is the notification's title — at most 200 characters — and a message of
more than one line is sent whole underneath it, up to 4000. The sender is given as `pob`. A slot can
write it:

```
notify("gift", :: one line saying what the error dialog says ::)
```


When it fails
-------------

A name that is not in `settings.json`, a server that does not answer within ten seconds and one that
answers with anything but a `2xx` are all a step that ends `failed`, with the reason in the log. The
replay carries on at the next statement either way — see
[When something is wrong](12_When%20something%20is%20wrong.md).


See also
--------

- [Settings](../Pob/06_Settings.md) — `notify`, where the servers are named
- [run](14_run.md) — the other way out of the window, for anything a command line can do
- [diff](16_diff.md) — noticing that something changed without asking a model
