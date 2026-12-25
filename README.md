# Brawlhaus

Self-hosted, accountless matchmaking for **[Brawlback](https://github.com/Brawlback-Team)** —
Super Smash Bros. Brawl / Project+ rollback netplay using the official
`Brawlback-Dolphin` build.

Brawlhaus replaces Brawlback's hosted matchmaking service with a tiny lobby you
host yourself. No accounts, no sign-in, no traffic through anyone else's
infrastructure. Game traffic is direct peer-to-peer UDP through
`Brawlback-Dolphin`'s built-in GekkoNet rollback — Brawlhaus only handles
discovery and hole-punching, like the original server did.

> ⚠️ **Work in progress, built with AI.** Brawlhaus is an early, actively
> changing project — expect rough edges and breaking changes between releases.
> It was developed with heavy AI assistance (code, documentation and assets);
> read the source, test with people you trust, and use it at your own risk.

| | Brawlback's hosted service | Brawlhaus |
|---|---|---|
| Accounts | required | **none** |
| Finding players | automatic matchmaking queue | you share a join code |
| Lobby | WebSocket to their server | join code (`bbl1-…`) + small HTTP API |
| UDP rendezvous (NAT punch) | their server | embedded in the app, port 7331 (same Dolphin-side protocol) |
| Extras | friends/invites, chat, presence, moderation | none — join codes only |
| Game traffic | direct P2P UDP (GekkoNet) | unchanged — direct P2P UDP |

> **Not included:** the Dolphin emulator binary and any game files. You bring
> your own official `Brawlback-Dolphin` (shipped with the Brawlback Client),
> your Super Smash Bros. Brawl disc image, and the Project+ SD card if you play
> Project+.

## Features

- **Native desktop app** (Linux / Windows) — Play, Rendezvous, Settings and Debug tabs
- **Join codes** — the host shares one `bbl1-…` string; it carries the server
  address, the match id and the seat token
- **Rooms for 2–4 players** — pick the seat count when hosting; everyone shares one join code
- **Embedded rendezvous server** — start/stop it from the app; no second program
- **Setup checklist + onboarding** — detects your Brawlback Client, Dolphin,
  game files, SD image and Gecko codes from a folder you choose
- **File verification before launch** — both players compare a fingerprint of
  their game assets *and* timing settings (frame boundary, input delay); a
  mismatch is blocked with a clear message instead of a desync
- **Dolphin build parity warning** — warns in the lobby when players'
  Dolphin builds differ
- **Offline launch** — boot the active game single-player from the same settings
- **Actionable error messages** — known netplay failures come with next steps
- **In-app diagnostics** — collapsible Dolphin log with copy button, log
  folders, stray-instance cleanup

## Requirements

- **Linux** (x86-64, FUSE optional — AppImages are self-extracted) or
  **Windows 10/11** (x64)
- The official **Brawlback Client** install (provides `Brawlback-Dolphin`,
  the `Launcher/*.dol` files, game configs and Gecko codes)
- **Super Smash Bros. Brawl** disc image (any region, clean dump)
- For Project+: the netplay-ready **Project+ SD card image** (`sd.raw`), from the
  [Project+ releases page](https://github.com/Project-Plus-Development-Team/PPlusReleases/releases)
  — the Brawlback Client does not ship this one (the vBrawl SD image does come
  with the client)

> **Every player must run the same official Brawlback-Dolphin build** — the
> netplay handshake rejects mismatched builds, and Brawlhaus warns you in the
> lobby if it detects a difference.

## Download & install

Grab the assets from the Releases page:

| File | Platform |
|---|---|
| `Brawlhaus-1.1.0-x86_64.AppImage` | Linux — `chmod +x` and run |
| `brawlhaus-1.1.0-linux-portable.tar.gz` | Linux fallback (no AppImage/FUSE) — unpack, run `brawlhaus` |
| `brawlhaus-1.1.0-windows-setup.exe` | Windows — run the installer |
| `SHA256SUMS` | Checksums for all of the above |

## Quick start

1. **First launch** shows an onboarding dialog. Click **Choose Brawlback folder…**
   and pick your Brawlback Client directory (the one containing `Dolphin/` and
   `GameConfigs/`). Brawlhaus fills in the Dolphin executable, user folder,
   game launcher, SD image, Brawl ISO and Gecko codes it finds there. Everything
   can also be set by hand in **Settings** — **Detect in folder…** fills empty or
   stale paths from whatever folder you choose.
2. The **Play** tab's Setup card turns into a single ✓ **Setup complete** row
   when all items are valid. Hosting and launching are disabled until then.
3. Want to test alone? **Launch offline** boots the selected game in Dolphin
   with your settings, no lobby involved.

## Playing with friends (2–4 players)

**Host:**

1. **Rendezvous tab → Start rendezvous.** On your router, forward **TCP + UDP
   port 7331** to this computer (the tab shows its local address). If the
   router and your PC are on the same network, the app detects your public IP
   automatically; otherwise set it under **Settings → Public IP (advanced)**.
2. **Settings → Rendezvous address** must be an address your friends can reach —
   your WAN IP, or a DDNS hostname if you have one (recommended: WAN IPs change,
   and every code you shared carries the old one).
3. **Play → Players**: pick 2, 3 or 4 players, then **Host a room** and share
   the join code. Everyone uses the same code — each guest is seated in order
   (host is seat 1; guests take seats 2, 3, 4).
4. When **every seat has joined** (the status line shows `players X/Y`), all
   players press **Launch Dolphin**.

**Guests:**

1. Paste the join code into **Play → Join someone's room → Join**.
2. Press **Launch Dolphin** when the host says go. (Every player must press it.)

The lobby shows seat names, Dolphin-build parity, asset-fingerprint warnings
and live status. No port forwarding is needed on guest machines. Game
connections are direct and full-mesh — each computer talks straight to every
other one; the rendezvous server only introduces them.

**NAT note:** hole-punching needs a normal home NAT; strict/symmetric NATs or
CGNAT can prevent a direct connection. There is no relay/TURN fallback.

## Settings explained

| Field | What it is |
|---|---|
| Rendezvous address | Where your lobby lives — in join codes and contacted when you host. Your WAN IP or DDNS name. |
| Public IP (advanced) | Only used by the embedded rendezvous server to rewrite LAN punch addresses to your public IP when the server is behind your own router. Auto-detected when blank. |
| Dolphin executable | The official `brawlback-dolphin` (AppImage on Linux, `.exe` on Windows) |
| Dolphin user folder | That Dolphin's `User` directory |
| Game launcher (.dol) | The preset's launcher `.dol` (Netplay Launcher), booted by the managed ticket |
| SD image | The game's virtual SD card (`sd.raw` for Project+, `vBrawl_V4.raw` for vBrawl, which ships with the Brawlback Client) |
| Brawl base ISO | Super Smash Bros. Brawl disc image |
| Gecko codes ini | The game config's `codes.ini` |
| Video backend / aspect / resolution | Render settings written into the launch ticket |
| Input delay mode | `safe` / `normal` / `aggressive` (part of the session fingerprint) |

## Files & logs

- Config: `~/.config/Brawlhaus/config.json` (Linux),
  `%APPDATA%\Brawlhaus\config.json` (Windows). Older installs used a
  `BrawlbackLite` folder — it is migrated automatically on first start.
- Runtime/logs: `…/Brawlhaus/runtime/` (rendezvous log, per-match status,
  tickets). Dolphin's own log is in `<Dolphin user folder>/Logs/dolphin.log`.
- Both are one click away under **Debug → Logs**.

## Building from source

Go 1.24+ and a C toolchain (Fyne uses cgo/OpenGL).

```sh
# Linux
go build -o brawlhaus ./cmd/launcher
go build -o brawlhaus-server ./cmd/rendezvous

# Windows cross-build (mingw-w64)
CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc GOOS=windows GOARCH=amd64 \
  go build -ldflags "-s -w -H=windowsgui" -o Brawlhaus.exe ./cmd/launcher
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-s -w" \
  -o brawlhaus-server.exe ./cmd/rendezvous
```

The Windows `.exe` icon comes from `cmd/launcher/resource_windows_amd64.syso`
(generated with `windres` from `internal/gui/assets/icon.ico`).

Packaging (release artifacts):

```sh
# AppImage: build/appdir holds AppRun, brawlhaus.desktop, brawlhaus.png, usr/bin/*
appimagetool --appimage-extract-and-run build/appdir Brawlhaus-1.1.0-x86_64.AppImage
# Windows installer: makensis build/nsis/installer.nsi (needs NSIS; binaries in build/bin/)
# Portable: tar -czf brawlhaus-1.1.0-linux-portable.tar.gz brawlhaus/{brawlhaus,brawlhaus-server,README.md}
```

Tests: `go test ./...` (six packages: fingerprint, joincode, launcher, rendezvous,
ticket, gui helpers).

## Repository layout

```
cmd/launcher/      desktop app (Fyne GUI by default, `-web` legacy browser UI)
cmd/rendezvous/    standalone rendezvous server binary
internal/
  gui/             native Fyne interface, theme, icon, native file pickers
  launcher/        config, lobby client, ticket build, launch, rendezvous manager,
                   auto-detect, health checks, cleanup, offline launch
  rendezvous/      UDP rendezvous + lobby HTTP server (embedded and standalone)
  ticket/          Brawlback managed launch ticket builder + upstream-compatible validator
  fingerprint/     session asset fingerprint
  joincode/        bbl1-… join code encode/decode + validation
build/             packaging assets (AppImage appdir, NSIS script, icons)
```

## Honest limitations

- Rooms support 2–4 players; 2-player rooms are the most thoroughly tested path, 3–4 player rooms are newer.
- Hole-punching has no relay/TURN fallback (strict NATs / CGNAT cannot connect).
- No matchmaking queue, friend list/invites, chat, presence or moderation —
  the official hosted service has these; Brawlhaus rooms are joined by code.
- The session fingerprint hashes sampled file contents, whereas the official
  client checks the Project+ SD against a bundled known-hash manifest and
  hashes game manifests — same idea (identical across peers, different for
  different assets), coarser granularity.
- Lobby HTTP/UDP is not TLS-encrypted; join codes are bearer secrets.
- The rendezvous server is in-memory only; restarting it drops open rooms.

## Compatibility notes

- Launcher ↔ launcher: all players should run the **same Brawlhaus version**
  and the **same official Brawlback-Dolphin build**. 4-player rooms require
  every player on 1.1.0 or newer (older launchers always host 2 seats).
- Launcher ↔ rendezvous server: Brawlhaus speaks to the rendezvous server built
  into the same version (the host runs it, or a friend/VPS can via
  `brawlhaus-server -listen :7331`).
- Join codes are bearer secrets (whoever holds the code can take the free
  seat). For internet play over an untrusted network, prefer your own DDNS/VPN;
  for LAN or trusted friends it is fine as is.

## License

GNU General Public License v3.0 — see [LICENSE](LICENSE).

Credits: [Brawlback Team](https://github.com/Brawlback-Team) for
`Brawlback-Dolphin` and `GekkoNet`; the Project+ team; the Dolphin Emulator
project. Brawlhaus is an unofficial companion and is not affiliated with
Nintendo.
