# girsi

Twitch-focused IRC client in Go (see `001-implementation-plan.md`). Current state: full-screen TUI and line-mode CLI (M0–M5).

## Quick start

```powershell
$env:GIRSI_TOKEN = 'oauth:...'   # user token with chat:read chat:edit
go run ./cmd/girsi -nick your_login -join some_channel
```

Type text to chat in the current window. Keys: `Ctrl+N`/`Ctrl+P` or `Alt+←/→` cycle windows, `Alt+1..9` jump, `PgUp/PgDn` (or `Ctrl+U/D`) scroll, `↑/↓` input history, `Ctrl+C` quit. `/win N`, `/win #channel` switch windows; `/help` lists commands. Use `-plain` for a line-mode client (pipes/logging).

## Config

Default location: `%APPDATA%\girsi\config.toml` (Windows) / `~/.config/girsi/config.toml`. Override with `-config`.

```toml
log_dir = "C:/Users/me/girsi-logs"   # optional; omit to disable logging

[chatnets.twitch]
nick = "your_login"
autoconnect = true
channels = ["#channel_a", "channel_b"]
# address  = "irc.chat.twitch.tv:6697"   # default
# tls      = true                        # default
# token_env = "GIRSI_TOKEN"              # default; avoid putting `token` in the file
```
