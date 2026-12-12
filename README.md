# stremio-jellyfin

A single-binary bridge that turns Stremio/Cinemeta catalogs into a Jellyfin
library, with a local web UI and a daily sync.

The binary contains the HTTP bridge, the catalog importer, the scheduler and
the web UI. It has no Python, Node or Docker dependency.

## What it does

1. Reads Cinemeta catalogs (Popular, Featured, yearly releases).
2. Writes `.strm` files and metadata into a media folder.
3. Jellyfin scans that folder as a normal Movies/Shows library.
4. When a client plays an item, Jellyfin requests the bridge.
5. The bridge asks Torrentio for a stream, resolves it through Real-Debrid and
   returns a `302` to the direct download URL.

Real-Debrid resolves the torrent; the bridge never stores video files.

## Requirements

- A Jellyfin server (10.9+ recommended).
- A Real-Debrid account and API token.
- A machine that stays on, with the media folder visible to Jellyfin.
- The bridge URL must be reachable from the TV/phone and from Jellyfin, for
  example `http://192.168.1.50:8101` (not `localhost`).

## Quick start

Download the binary for your OS, or build it:

```bash
go build -o stremio-jellyfin ./cmd/stremio-jellyfin
```

Run it:

```bash
./stremio-jellyfin
```

Open the UI:

```
http://127.0.0.1:8101
```

Fill in:

- **Media folder** — e.g. `/Users/me/Media/Stremio` or `D:\Media\Stremio`.
- **Bridge URL** — LAN address of this machine and port, e.g.
  `http://192.168.1.50:8101`.
- **Jellyfin URL** — e.g. `http://127.0.0.1:8096`.
- **Jellyfin API key** — Jellyfin Dashboard → API Keys → create one.
- **Real-Debrid token** — https://real-debrid.com/apitoken.

Save, then press **Sync sada**.

In Jellyfin add two libraries:

- Movies → `<media folder>/Movies`
- Shows → `<media folder>/Shows`

The daily job runs at the configured time (default `04:15`) and refreshes the
Jellyfin library.

## Configuration

Default path:

- Linux: `~/.config/stremio-jellyfin/config.json`
- macOS: `~/Library/Application Support/stremio-jellyfin/config.json`
- Windows: `%APPDATA%\stremio-jellyfin\config.json`

Override it with `--config`. The file contains secrets; keep it `0600`.

Catalogs are in `movie_catalogs` / `series_catalogs`. Without additional
addons, use Cinemeta. Each entry has:

```json
{ "name": "2024", "addon": "https://v3-cinemeta.strem.io", "id": "year", "extra": "genre=2024" }
```

## Run as a service

The binary runs in the foreground. Use the OS service manager:

**Linux (systemd)**

```ini
[Unit]
Description=stremio-jellyfin
After=network-online.target

[Service]
User=media
ExecStart=/opt/stremio-jellyfin/stremio-jellyfin --config /etc/stremio-jellyfin/config.json
Restart=always

[Install]
WantedBy=multi-user.target
```

**Windows** — create a Scheduled Task with "Run whether user is logged on or
not", trigger "At startup", action the `.exe` with `--config`.

**macOS** — a LaunchAgent or LaunchDaemon with `RunAtLoad` and `KeepAlive`.

## Security

- Do not expose the UI or bridge directly to the internet without a reverse
  proxy and authentication.
- Set an **Admin password** in the UI if the machine is on a shared network.
- The bridge `/play/...` endpoints are intentionally public on the LAN; they
  only return Real-Debrid redirects and contain no credentials.
- Each user should use their own Real-Debrid token and their own Jellyfin
  instance.
- This project does not host or distribute media. You are responsible for the
  content you access and for complying with the terms of the services you use.

## Build and release

```bash
make test
make dist
```

`make dist` cross-compiles Linux, Windows and macOS binaries into `dist/` with
`CGO_ENABLED=0`.

## Status

MVP scope: Cinemeta catalogs, Jellyfin, Real-Debrid, subtitles via the
OpenSubtitles Stremio addon, images, daily sync. Plex and Emby are not used.

## License

MIT — see [LICENSE](LICENSE).
