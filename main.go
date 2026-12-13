// sysglance: a fast, good-looking terminal system monitor with a security
// twist (it shows which ports are reachable from the network).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ademmrewind/sysglance/internal/metrics"
	"github.com/ademmrewind/sysglance/internal/ui"
)

var version = "dev"

func main() {
	interval := flag.Duration("interval", time.Second, "refresh interval (e.g. 500ms, 2s)")
	once := flag.Bool("once", false, "print one snapshot as JSON and exit (for scripts)")
	top := flag.Int("top", 15, "with --once: number of processes to include (0 = all)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("sysglance", version)
		return
	}
	if *interval < 200*time.Millisecond {
		fmt.Fprintln(os.Stderr, "sysglance: --interval must be at least 200ms")
		os.Exit(2)
	}

	collector := metrics.NewCollector()
	if *once {
		os.Exit(printOnce(collector, *interval, *top))
	}

	source := func(ctx context.Context) metrics.Snapshot { return collector.Collect(ctx) }
	p := tea.NewProgram(ui.New(source, *interval), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "sysglance:", err)
		os.Exit(1)
	}
}

// printOnce takes two samples one interval apart, so CPU and network rates
// are real numbers rather than zeros, and prints the second as JSON.
func printOnce(c *metrics.Collector, interval time.Duration, top int) int {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c.Collect(ctx)
	time.Sleep(interval)
	snap := c.Collect(ctx)
	ui.SortProcesses(snap.Processes, ui.ByCPU)
	if top > 0 && len(snap.Processes) > top {
		snap.Processes = snap.Processes[:top]
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(snap); err != nil {
		fmt.Fprintln(os.Stderr, "sysglance:", err)
		return 1
	}
	return 0
}
