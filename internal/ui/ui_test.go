package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ademmrewind/sysglance/internal/metrics"
)

func TestBytes(t *testing.T) {
	cases := map[float64]string{0: "0B", 512: "512B", 1536: "1.5K", 1048576: "1.0M", 300 * 1024 * 1024: "300M", 5 * 1 << 40: "5.0T"}
	for in, want := range cases {
		if got := Bytes(in); got != want {
			t.Errorf("Bytes(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestDuration(t *testing.T) {
	if Duration(42*60) != "42m" || Duration(5*3600+12*60) != "5h 12m" || Duration(3*86400+4*3600) != "3d 4h" {
		t.Fatal(Duration(42*60), Duration(5*3600+12*60), Duration(3*86400+4*3600))
	}
}

func TestBarWidthIsStable(t *testing.T) {
	for _, pct := range []float64{-5, 0, 3, 33.3, 50, 99.9, 100, 140} {
		if got := len([]rune(Bar(pct, 20))); got != 20 {
			t.Errorf("Bar(%v) has %d cells", pct, got)
		}
	}
	if Bar(100, 4) != "████" || Bar(0, 3) != "   " || Bar(50, 2) != "█ " {
		t.Fatalf("%q %q %q", Bar(100, 4), Bar(0, 3), Bar(50, 2))
	}
}

func TestSparkline(t *testing.T) {
	if got := Sparkline([]float64{0, 50, 100}, 5, 100); got != "   ▅█" && got != "   ▄█" {
		t.Fatalf("got %q", got)
	}
	if got := []rune(Sparkline(make([]float64, 50), 10, 0)); len(got) != 10 {
		t.Fatalf("width %d", len(got))
	}
}

func TestTruncate(t *testing.T) {
	if Truncate("chrome.exe", 20) != "chrome.exe" || Truncate("chrome.exe", 5) != "chro…" || Truncate("x", 0) != "" {
		t.Fatal(Truncate("chrome.exe", 5))
	}
}

func procs() []metrics.Process {
	return []metrics.Process{
		{PID: 30, Name: "postgres", CPU: 2, RSS: 900},
		{PID: 10, Name: "nginx", CPU: 9, RSS: 100},
		{PID: 20, Name: "Node", CPU: 9, RSS: 5000},
	}
}

func TestSortAndFilter(t *testing.T) {
	ps := procs()
	SortProcesses(ps, ByCPU)
	if ps[0].PID != 10 || ps[1].PID != 20 { // tie on CPU broken by PID
		t.Fatalf("cpu order %+v", ps)
	}
	SortProcesses(ps, ByMemory)
	if ps[0].Name != "Node" {
		t.Fatal("memory order")
	}
	SortProcesses(ps, ByName)
	if ps[0].Name != "nginx" || ps[1].Name != "Node" {
		t.Fatal("name order is case-insensitive")
	}
	if got := FilterProcesses(procs(), "NOD"); len(got) != 1 || got[0].PID != 20 {
		t.Fatalf("filter %+v", got)
	}
	if got := FilterProcesses(procs(), "30"); len(got) != 1 {
		t.Fatal("filter by pid")
	}
}

func fakeSource(ctx context.Context) metrics.Snapshot {
	return metrics.Snapshot{
		Time:      time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC),
		Host:      metrics.HostInfo{Hostname: "web-01", OS: "Ubuntu 24.04", Uptime: 90000, Cores: 4, Load: []float64{0.5, 0.4, 0.3}},
		CPU:       metrics.CPU{Total: 42, PerCore: []float64{10, 90, 40, 28}},
		Memory:    metrics.Usage{Total: 8 << 30, Used: 6 << 30, Pct: 75},
		Disks:     []metrics.Disk{{Mount: "/", Usage: metrics.Usage{Total: 100 << 30, Used: 91 << 30, Pct: 91}}},
		Network:   metrics.Network{RxRate: 2048, TxRate: 512},
		Processes: procs(),
		Listeners: []metrics.Listener{{Proto: "tcp", Address: "0.0.0.0", Port: 22, PID: 1, Process: "sshd", Exposed: true}, {Proto: "tcp", Address: "127.0.0.1", Port: 5432, PID: 30, Process: "postgres"}},
	}
}

func step(t *testing.T, m tea.Model, msg tea.Msg) tea.Model {
	t.Helper()
	next, _ := m.Update(msg)
	return next
}

func key(s string) tea.KeyMsg {
	switch s {
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestModelViews(t *testing.T) {
	var m tea.Model = New(fakeSource, time.Second)
	if !strings.Contains(m.View(), "Collecting") {
		t.Fatal("expected loading view")
	}
	m = step(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = step(t, m, snapMsg(fakeSource(context.Background())))

	view := m.View()
	for _, want := range []string{"web-01", "Ubuntu 24.04", "up 1d 1h", "CPU", "Mem", "Disks", "91.0%"} {
		if !strings.Contains(view, want) {
			t.Errorf("overview missing %q", want)
		}
	}

	m = step(t, m, key("2"))
	view = m.View()
	if !strings.Contains(view, "sorted by cpu") || strings.Index(view, "nginx") > strings.Index(view, "postgres") {
		t.Errorf("process view wrong:\n%s", view)
	}
	m = step(t, m, key("m"))
	if v := m.View(); strings.Index(v, "Node") > strings.Index(v, "nginx") {
		t.Error("memory sort not applied")
	}
	for _, k := range []string{"/", "p", "o", "s", "enter"} {
		m = step(t, m, key(k))
	}
	if v := m.View(); !strings.Contains(v, "filter: pos") || strings.Contains(v, "nginx") {
		t.Errorf("filter not applied:\n%s", v)
	}
	m = step(t, m, key("esc"))

	m = step(t, m, key("tab"))
	view = m.View()
	if !strings.Contains(view, "1 reachable from the network") || !strings.Contains(view, "exposed") {
		t.Errorf("ports view wrong:\n%s", view)
	}

	if _, cmd := m.Update(key("q")); cmd == nil {
		t.Fatal("q should quit")
	}
}
