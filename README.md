# connmantui

A tiny terminal UI wrapping `connmanctl`.

## Build & run

```sh
go build -o connmantui .
./connmantui
```

`connmanctl` must be in your `PATH` and you need permission to talk to ConnMan
on the system bus (usually root, or the `netdev` group / a polkit rule).

## Keys

| Key | Action |
| --- | --- |
| `↑`/`↓` or `k`/`j` | Move selection |
| `enter` | Connect to the selected service (prompts for a passphrase on new protected WiFi networks) |
| `d` | Disconnect the selected service |
| `s` | Scan for WiFi networks |
| `w` | Toggle WiFi power |
| `e` | Toggle Ethernet power |
| `o` | Toggle offline mode |
| `r` | Refresh now (also refreshes every 3 seconds) |
| `q` or `ctrl+c` | Quit |

## Notes

- Services show `online`, `saved` (connected before) and `auto` (autoconnect) badges.
- Hidden WiFi networks are listed, but connecting to one needs its SSID, which
  this TUI does not prompt for. Use `connmanctl` directly for those.
- First-time passphrase connections are driven through `connmanctl`'s
  interactive agent in a pseudo-terminal; the passphrase is never stored by the TUI.
