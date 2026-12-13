// Package metrics collects a point-in-time snapshot of the machine:
// CPU, memory, disks, network throughput, processes and listening ports.
package metrics

import (
	"context"
	"fmt"
	"net/netip"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// Snapshot is everything shown on one screen refresh.
type Snapshot struct {
	Time      time.Time     `json:"time"`
	Host      HostInfo      `json:"host"`
	CPU       CPU           `json:"cpu"`
	Memory    Usage         `json:"memory"`
	Swap      Usage         `json:"swap"`
	Disks     []Disk        `json:"disks"`
	Network   Network       `json:"network"`
	Processes []Process     `json:"processes"`
	Listeners []Listener    `json:"listeners"`
	Errors    []string      `json:"errors,omitempty"`
	Took      time.Duration `json:"took_ns"`
}

type HostInfo struct {
	Hostname string    `json:"hostname"`
	OS       string    `json:"os"`
	Uptime   uint64    `json:"uptime_seconds"`
	Load     []float64 `json:"load,omitempty"` // 1, 5, 15 minutes (not on Windows)
	Cores    int       `json:"cores"`
}

type CPU struct {
	Total   float64   `json:"total_percent"`
	PerCore []float64 `json:"per_core_percent"`
}

type Usage struct {
	Total uint64  `json:"total"`
	Used  uint64  `json:"used"`
	Pct   float64 `json:"percent"`
}

type Disk struct {
	Mount string `json:"mount"`
	FS    string `json:"fs"`
	Usage
}

type Network struct {
	RxBytes uint64  `json:"rx_bytes"`
	TxBytes uint64  `json:"tx_bytes"`
	RxRate  float64 `json:"rx_bytes_per_sec"`
	TxRate  float64 `json:"tx_bytes_per_sec"`
}

type Process struct {
	PID    int32   `json:"pid"`
	Name   string  `json:"name"`
	CPU    float64 `json:"cpu_percent"`
	RSS    uint64  `json:"rss_bytes"`
	MemPct float32 `json:"memory_percent"`
}

// Listener is a socket accepting connections.
type Listener struct {
	Proto   string `json:"proto"`
	Address string `json:"address"`
	Port    uint32 `json:"port"`
	PID     int32  `json:"pid"`
	Process string `json:"process"`
	// Exposed is true when the socket listens on all interfaces (0.0.0.0 / ::)
	// or a non-loopback address, i.e. it is reachable from the network.
	Exposed bool `json:"exposed"`
}

// Collector keeps the state needed to turn counters into rates between calls.
type Collector struct {
	procs    map[int32]*process.Process
	lastNet  *gnet.IOCountersStat
	lastTime time.Time
	primed   bool
}

func NewCollector() *Collector {
	return &Collector{procs: map[int32]*process.Process{}}
}

// Collect gathers one snapshot. The first call primes CPU and network
// counters, so its rates are zero; later calls report the change since the
// previous one.
func (c *Collector) Collect(ctx context.Context) Snapshot {
	start := time.Now()
	s := Snapshot{Time: start}
	note := func(what string, err error) {
		if err != nil {
			s.Errors = append(s.Errors, what+": "+err.Error())
		}
	}

	if info, err := host.InfoWithContext(ctx); err == nil {
		s.Host = HostInfo{
			Hostname: info.Hostname,
			OS:       strings.TrimSpace(info.Platform + " " + info.PlatformVersion),
			Uptime:   info.Uptime,
		}
	} else {
		note("host", err)
	}
	s.Host.Cores = runtime.NumCPU()
	if runtime.GOOS != "windows" {
		if avg, err := load.AvgWithContext(ctx); err == nil {
			s.Host.Load = []float64{avg.Load1, avg.Load5, avg.Load15}
		}
	}

	if per, err := cpu.PercentWithContext(ctx, 0, true); err == nil {
		s.CPU.PerCore = per
		s.CPU.Total = average(per)
	} else {
		note("cpu", err)
	}

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		s.Memory = Usage{Total: vm.Total, Used: vm.Total - vm.Available, Pct: percent(vm.Total-vm.Available, vm.Total)}
	} else {
		note("memory", err)
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil {
		s.Swap = Usage{Total: sw.Total, Used: sw.Used, Pct: percent(sw.Used, sw.Total)}
	}

	s.Disks = collectDisks(ctx, note)
	s.Network = c.collectNetwork(ctx, start, note)
	s.Processes = c.collectProcesses(ctx, note)
	s.Listeners = collectListeners(ctx, s.Processes, note)

	c.primed = true
	s.Took = time.Since(start)
	return s
}

func collectDisks(ctx context.Context, note func(string, error)) []Disk {
	parts, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		note("disks", err)
		return nil
	}
	seen := map[string]bool{}
	var out []Disk
	for _, p := range parts {
		if seen[p.Mountpoint] || isPseudoFS(p.Fstype) {
			continue
		}
		seen[p.Mountpoint] = true
		u, err := disk.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || u.Total == 0 {
			continue
		}
		out = append(out, Disk{Mount: p.Mountpoint, FS: p.Fstype, Usage: Usage{Total: u.Total, Used: u.Used, Pct: u.UsedPercent}})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	return out
}

func isPseudoFS(fs string) bool {
	switch fs {
	case "tmpfs", "devtmpfs", "squashfs", "overlay", "proc", "sysfs", "cgroup", "cgroup2", "devfs", "autofs", "nsfs":
		return true
	}
	return false
}

func (c *Collector) collectNetwork(ctx context.Context, now time.Time, note func(string, error)) Network {
	counters, err := gnet.IOCountersWithContext(ctx, false)
	if err != nil || len(counters) == 0 {
		note("network", err)
		return Network{}
	}
	cur := counters[0]
	n := Network{RxBytes: cur.BytesRecv, TxBytes: cur.BytesSent}
	if c.lastNet != nil {
		n.RxRate, n.TxRate = Rates(c.lastNet.BytesRecv, c.lastNet.BytesSent, cur.BytesRecv, cur.BytesSent, now.Sub(c.lastTime))
	}
	c.lastNet, c.lastTime = &cur, now
	return n
}

// Rates turns two counter readings into bytes per second. Counter resets
// (the new value is lower) yield 0 rather than a huge bogus number.
func Rates(prevRx, prevTx, rx, tx uint64, elapsed time.Duration) (float64, float64) {
	secs := elapsed.Seconds()
	if secs <= 0 {
		return 0, 0
	}
	delta := func(a, b uint64) float64 {
		if b < a {
			return 0
		}
		return float64(b-a) / secs
	}
	return delta(prevRx, rx), delta(prevTx, tx)
}

func (c *Collector) collectProcesses(ctx context.Context, note func(string, error)) []Process {
	pids, err := process.PidsWithContext(ctx)
	if err != nil {
		note("processes", err)
		return nil
	}
	alive := make(map[int32]*process.Process, len(pids))
	out := make([]Process, 0, len(pids))
	for _, pid := range pids {
		p := c.procs[pid]
		if p == nil {
			if p, err = process.NewProcessWithContext(ctx, pid); err != nil {
				continue
			}
		}
		alive[pid] = p
		name, err := p.NameWithContext(ctx)
		if err != nil || name == "" {
			continue
		}
		// Percent(0) compares with the previous call on the same Process
		// value, which is why Process objects are kept between refreshes.
		cpuPct, _ := p.PercentWithContext(ctx, 0)
		var rss uint64
		if m, err := p.MemoryInfoWithContext(ctx); err == nil && m != nil {
			rss = m.RSS
		}
		memPct, _ := p.MemoryPercentWithContext(ctx)
		out = append(out, Process{PID: pid, Name: name, CPU: cpuPct, RSS: rss, MemPct: memPct})
	}
	c.procs = alive
	return out
}

func collectListeners(ctx context.Context, procs []Process, note func(string, error)) []Listener {
	conns, err := gnet.ConnectionsWithContext(ctx, "inet")
	if err != nil {
		note("ports", err)
		return nil
	}
	names := make(map[int32]string, len(procs))
	for _, p := range procs {
		names[p.PID] = p.Name
	}
	seen := map[string]bool{}
	var out []Listener
	for _, c := range conns {
		if c.Status != "LISTEN" {
			continue
		}
		proto := "tcp"
		if c.Family == 10 || c.Family == 23 || strings.Contains(c.Laddr.IP, ":") {
			proto = "tcp6"
		}
		key := fmt.Sprintf("%s|%s|%d|%d", proto, c.Laddr.IP, c.Laddr.Port, c.Pid)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Listener{
			Proto:   proto,
			Address: c.Laddr.IP,
			Port:    c.Laddr.Port,
			PID:     c.Pid,
			Process: names[c.Pid],
			Exposed: IsExposed(c.Laddr.IP),
		})
	}
	SortListeners(out)
	return out
}

// IsExposed reports whether a listening address is reachable from other
// machines: wildcard or any non-loopback address.
func IsExposed(ip string) bool {
	addr, err := netip.ParseAddr(strings.Trim(ip, "[]"))
	if err != nil {
		return ip == "*" || ip == ""
	}
	return !addr.IsLoopback()
}

// SortListeners puts network-exposed sockets first, then orders by port.
func SortListeners(ls []Listener) {
	sort.SliceStable(ls, func(i, j int) bool {
		if ls[i].Exposed != ls[j].Exposed {
			return ls[i].Exposed
		}
		if ls[i].Port != ls[j].Port {
			return ls[i].Port < ls[j].Port
		}
		return ls[i].Proto < ls[j].Proto
	})
}

func average(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func percent(part, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(part) / float64(total) * 100
}
