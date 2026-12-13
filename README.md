# sysglance

**A fast, good-looking terminal system monitor with a security twist.** sysglance shows the usual live view, written in Go as a single static binary for Linux, macOS and Windows:

- CPU (total and per core), memory and swap, with history sparklines;
- disks;
- network throughput;
- a sortable, filterable process table.

It also lists **which ports are reachable from the network**, so an accidentally exposed Redis or database stands out at a glance.

[![CI](https://github.com/ademmrewind/sysglance/actions/workflows/ci.yml/badge.svg)](https://github.com/ademmrewind/sysglance/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8)
![Platforms](https://img.shields.io/badge/platforms-linux%20%7C%20macOS%20%7C%20windows-informational)
![License](https://img.shields.io/badge/license-MIT-green)

![sysglance overview](docs/overview.svg)

## Views

| Key | View | What you see |
| --- | --- | --- |
| `1` | **Overview** | CPU total with a 4-minute history and per-core bars; memory and swap; network rx/tx sparklines; disk usage per mount. Bars turn amber at 70% and red at 90%. |
| `2` | **Processes** | PID, CPU %, resident memory and memory %. Sort with `c` (CPU), `m` (memory), `p` (PID) or `n` (name), and filter with `/`. |
| `3` | **Ports** | Every listening TCP socket with its owning process. Sockets bound to `0.0.0.0`, `::` or a public address are flagged **exposed** and listed first. |

![sysglance ports view](docs/ports.svg)

The ports view is the quickest way to answer *"what on this machine can the internet talk to?"*. In the example above, Redis on `0.0.0.0:6379` is exposed, while Postgres and the Node app are correctly bound to localhost.

**Other keys:** `tab` / `shift+tab` cycle views, `space` pauses refreshing, `esc` clears the filter, `q` quits.

## Install

**Download a binary.** Every release has ready-made binaries for Linux, macOS and Windows on amd64 and arm64, plus `SHA256SUMS`. Download one from the [latest release](https://github.com/ademmrewind/sysglance/releases/latest), make it executable and run it:

```bash
chmod +x sysglance-linux-amd64 && sudo mv sysglance-linux-amd64 /usr/local/bin/sysglance
sysglance
```

**With Go:**

```bash
go install github.com/ademmrewind/sysglance@latest
```

## Usage

```bash
sysglance                       # interactive view, refreshes every second
sysglance --interval 2s         # slower refresh
sysglance --once                # one JSON snapshot for scripts, then exit
sysglance --once --top 0 | jq '.listeners[] | select(.exposed)'
```

`--once` takes two samples one interval apart, so CPU and network rates are real values instead of zeros. It prints the CPU, memory, disk and network figures, the processes (the `--top` busiest), the listening sockets and any errors as JSON:

```json
{
  "host": { "hostname": "web-01", "os": "Ubuntu 24.04 LTS", "uptime_seconds": 1990800, "cores": 8 },
  "cpu": { "total_percent": 38.2, "per_core_percent": [41.0, 35.4, 52.1, 24.3] },
  "listeners": [
    { "proto": "tcp", "address": "0.0.0.0", "port": 6379, "pid": 1544, "process": "redis-server", "exposed": true }
  ]
}
```

> Process names for sockets owned by other users (and, on Windows, by system services) are only visible when sysglance runs as root or administrator.

## How it works

```
main.go                     flags, --once JSON mode, Bubble Tea program
internal/metrics            gopsutil-based Collector → Snapshot
internal/ui
  ├─ model.go               Bubble Tea model: tick → collect → render; keys; three views
  └─ format.go              bars (⅛-block precision), sparklines, byte/duration formatting, sort & filter
```

- **Rates without double sampling.** The collector keeps the previous network counters and `process.Process` handles between refreshes. CPU and network rates are therefore the change since the last frame, with no blocking sleep, and counter resets give 0 instead of a huge spike.
- **Off the UI thread.** Collection runs as a Bubble Tea command with a 5-second timeout, so a slow `/proc` or WMI call never freezes the screen.
- **Tested without a real machine.** The UI tests drive the model with a fake data source and key presses. They check every view, sorting, filtering, the ports summary and quitting. Formatting helpers, rate maths and exposure detection have their own tests, and one smoke test collects from the real host on each CI platform.
- **Screenshots from code.** The images above are rendered from fake data by [`screenshot_test.go`](internal/ui/screenshot_test.go), which converts the true-color ANSI output to SVG:

  ```bash
  go test -tags screenshot -run TestScreenshots ./internal/ui
  ```

## Development

```bash
git clone https://github.com/ademmrewind/sysglance.git && cd sysglance
go run .
go test ./...
go vet ./... && gofmt -l .
```

## License

[MIT](LICENSE) © Adem

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea), [Lip Gloss](https://github.com/charmbracelet/lipgloss) and [gopsutil](https://github.com/shirou/gopsutil).
