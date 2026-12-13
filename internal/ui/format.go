package ui

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/ademmrewind/sysglance/internal/metrics"
)

// Bytes formats a byte count with binary units: 1536 -> "1.5K".
func Bytes(n float64) string {
	units := []string{"B", "K", "M", "G", "T", "P"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f%s", n, units[i])
	}
	if n >= 100 {
		return fmt.Sprintf("%.0f%s", n, units[i])
	}
	return fmt.Sprintf("%.1f%s", n, units[i])
}

// Duration formats seconds as "3d 4h", "5h 12m" or "42m".
func Duration(seconds uint64) string {
	d, h, m := seconds/86400, seconds%86400/3600, seconds%3600/60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %dh", d, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	default:
		return fmt.Sprintf("%dm", m)
	}
}

// Bar renders a horizontal bar of `width` cells for a 0–100 percentage,
// using eighth-blocks for a smooth edge.
func Bar(pct float64, width int) string {
	if width <= 0 {
		return ""
	}
	pct = math.Max(0, math.Min(100, pct))
	eighths := int(math.Round(pct / 100 * float64(width*8)))
	full, rest := eighths/8, eighths%8
	partial := []string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}
	out := strings.Repeat("█", full)
	if full < width {
		out += partial[rest]
		pad := width - full
		if rest > 0 {
			pad--
		}
		out += strings.Repeat(" ", pad)
	}
	return out
}

// Sparkline draws the last `width` values scaled to `max` (or to the
// largest value when max <= 0).
func Sparkline(values []float64, width int, max float64) string {
	if width <= 0 {
		return ""
	}
	if len(values) > width {
		values = values[len(values)-width:]
	}
	if max <= 0 {
		for _, v := range values {
			max = math.Max(max, v)
		}
	}
	ticks := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", width-len(values)))
	for _, v := range values {
		if max <= 0 || v <= 0 {
			b.WriteRune(' ')
			continue
		}
		i := int(math.Round(v / max * float64(len(ticks)-1)))
		if i >= len(ticks) {
			i = len(ticks) - 1
		}
		b.WriteRune(ticks[i])
	}
	return b.String()
}

// Truncate shortens s to at most n runes, ending with "…" when cut.
func Truncate(s string, n int) string {
	r := []rune(s)
	if n <= 0 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	if n == 1 {
		return "…"
	}
	return string(r[:n-1]) + "…"
}

// SortKey selects the process table order.
type SortKey int

const (
	ByCPU SortKey = iota
	ByMemory
	ByPID
	ByName
)

func (k SortKey) String() string {
	return [...]string{"cpu", "memory", "pid", "name"}[k]
}

// SortProcesses orders processes in place; ties fall back to PID so the
// table does not jitter between refreshes.
func SortProcesses(ps []metrics.Process, key SortKey) {
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := ps[i], ps[j]
		switch key {
		case ByMemory:
			if a.RSS != b.RSS {
				return a.RSS > b.RSS
			}
		case ByName:
			an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
			if an != bn {
				return an < bn
			}
		case ByCPU:
			if a.CPU != b.CPU {
				return a.CPU > b.CPU
			}
		}
		return a.PID < b.PID
	})
}

// FilterProcesses keeps processes whose name or PID contains the query
// (case-insensitive).
func FilterProcesses(ps []metrics.Process, query string) []metrics.Process {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return ps
	}
	out := ps[:0:0]
	for _, p := range ps {
		if strings.Contains(strings.ToLower(p.Name), q) || strings.Contains(fmt.Sprint(p.PID), q) {
			out = append(out, p)
		}
	}
	return out
}
