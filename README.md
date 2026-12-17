# girsi

Twitch-focused IRC client in Go (see `001-implementation-plan.md`). Current state: full-screen TUI, line-mode CLI and web UI (M0–M7).

## Build

`pwsh .\build.ps1 -Version 0.1.0` runs vet and tests, then writes static binaries to `dist\girsi_{windows,linux}_amd64\`. `girsi -version` prints the version. Windows is the primary target; the Linux binary is cross-compiled and only smoke-tested (`-version` under WSL), not tested against Twitch.

Twitch removed IRC moderation commands (`/ban`, `/timeout`, ...); they are not implemented and await Helix API support.

## Quick start

```powershell
$env:GIRSI_TOKEN = 'oauth:...'   # user token with chat:read chat:edit
go run ./cmd/girsi -nick your_login -join some_channel
```

Type text to chat in the current window. Keys: `Ctrl+N`/`Ctrl+P` or `Alt+←/→` cycle windows, `Alt+1..9` jump, `PgUp/PgDn` (or `Ctrl+U/D`) scroll, `↑/↓` input history, `Tab`/`Shift+Tab` complete commands, chatnets, setting keys, `#channels` and nicks (cycles; at the start of a message a nick gets `: `), `Alt+W` leave the channel, `Ctrl+C` quit. `/win N`, `/win #channel` switch windows; `/help` lists commands. Use `-plain` for a line-mode client (pipes/logging).

## Web UI

```powershell
go run ./cmd/girsi ui -nick your_login -join some_channel   # or use the config file
```

Prints `http://127.0.0.1:<port>/?t=<token>`; open it once to get a session cookie. The server listens on loopback only (`-listen` must be a loopback IP), checks `Host`/`Origin`, and the token changes on every start. Same commands as the TUI; `Alt+1..9` switches windows. Emotes load from Twitch's CDN.

## Config

Default location: `%APPDATA%\girsi\config.toml` (Windows) / `~/.config/girsi/config.toml`. Override with `-config`. The file is created with a default `twitch` chatnet on first start. It is TOML, written with owner-only permissions; the OAuth token is stored in it **in plain text**.

View and edit it from anywhere:

| Where | How |
|---|---|
| CLI | `girsi config` (show), `girsi config set twitch.nick mylogin`, `girsi config token` (hidden prompt or stdin), `girsi config setup` (interactive) |
| TUI / plain / web console | `/config`, `/set nick mylogin`, `/set channels a,b`, `/token oauth:...` |
| Web UI | `⚙ settings` button (opens automatically when nick or token is missing) |

Tokens are never displayed, only "set"/"not set". Once nick and token are present and `autoconnect` is on, setting them connects immediately. Changes to nick/token/address need `/disconnect` + `/connect` on a live connection; `log_dir` needs a restart.

```toml
log_dir = "C:/Users/me/girsi-logs"   # optional; omit to disable logging

[chatnets.twitch]
nick = "your_login"
token = "..."                         # or leave empty and use token_env
autoconnect = true
channels = ["#channel_a", "channel_b"]
# address  = "irc.chat.twitch.tv:6697"   # default
# tls      = true                        # default
# token_env = "GIRSI_TOKEN"              # fallback env var when `token` is empty
```
