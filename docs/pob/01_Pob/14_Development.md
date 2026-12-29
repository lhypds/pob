
Development
===========

Requirements: Go, plus the platform shell's toolchain — Xcode Command Line
Tools (Swift) on macOS, GTK 3 development libraries on Linux (see
[linux-x11/README.md](https://github.com/lhypds/pob/blob/master/linux-x11/README.md)), or the .NET 8 SDK on Windows
(see [win/README.md](https://github.com/lhypds/pob/blob/master/win/README.md)).

On macOS the Swift has to be 5.9 or newer — the tools version in
`macos/Package.swift` — which means Xcode 15 or its Command Line Tools, and so
macOS 13.5 or later. The same holds on an Intel Mac as on Apple Silicon; what
differs is that an Intel Mac is likelier to be on macOS 13, where
`xcode-select --install` stops at Xcode 14.3.1's Swift 5.8. With that Swift,
`swift build` fails before it reads the manifest, with xcrun unable to look up
`PlatformPath` from the Command Line Tools: the tools have no Platforms folder,
and SwiftPM 5.8 asks for one and gives up when it is not there. `setup.sh`
checks the version and says so. The way out is a newer toolchain: on macOS
13.5 – 13.x, "Command Line Tools for Xcode 15.2" from
[developer.apple.com/download/all](https://developer.apple.com/download/all/)
(or Xcode 15.2 itself, then `sudo xcode-select -s
/Applications/Xcode.app/Contents/Developer`); on 13.0 – 13.4, update macOS
first. Installing full Xcode 14.3.1 cures the xcrun error but not the Swift,
which still cannot read a 5.9 manifest. With a Swift 5.9 or later and only the
Command Line Tools, the build warns `could not determine XCTest paths` and
goes on; it is only tests that would need them.

```
./setup.sh      # detect your OS (recorded in the SYSTEM file), then
                # check toolchains and build core + that OS shell;
                # ./setup.sh linux-x11 forces a choice
./launch.sh     # build, pick the instance(s), run
./restart.sh    # rebuild and relaunch in the background (logs to ~/.pob/app.log);
                # on macOS: build, install, and bring back the instances that
                # were running (--debug for a quicker, this-Mac-only build)
./stop.sh       # stop the app and the core process
./build.sh      # release build (the dist/Pob folder a release zip is made of)
./install.sh    # build and install on this machine (--no-build to skip the build)
./uninstall.sh  # remove it again — ~/.pob is left alone
./keyboard.sh   # build and run Pob Keyboard (its own Go module, not built
                # by the scripts above)
```

`install.sh` puts the build where `get.sh` puts a release — on macOS `Pob.app`
in `/Applications` (`~/Applications` when that is not writable) with the CLI
linked into `/usr/local/bin` or `~/.local/bin`; on Linux it hands the tree to
`linux-x11/install.sh`, the installer that ships inside the zip, so a repo
install and a downloaded one are the same install. `--prefix` and `--bin`
override either destination. `uninstall.sh` is `install.sh --uninstall`, and
removes only a `pob` link that points into the install it is taking off.

The root scripts are dispatchers: `setup.sh` writes the detected OS (`macos` or
`linux-x11`, from `uname`; pass one as an argument to override, and it asks
only when `uname` is neither) to the `SYSTEM` file, and the others read it and forward to the
matching folder's script (`macos/*.sh` or `linux-x11/*.sh`), which can also
be run directly.

Windows has no bash to dispatch from, so it runs its own scripts directly —
`win\setup.ps1`, `win\launch.ps1`, `win\restart.ps1`, `win\stop.ps1`,
`win\build.ps1` — one per root script, doing the same job. The root
`setup.bat`, `build.bat`, `launch.bat`, `stop.bat` and `restart.bat` are thin wrappers that
run the matching `win\*.ps1` with `-ExecutionPolicy Bypass` and pass their
arguments through. `install.bat` and `uninstall.bat` wrap
`win\install.ps1` the same way — the second adds `-Uninstall` — so
`-InstallDir DIR` works on either.

On macOS a dev run and a built bundle are two different things to the
permission system. Posting mouse and keyboard events needs Accessibility, which
macOS grants per app identity: `./launch.sh` runs `macos/.build/*/Pob` as a child
of your terminal, so the events are attributed to the terminal app and borrow
its grant, while `Pob.app` is its own identity and needs its own — added by
hand, since nothing prompts for Accessibility.

macOS keeps that grant against the bundle's signature, so what
`macos/build.sh` signs with decides whether the next build still has it. It
takes a Developer ID when the keychain has one, then an Apple Development
certificate — the one Xcode makes for a signed-in Apple ID — and with either
the grant is kept against the certificate and the bundle ID: grant once, and
`./install.sh` after every change keeps working. `POB_SIGN_IDENTITY` names a
certificate outright. A release (`release.sh`) never takes the development
certificate, which is for this developer's machines only.

With neither, the bundle is ad-hoc signed, and an ad-hoc signature is the
binary's own hash, so every rebuild invalidates the grant: the toggle
stays on in the list while clicks stop working — and screenshots come back
black or empty the same way. After replacing an installed copy, reset both
services and grant them again:

```
tccutil reset Accessibility com.gcc3.pob
tccutil reset ScreenCapture com.gcc3.pob
tccutil reset All com.gcc3.pob            # or both at once, plus anything else
```

Reset with Pob quit, then reopen it: Screen Recording prompts again on the
first capture, Accessibility still has to be added by hand. Renaming the bundle
ID leaves the old identity's entries behind, pointing at an app that no longer
exists — `tccutil reset All com.gcc3.pob` clears them.


Release
-------

Update `VERSION`, then run `release.sh`. What it builds follows the
`SYSTEM` file:

- `SYSTEM=macos` (requires Docker running) — builds all shells:
  - `Pob-<version>-macos.zip` — the app bundle from `macos/build.sh`
    (`pob-core` embedded), universal: one build for Apple Silicon and Intel
    Macs alike; `get.sh` installs from this one
  - `Pob-<version>-macos.dmg` — the same folder as a disk image, with an
    `Applications` link to drag `Pob.app` onto
  - `Pob-<version>-linux-amd64.zip` and `Pob-<version>-linux-arm64.zip` —
    `pob` + `pob-core` side by side, built by `linux-x11/build_docker.sh`
    (Go core cross-compiled on the host, GTK shell compiled in a Debian
    container; override the list with `LINUX_ARCHS="amd64 arm64"`)
  - `Pob-<version>-windows-amd64.zip` and `Pob-<version>-windows-arm64.zip` —
    `Pob.exe` (self-contained) + `pob-core.exe` side by side, built by
    `win/build_docker.sh` (Go core cross-compiled on the host, WPF shell
    compiled in the .NET SDK container; override the list with
    `WIN_ARCHS="amd64 arm64"`)
- `SYSTEM=linux-*` — builds `Pob-<version>-linux-<arch>.zip` natively via
  `linux-x11/build.sh` for the host architecture only

All three zips unzip to the same `Pob/` folder: the shell app, `pob-core`
beside it, the `pob` CLI in `Helpers/`, a `README.txt` telling the person who
downloaded it how to install and use the `pob` command, and — on Linux and
Windows — the installer that does it (`install.sh` / `install.ps1`; macOS has
the app-menu item instead). See [CLI](#Pob:CLI).

The `README.txt` in each zip is `macos/README.txt`, `linux-x11/README.txt` or
`win/README.txt`, copied in at build time.

Every build compiles `VERSION` into what it produces — the App menu's About
box and the window title read that, not a file, because an installed copy has
no `VERSION` file at a path it can guess: macOS stamps `Info.plist`
(`CFBundleShortVersionString`), Linux compiles in `-DPOB_VERSION`, Windows
passes `-p:Version` to `dotnet publish`, and the `pob` CLI takes
`-ldflags -X main.version`. A build made without the stamp (a bare
`swift build`, `make`, or `dotnet build`) falls back to reading `VERSION` from
the checkout, so a dev run still shows the right number.


See also
--------

- [Architecture](#Pob:Architecture) — what each folder builds and how they talk
- [Pob Keyboard](#Pob:Keyboard) — the one component with its own toolchain needs
- [Windows VM](#Pob:VMWare) — where to *run* the Windows build when the only machine
  you have is a Mac: a Fusion guest, deployed to with `win/vm_deploy.sh`
