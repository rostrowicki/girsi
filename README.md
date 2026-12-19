![girsi](docs/assets/girsi-irc.png)

# girsi

Twitch-focused IRC client in Go. Current state: full-screen TUI, line-mode CLI and web UI (M0–M7).

![girsi](docs/assets/screens.png)

## Build

`pwsh .\build.ps1 -Version 0.1.0` runs vet and tests, then writes static binaries to `dist\girsi_{windows,linux}_amd64\`. `girsi -version` prints the version. Windows is the primary target; the Linux binary is cross-compiled and only smoke-tested (`-version` under WSL), not tested against Twitch.

Releases: GitHub Actions (`.github/workflows/ci.yml`) runs vet and tests on every push and pull request. Pushing a tag such as `v0.5.0` additionally builds `windows/amd64` (zip) and `linux/amd64` (tar.gz) binaries and publishes them with a `checksums.txt` as a GitHub release.

Twitch removed IRC moderation commands (`/ban`, `/timeout`, ...); they are not implemented and await Helix API support.

## Quick start

```powershell
$env:GIRSI_TOKEN = 'oauth:...'   # user token with chat:read chat:edit
go run ./cmd/girsi -nick your_login -join some_channel
```

Type text to chat in the current window. Keys: `Ctrl+N`/`Ctrl+P` or `Alt+←/→` cycle windows, `Alt+1..9` jump, `PgUp/PgDn` (or `Ctrl+U/D`) scroll, `↑/↓` input history, `Tab`/`Shift+Tab` complete commands, chatnets, setting keys, `#channels` and nicks (cycles; at the start of a message a nick gets `: `), `Alt+W` leave the channel, `Alt+N` toggle the member list (`/names` prints it), `Ctrl+C` quit. A mention of your nick rings the terminal bell. `/join` and `/part` update the saved channel list. Members come from Twitch's membership capability (only sent for smaller channels) plus everyone who chats. `/win N`, `/win #channel` switch windows; `/help` lists commands. Use `-plain` for a line-mode client (pipes/logging).

## Web UI

```powershell
go run ./cmd/girsi ui -nick your_login -join some_channel   # or use the config file
```

Prints `http://127.0.0.1:<port>/?t=<token>`; open it once to get a session cookie. The server listens on loopback only (`-listen` must be a loopback IP), checks `Host`/`Origin`, and the token changes on every start. Same commands as the TUI; `Alt+1..9` switches windows, `Alt+N` toggles the member list; a mention in a background tab raises a desktop notification (after you allow it) and a counter in the tab title. Emotes load from Twitch's CDN.

Point-and-click controls (all run the slash commands, so they need the matching Helix scopes; items are hidden unless you are a moderator/broadcaster in that channel, as reported by Twitch's `USERSTATE`, and a "Log in with more permissions…" entry appears when only the token scope is missing): **Chat ▾** (slow/followers/subscribers/emote-only/unique modes, clear chat) and **Channel ▾** (stream info, title, category, announcement, shoutout, raid) in the header; click any nickname in the log or member list for a user menu (mention, whisper, timeout presets, ban, unban, delete latest, shoutout, ignore); `×` on a tab parts the channel, `+ join channel` opens a prompt; settings has login buttons and a theme dropdown. URLs in messages are clickable. Deleted/purged messages are shown struck through (TUI too). `/ignore [nick]` and `/unignore nick` hide a chatter and persist per chatnet in the config (`ignore = [...]`).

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
theme = "ega-com-extended"           # optional colour theme (TUI and web): ega-com-extended or farmland-20; /theme lists, /theme NAME switches live

[chatnets.twitch]
nick = "your_login"
token = "..."                         # or leave empty and use token_env
autoconnect = true
channels = ["#channel_a", "channel_b"]
# address  = "irc.chat.twitch.tv:6697"   # default
# tls      = true                        # default
# token_env = "GIRSI_TOKEN"              # fallback env var when `token` is empty
# client_id / refresh_token / client_secret: written by `girsi auth login`, enable automatic refresh
```

### Token refresh (device-code login)

Twitch user tokens from a Public-type application (register at <https://dev.twitch.tv/console>) expire after a few hours and come with a single-use refresh token. Log in once:

```
girsi auth login -client-id <id>   # or /auth login in any UI after /set client_id <id>
girsi auth status                  # validate the stored token
girsi auth refresh                 # refresh now
```

`login` prints a verification URL and a code; authorise with the chatting account. With `client_id` and `refresh_token` stored, every connection attempt (including reconnects) validates the token and refreshes it when it is invalid or has under 10 minutes left; the rotated tokens are written back to the config immediately. A rejected refresh token stops reconnecting and asks for `/auth login`. `client_secret` is only needed for Confidential applications (set it manually with `config set`). Tokens without a refresh token (e.g. from third-party generators) keep working until they expire.

### Moderation (Helix)

Twitch removed the IRC moderation commands, so girsi calls the REST API. Log in once with the extra scopes (`girsi auth login -scopes mod`, or `/auth login mod`); you must be a moderator (or the broadcaster) of the channel.

| Command | Effect |
|---|---|
| `/ban nick [reason]` | permanent ban |
| `/timeout nick [duration] [reason]` | timeout, default 10m (`600`, `10m`, `2h`, `1d`, max 2w) |
| `/unban nick` (`/untimeout`) | lift a ban or timeout |
| `/delete nick` | delete that user's latest message in the window |
| `/clear` | clear chat |
| `/slow [secs\|off]`, `/followers [duration\|off]` | slow / followers-only mode |
| `/subscribers`, `/emoteonly`, `/uniquechat` `[on\|off]` | chat modes (no argument turns the mode on) |

Further commands need `girsi auth login -scopes full` (or `/auth login full`), which requests every scope girsi uses:

| Command | Effect |
|---|---|
| `/announce [primary\|blue\|green\|orange\|purple] text` | highlighted announcement |
| `/shoutout nick` | official shoutout |
| `/raid nick`, `/unraid` | start / cancel a raid (own channel only) |
| `/title [text]`, `/game [name]` | show or set the channel title / category (owner or editor) |
| `/w nick text` | whisper (Twitch restricts whispers to accounts with a verified phone) |
| `/stream [channel]` | live status: title, category, viewers, uptime (works with any token) |
