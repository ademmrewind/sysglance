// Package ui is the Bubble Tea terminal interface.
package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ademmrewind/sysglance/internal/metrics"
)

const historyLen = 240

// Source produces snapshots; the real one wraps metrics.Collector, tests use fakes.
type Source func(ctx context.Context) metrics.Snapshot

type View int

const (
	Overview View = iota
	Processes
	Ports
)

type tickMsg time.Time
type snapMsg metrics.Snapshot

type Model struct {
	source   Source
	interval time.Duration
	snap     metrics.Snapshot
	have     bool
	cpuHist  []float64
	rxHist   []float64
	txHist   []float64
	view     View
	sortKey  SortKey
	filter   string
	editing  bool
	paused   bool
	width    int
	height   int
}

func New(source Source, interval time.Duration) Model {
	return Model{source: source, interval: interval, width: 100, height: 30}
}

func (m Model) collect() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return snapMsg(m.source(ctx))
	}
}

func (m Model) tick() tea.Cmd {
	return tea.Tick(m.interval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m Model) Init() tea.Cmd { return tea.Batch(m.collect(), m.tick()) }

func push(h []float64, v float64) []float64 {
	h = append(h, v)
	if len(h) > historyLen {
		h = h[len(h)-historyLen:]
	}
	return h
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		if m.paused {
			return m, m.tick()
		}
		return m, tea.Batch(m.collect(), m.tick())
	case snapMsg:
		m.snap, m.have = metrics.Snapshot(msg), true
		m.cpuHist = push(m.cpuHist, m.snap.CPU.Total)
		m.rxHist = push(m.rxHist, m.snap.Network.RxRate)
		m.txHist = push(m.txHist, m.snap.Network.TxRate)
	case tea.KeyMsg:
		if m.editing {
			switch msg.Type {
			case tea.KeyEnter:
				m.editing = false
			case tea.KeyEsc:
				m.editing, m.filter = false, ""
			case tea.KeyBackspace:
				if r := []rune(m.filter); len(r) > 0 {
					m.filter = string(r[:len(r)-1])
				}
			case tea.KeyRunes, tea.KeySpace:
				m.filter += string(msg.Runes)
			}
			return m, nil
		}
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "1":
			m.view = Overview
		case "2":
			m.view = Processes
		case "3":
			m.view = Ports
		case "tab":
			m.view = (m.view + 1) % 3
		case "shift+tab":
			m.view = (m.view + 2) % 3
		case "c":
			m.sortKey = ByCPU
		case "m":
			m.sortKey = ByMemory
		case "p":
			m.sortKey = ByPID
		case "n":
			m.sortKey = ByName
		case "/":
			m.view, m.editing = Processes, true
		case "esc":
			m.filter = ""
		case " ":
			m.paused = !m.paused
		}
	}
	return m, nil
}

// ------------------------------------------------------------------ styles

var (
	accent  = lipgloss.Color("#5ef2d6")
	violet  = lipgloss.Color("#8b5cff")
	warn    = lipgloss.Color("#fbb315")
	crit    = lipgloss.Color("#ff6b6b")
	dim     = lipgloss.Color("#7c8597")
	title   = lipgloss.NewStyle().Bold(true).Foreground(accent)
	muted   = lipgloss.NewStyle().Foreground(dim)
	box     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#3a4050")).Padding(0, 1)
	tabOn   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#05060a")).Background(accent).Padding(0, 1)
	tabOff  = lipgloss.NewStyle().Foreground(dim).Padding(0, 1)
	heading = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#eef1f8"))
)

func levelColor(pct float64) lipgloss.Color {
	switch {
	case pct >= 90:
		return crit
	case pct >= 70:
		return warn
	default:
		return accent
	}
}

func meter(label string, pct float64, width int, detail string) string {
	barW := width - 8 - lipgloss.Width(label) - lipgloss.Width(detail) - 3
	if barW < 4 {
		barW = 4
	}
	bar := lipgloss.NewStyle().Foreground(levelColor(pct)).Render(Bar(pct, barW))
	return fmt.Sprintf("%s %s %5.1f%% %s", heading.Render(label), bar, pct, muted.Render(detail))
}

// ------------------------------------------------------------------- views

func (m Model) View() string {
	if !m.have {
		return "\n  Collecting first sample…"
	}
	w := m.width
	if w < 60 {
		w = 60
	}
	parts := []string{m.header(w), m.tabs()}
	switch m.view {
	case Overview:
		parts = append(parts, m.overview(w))
	case Processes:
		parts = append(parts, m.processes(w))
	case Ports:
		parts = append(parts, m.ports(w))
	}
	parts = append(parts, m.footer())
	return strings.Join(parts, "\n")
}

func (m Model) header(w int) string {
	h := m.snap.Host
	left := title.Render("sysglance") + "  " + heading.Render(h.Hostname) + muted.Render("  "+h.OS)
	right := fmt.Sprintf("up %s · %d cores", Duration(h.Uptime), h.Cores)
	if len(h.Load) == 3 {
		right += fmt.Sprintf(" · load %.2f %.2f %.2f", h.Load[0], h.Load[1], h.Load[2])
	}
	right += " · " + m.snap.Time.Format("15:04:05")
	if m.paused {
		right = lipgloss.NewStyle().Foreground(warn).Render("PAUSED") + "  " + right
	}
	gap := w - lipgloss.Width(left) - lipgloss.Width(right) - 1
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + muted.Render(right)
}

func (m Model) tabs() string {
	names := []string{"1 Overview", "2 Processes", "3 Ports"}
	out := make([]string, len(names))
	for i, n := range names {
		if View(i) == m.view {
			out[i] = tabOn.Render(n)
		} else {
			out[i] = tabOff.Render(n)
		}
	}
	return strings.Join(out, " ")
}

func (m Model) overview(w int) string {
	inner := w - 4
	s := m.snap

	cpu := []string{
		meter("CPU ", s.CPU.Total, inner, ""),
		lipgloss.NewStyle().Foreground(accent).Render(Sparkline(m.cpuHist, inner, 100)),
	}
	// Per-core bars in columns.
	cols := inner / 22
	if cols < 1 {
		cols = 1
	}
	var row []string
	for i, pct := range s.CPU.PerCore {
		cell := fmt.Sprintf("%2d %s %3.0f%%", i, lipgloss.NewStyle().Foreground(levelColor(pct)).Render(Bar(pct, 10)), pct)
		row = append(row, lipgloss.NewStyle().Width(22).Render(cell))
		if len(row) == cols || i == len(s.CPU.PerCore)-1 {
			cpu = append(cpu, strings.Join(row, ""))
			row = nil
		}
	}

	memory := []string{
		meter("Mem ", s.Memory.Pct, inner, fmt.Sprintf("%s / %s", Bytes(float64(s.Memory.Used)), Bytes(float64(s.Memory.Total)))),
	}
	if s.Swap.Total > 0 {
		memory = append(memory, meter("Swap", s.Swap.Pct, inner, fmt.Sprintf("%s / %s", Bytes(float64(s.Swap.Used)), Bytes(float64(s.Swap.Total)))))
	}

	// Two boxes side by side, together as wide as the full-width boxes above.
	netW := inner / 2
	diskW := inner - netW
	net := []string{
		fmt.Sprintf("%s %s/s", lipgloss.NewStyle().Foreground(accent).Render("▼ rx"), Bytes(s.Network.RxRate)),
		lipgloss.NewStyle().Foreground(accent).Render(Sparkline(m.rxHist, netW-2, 0)),
		fmt.Sprintf("%s %s/s", lipgloss.NewStyle().Foreground(violet).Render("▲ tx"), Bytes(s.Network.TxRate)),
		lipgloss.NewStyle().Foreground(violet).Render(Sparkline(m.txHist, netW-2, 0)),
	}
	var disks []string
	for _, d := range s.Disks {
		disks = append(disks, meter(fmt.Sprintf("%-6s", Truncate(d.Mount, 6)), d.Pct, diskW-2, Bytes(float64(d.Total-d.Used))+" free"))
	}
	if len(disks) == 0 {
		disks = []string{muted.Render("no disks")}
	}

	netBox := box.Width(netW).Render(heading.Render("Network") + "\n" + strings.Join(net, "\n"))
	diskBox := box.Width(diskW).Render(heading.Render("Disks") + "\n" + strings.Join(disks, "\n"))
	return strings.Join([]string{
		box.Width(inner + 2).Render(strings.Join(cpu, "\n")),
		box.Width(inner + 2).Render(strings.Join(memory, "\n")),
		lipgloss.JoinHorizontal(lipgloss.Top, netBox, diskBox),
	}, "\n")
}

func (m Model) processes(w int) string {
	ps := append([]metrics.Process(nil), m.snap.Processes...)
	ps = FilterProcesses(ps, m.filter)
	SortProcesses(ps, m.sortKey)
	rows := m.height - 7
	if rows < 5 {
		rows = 5
	}
	nameW := w - 34
	var b strings.Builder
	head := fmt.Sprintf("%7s  %6s  %8s  %5s  %s", "PID", "CPU%", "RSS", "MEM%", "NAME")
	b.WriteString(heading.Render(head) + muted.Render(fmt.Sprintf("   sorted by %s", m.sortKey)) + "\n")
	for i, p := range ps {
		if i >= rows {
			b.WriteString(muted.Render(fmt.Sprintf("… %d more", len(ps)-rows)))
			break
		}
		cpuStyle := lipgloss.NewStyle().Foreground(levelColor(p.CPU))
		if p.CPU < 1 {
			cpuStyle = muted
		}
		fmt.Fprintf(&b, "%7d  %s  %8s  %5.1f  %s\n", p.PID, cpuStyle.Render(fmt.Sprintf("%6.1f", p.CPU)), Bytes(float64(p.RSS)), p.MemPct, Truncate(p.Name, nameW))
	}
	filter := muted.Render("/ to filter")
	if m.editing || m.filter != "" {
		filter = "filter: " + lipgloss.NewStyle().Foreground(warn).Render(m.filter)
		if m.editing {
			filter += "▏"
		}
		filter += muted.Render(fmt.Sprintf("  (%d match)", len(ps)))
	}
	return filter + "\n" + strings.TrimRight(b.String(), "\n")
}

func (m Model) ports(w int) string {
	ls := m.snap.Listeners
	exposed := 0
	for _, l := range ls {
		if l.Exposed {
			exposed++
		}
	}
	var b strings.Builder
	summary := fmt.Sprintf("%d listening sockets, ", len(ls))
	summaryStyle := lipgloss.NewStyle().Foreground(accent)
	if exposed > 0 {
		summaryStyle = lipgloss.NewStyle().Foreground(warn)
	}
	b.WriteString(summary + summaryStyle.Render(fmt.Sprintf("%d reachable from the network", exposed)) + "\n")
	b.WriteString(heading.Render(fmt.Sprintf("%-10s %-5s %-28s %6s  %7s  %s", "", "PROTO", "ADDRESS", "PORT", "PID", "PROCESS")) + "\n")
	rows := m.height - 7
	for i, l := range ls {
		if i >= rows {
			b.WriteString(muted.Render(fmt.Sprintf("… %d more", len(ls)-rows)))
			break
		}
		tag := muted.Render("local    ")
		if l.Exposed {
			tag = lipgloss.NewStyle().Foreground(warn).Render("● exposed")
		}
		name := l.Process
		if name == "" {
			name = muted.Render("(unknown — try running as admin/root)")
		}
		fmt.Fprintf(&b, "%s  %-5s %-28s %6d  %7d  %s\n", tag, l.Proto, Truncate(l.Address, 28), l.Port, l.PID, Truncate(name, w-64))
	}
	if len(ls) == 0 {
		b.WriteString(muted.Render("No listening sockets visible (on some systems this needs admin/root)."))
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m Model) footer() string {
	keys := "q quit · 1/2/3 or tab views · c/m/p/n sort · / filter · space pause"
	if len(m.snap.Errors) > 0 {
		keys += " · " + lipgloss.NewStyle().Foreground(warn).Render(fmt.Sprintf("%d metric errors", len(m.snap.Errors)))
	}
	return muted.Render(keys)
}
