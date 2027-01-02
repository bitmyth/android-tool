# Android Toolbox

**English** · [简体中文](README.md)

A small local tool written in Go with a hand-rolled frontend. Through `adb` it lets you **collect, browse, pull, push and install** everything on an Android phone — all from the browser.

Frontend code (`web/static`) is kept completely separate from the Go code and is compiled into the binary with Go's `embed` package, so the result is **one self-contained file with no runtime assets** (the system only needs `adb` on `PATH`).

![Android Toolbox UI: device overview](demo.jpg)

*The overview page connected to a Xiaomi 14 Ultra (Android 16): model, battery, storage, memory, screen, uptime and system properties at a glance.*

## Features

| Module | What it does |
| --- | --- |
| Overview | Device model, Android version, all system properties, battery (level/temperature/voltage/charging state), storage usage, memory, screen size and density, uptime, CPU cores; one-click screenshot of whatever is on the phone screen; an incremental-sync panel that pulls only photos and videos newer than the last run (shows the sync points and how many files are waiting, can be reset) |
| SMS | Read every message (inbox / sent / all), search by number or content, export to CSV (Excel-friendly, with BOM) or JSON |
| Photos | Scan every image under DCIM, Pictures, Screenshots and Download; server-side thumbnail generation with disk cache; filter by album, full-screen preview with zoom and pan (switching to the previous/next photo shows a spinner with load progress, neighbours are prefetched, failures can be retried), full photo details (dimensions, file attributes, complete EXIF, GPS location with map links), drag-select with the mouse, infinite scroll at the bottom of the grid, delete one or many photos (a progress dialog like the pull one: current file, how many are done, stop any time), batch pull to the computer (original folder structure preserved), plus a floating action bar at the bottom once photos are selected ("N selected" / download to computer / delete / cancel) |
| Videos | List every video from the phone's media store (path, duration, resolution, size, folder; falls back to a directory scan when MediaStore is unavailable), filter by folder with totals (count, size, duration), infinite scroll, each card shows a real cover frame (fetched from the phone's media store thumbnail), rubber-band select with the mouse (Shift to add, Esc to undo), per-card checkboxes and select-all-on-page with a floating action bar (download / delete / cancel) for the selection, batch delete with the same progress dialog (MediaStore delete removes row and file together when the media id is known, otherwise `rm`), click a card to stream it right in the browser (seeking works because the server answers `Range` by reading only the needed bytes with `tail -c`), full metadata in the player, pull one or all videos to the computer (original folder structure preserved), and a graceful fallback with a download link for formats the browser cannot play (HEVC, MKV) |
| Files | Browse phone storage with breadcrumbs, download straight through the browser, upload / drag-and-drop push, create folders, delete, batch pull |
| Apps | Third-party / system / all package lists; app details (version name and code, minSdk/targetSdk, ABI, splits, signing scheme, installer, UID, install and update times, APK path and size, dataDir, running state, granted permissions); launch or force-stop an app; export a single APK, uninstall, install a local APK with live `adb install` output, and batch-extract the APKs of ticked apps (split APKs included, NDJSON progress) |
| Logs | Raw device logcat: six buffers (main / system / crash / events / radio / all; the kernel ring buffer needs root and is greyed out when unavailable), level filter (verbose through fatal), tag filter, client-side keyword filter, live streaming with pause/resume, auto-scroll, click a row to expand long messages, save as `.log`, clear a device buffer |
| Screen | Live mirror of the phone screen (first a `screencap` frame so the page paints immediately, then a realtime `screenrecord` H.264 stream transcoded to JPEG by the local ffmpeg; falls back to `screencap` polling when ffmpeg is unavailable), selectable mode / width / fps, live fps counter, full-window zoom and save-screenshot; drive the phone with mouse and keyboard — click = tap, drag = swipe, wheel = scroll, right click = back, middle click = home, typing = key events and ASCII text; the recorder panel on the right turns every action into an `adb shell` script in real time (adding `sleep` lines to keep the original rhythm), which can be saved under `data/recordings/`, downloaded as `.sh`, and replayed later; screen recording sits in the same button row as Start mirroring (start / stop / download MP4) and records with the phone's `screenrecord` (up to 180 s, pulled back to the computer on stop), with the last six clips listed under "Recent recordings" |
| Performance | Live performance panel: overall and per-core CPU usage (diffed from two `/proc/stat` samples), memory used/available, load 1/5/15, uptime, thermal status with eight temperature sensors, battery level/temperature/voltage/state, and the busiest processes (top 8 by %CPU/%MEM); auto refresh every 2 s |
| Storage | Folder size analysis: sizes of every child of the current folder with share bars, drill down by breadcrumb or row click, 60-second server-side cache with a manual rescan; only paths under `/sdcard` and `/storage` are allowed |
| Notifications | Notification centre: every notification in the shade (app, title, text, channel, time, ongoing/grouped), keyword filter, ongoing-only filter, 5-second auto refresh, unread count badge in the sidebar |
| Traffic | Network and traffic: per-interface (WiFi / mobile / VPN) up and down totals plus per-UID per-app traffic with share bars, sortable by total / download / upload (since boot) |
| Collect | One click archives system info, all SMS (JSON + CSV), photo manifest, app list, file tree and a summary report into a local folder |
| Devices | Switch between devices, connect over Wi-Fi debugging (`adb connect`), disconnect, send Home/Back/Power key events |

## Quick start

```bash
# Requires Go 1.22+ and Android platform-tools (adb)
go build -o bin/android-tool .
./bin/android-tool
```

It listens on `127.0.0.1:8765` by default and opens the browser; the data directory is `./data` (caches, exports and pulled files live there).

Flags:

```bash
./bin/android-tool -addr 127.0.0.1:8765   # listen address (localhost only by default — see Security)
./bin/android-tool -adb /path/to/adb      # explicit adb path
./bin/android-tool -data ./data           # data directory
./bin/android-tool -open=false            # do not open the browser
```

On the phone: Settings → Developer options → enable **USB debugging**, then accept the "Allow USB debugging?" dialog. For wireless debugging, run `adb tcpip 5555` once over USB, then use the "无线连接 / Wi-Fi connect" button in the top-right corner with `PHONE_IP:5555`.

## Project layout

```
.
├── main.go                  # entry point: flags, data dirs, graceful shutdown
├── internal/
│   ├── adb/
│   │   ├── client.go        # adb wrapper, device discovery, push/pull, concurrency limit
│   │   ├── info.go          # system props / battery / storage / memory / screenshot
│   │   ├── sms.go           # content query parser, thread grouping, CSV export
│   │   ├── media.go         # photo scan and index cache
│   │   ├── video.go         # video index cache, MediaStore query / directory-scan fallback
│   │   ├── video_thumb.go   # video covers via the MediaProvider thumbnail channel
│   │   ├── fs.go            # directory listing, file tree, create/remove
│   │   ├── apps.go          # package list, install, uninstall
│   │   ├── apps_detail.go   # app details, launch, force-stop
│   │   ├── logcat.go        # logcat parsing, live stream scanning, buffer discovery
│   │   └── input.go         # screen size cache, normalized coords, `input` command wrappers
│   ├── api/                 # HTTP layer (server.go routes / handlers.go logic)
│   │   ├── screen.go        # live screen mirror (MJPEG stream, screenrecord+ffmpeg, polling fallback)
│   │   ├── logcat.go        # logcat streaming, snapshot, buffer discovery and clearing
│   │   ├── input.go         # phone control from the mirror page: tap/swipe/scroll/key/chord/text
│   │   └── record.go        # action recorder: script rendering, save, list, replay (whitelist)
│   └── thumb/               # stdlib-only thumbnail generator + disk cache
├── web/
│   ├── embed.go             # //go:embed all:static
│   └── static/              # frontend: index.html + style.css + app.js (no build step)
├── demo.jpg                 # UI screenshot used by the READMEs
└── data/                    # created at runtime: cache/ export/ pulls/ recordings/ tmp/
```

## API overview

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/state` | adb status, device list, current device, data dir |
| POST | `/api/device/select` | select a device `{serial}` |
| POST | `/api/device/connect` `/disconnect` | Wi-Fi debugging connect/disconnect `{address}` |
| POST | `/api/device/key` | send a key event `{key: HOME\|BACK\|POWER...}` or a chord `{keys: ["CTRL","A"]}` (1–4 codes/aliases) |
| POST | `/api/device/tap` | tap `{nx, ny, fw, fh}` — 0–1 normalized coords, `fw/fh` are the frame pixel size |
| POST | `/api/device/swipe` | swipe `{nx1, ny1, nx2, ny2, fw, fh, duration}` (ms, clamped 30–5000) |
| POST | `/api/device/scroll` | wheel `{nx, ny, fw, fh, delta, distance}` — scrolls `distance/2` screen around `(nx,ny)`, `delta>0` means down |
| POST | `/api/device/text` | type text `{text}` (ASCII only; use the phone IME for non-ASCII) |
| POST | `/api/record/start` `/stop` `/reset` | start / stop / clear the action recorder |
| GET | `/api/record/state` | recording state plus script lines `?since=N` (polled every 600ms) |
| GET | `/api/record/script` | export the script `?download=1`, or read a saved one `?file=name&download=1` |
| POST | `/api/record/save` | save `{name}` → `data/recordings/<name>.sh` |
| GET | `/api/record/files` | saved scripts (steps / seconds / modified time) |
| POST | `/api/record/delete` | delete `{name}` |
| POST | `/api/record/replay` | replay `{file}` / `{lines[]}` / empty body (current recording), NDJSON progress stream |
| GET | `/api/device/info` | system information |
| GET | `/api/device/screenshot` | screenshot (PNG) |
| GET | `/api/sms/list` | paginated messages `?box=all\|inbox\|sent&q=&offset=&limit=` |
| GET | `/api/sms/threads` | conversations grouped by phone number |
| GET | `/api/sms/export` | export `?format=csv\|json` |
| GET | `/api/sms/detail` | message details `?id=` (labelled fields plus any extra raw columns) |
| POST | `/api/sms/delete` | delete messages `{ids[]}` → `{removed[],failed[]}`, verified by re-query; returns the reason when the device refuses |
| GET | `/api/calls/list` | call log `?filter=all\|incoming\|outgoing\|missed&q=&offset=&limit=&refresh=1` (with summary stats) |
| GET | `/api/calls/detail` | call details `?id=` |
| GET | `/api/media/photos` | photo list `?bucket=&offset=&limit=&refresh=1` |
| GET | `/api/media/thumb` | thumbnail `?path=&w=&v=` (cached server-side) |
| GET | `/api/media/raw` | original file `?path=&download=1` |
| POST | `/api/media/pull` | batch pull `{paths[]\|all,bucket,dest}` → NDJSON progress stream |
| GET | `/api/media/info` | photo details `?path=` (file attributes, dimensions, all EXIF tags, GPS location with map links) |
| GET | `/api/media/videos` | video list `?bucket=&offset=&limit=&refresh=1` |
| GET | `/api/media/video/cover` | video cover `?id=&path=&w=`: MediaStore thumbnail, falls back to an ffmpeg frame grab |
| GET | `/api/media/video/stream` | video stream `?path=` or `?id=`, honours `Range` so seeking only reads the needed bytes |
| POST | `/api/media/video/pull` | pull videos `{paths[]\|all,bucket,dest}` → NDJSON progress stream |
| POST | `/api/media/video/delete` | delete videos `{paths[]}` → `{removed[],failed[]}` (only files under video folders); add `?stream=1` for an NDJSON progress stream |
| POST | `/api/media/delete` | delete photos `{paths[]}` → `{removed[],failed[]}`, restricted to image files under the scanned folders; add `?stream=1` for an NDJSON progress stream |
| GET | `/api/fs/list` | directory contents `?path=/sdcard` |
| GET | `/api/fs/download` | download a file `?path=` |
| POST | `/api/fs/upload` | push files (multipart: `path` + `files`) |
| POST | `/api/fs/mkdir` `/remove` `/pull` | create folder / delete / pull to computer |
| GET | `/api/apps` | package list `?filter=third\|system\|all&q=` |
| POST | `/api/apps/install` | install an APK (multipart `apk`) → live NDJSON log |
| POST | `/api/apps/uninstall` | uninstall `{package, keepData}` |
| GET | `/api/apps/detail` | app details `?package=` (parsed from `dumpsys package`) |
| POST | `/api/apps/launch` | launch an app `{package}` (`am start` on its launcher activity, falls back to `monkey`) |
| POST | `/api/apps/stop` | force-stop an app `{package}` |
| GET | `/api/device/screen/meta` | mirror capabilities (local ffmpeg path, smooth mode availability, mode descriptions) |
| GET | `/api/device/screen/stream` | live screen stream `?mode=auto\|smooth\|quality&w=&q=&fps=`, MJPEG (`multipart/x-mixed-replace`, each frame carries `Content-Length`) |
| GET | `/api/device/screen/frame` | single JPEG frame `?w=&q=&download=1` |
| GET | `/api/logs/buffers` | log buffers (name, label, size, availability) |
| GET | `/api/logs/snapshot` | log snapshot `?buffer=main&level=I&tag=&q=&lines=500` |
| GET | `/api/logs/stream` | live log stream `?buffer=&level=&tag=&q=` → NDJSON, one entry per line |
| POST | `/api/logs/clear` | clear a device buffer `{buffer}` |
| GET | `/api/stats` | Live performance: CPU, per-core usage, memory, load, thermal and temperatures, battery, top processes |
| GET | `/api/storage/du` | Folder sizes `?path=/sdcard&force=1` (60 s cache by default) |
| GET | `/api/notifications` | Notifications `?q=` (with total / allCount / packages / collectedAt) |
| GET | `/api/net/usage` | Per-interface and per-UID traffic |
| POST | `/api/apps/apks` | Batch APK extraction `{packages[]}` → NDJSON progress stream (splits included) |
| POST | `/api/device/screen/record/start` | Start screen recording `{limit,bitrate}` (wakes the screen first when it is off) |
| GET | `/api/device/screen/record/state` | Recording state and elapsed time |
| POST | `/api/device/screen/record/stop` | Stop (SIGINT so the moov atom is written) and pull the mp4 into `data/records/` |
| GET | `/api/screen/records` | Recorded clips |
| GET | `/api/screen/record/file` | Download/preview a clip `?name=` |
| GET | `/api/sync/state` | Sync points, pending counts, media totals |
| POST | `/api/sync/run` | Incremental sync `{photos,videos}` → NDJSON progress stream (mtime newer than the sync point only) |
| POST | `/api/sync/reset` | Clear the sync points (next run is a full pull) |
| POST | `/api/collect` | one-click collection `{includePhotos}` → NDJSON progress stream |
| POST | `/api/system/reveal` | reveal the export folder in Finder / Explorer |

Long-running operations (pull, delete, install, collect) stream progress as **NDJSON** and the frontend reads it line by line. Closing the dialog aborts the `fetch`; the server sees the cancelled context and kills the corresponding `adb` process immediately.

## A note on SMS permissions

Messages are read with `adb shell content query --uri content://sms`, i.e. through the SMS ContentProvider:

- Most debuggable devices/ROMs (MIUI, ColorOS, …) allow this directly — measured on a Xiaomi 14 Ultra / Android 16, all 1600+ messages were read;
- A few systems answer `SecurityException: Permission Denial ... requires android.permission.READ_SMS`; those need `adb root` or a helper app holding the permission;
- The error is surfaced verbatim in the UI instead of failing silently.

## FAQ

**"No device detected"**: check `adb devices` first. `unauthorized` means the dialog on the phone hasn't been accepted; `offline` usually means replug the cable or `adb kill-server`.

**The phone shows up twice**: this happens when Wi-Fi debugging and USB are connected at the same time (serials look like `xxx (2)._adb-tls-connect._tcp`). The server picks the space-free serial automatically, and you can switch manually in the dropdown.

**Thumbnails are slow**: thumbnails are produced by pulling the original image and downscaling it locally, which is much slower over Wi-Fi debugging than over USB. Generated thumbnails are cached in `data/cache/thumbs`, so the second view is instant.

**Disk usage**: `data/pulls`, `data/export` and `data/cache/thumbs` grow with use — delete them freely, they are recreated on demand.

## Development

```bash
make build      # build bin/android-tool (frontend is embedded)
make run        # build and run
make cross      # cross-compile single binaries for macOS (arm64/amd64), Windows, Linux
go test ./...   # parser unit tests (SMS rows, df, getprop, ls, CSV escaping, …)
```

## Security

The server binds to `127.0.0.1` on purpose: these endpoints amount to full control over the phone. Do not change it to `0.0.0.0` unless you really understand the risk.
