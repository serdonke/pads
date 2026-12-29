# pads

Lists connected game controllers (driver, mode, rumble, battery) and anything else the
system mistakes for one. One static Go binary, no runtime dependencies.

    pads          list
    pads --json   list, machine-readable
    pads tray     live system tray icon

The icon is Breeze Dark's `input-gamepad` from KDE (LGPL), plus a status dot.

Build and install:

    CGO_ENABLED=0 go build -o ~/.local/bin/pads .
    cp pad-tray.service ~/.config/systemd/user/
    systemctl --user daemon-reload
    systemctl --user enable --now pad-tray
    systemctl --user restart pad-tray    # after a rebuild

## License

MIT, except `gamepad.png`, which is from KDE Breeze (LGPL).
