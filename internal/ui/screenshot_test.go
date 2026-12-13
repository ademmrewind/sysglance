//go:build screenshot

// Renders README screenshots from fake data:
//
//	go test -tags screenshot -run TestScreenshots ./internal/ui
package ui

import (
	"context"
	"fmt"
	"html"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/ademmrewind/sysglance/internal/metrics"
)

func demoSnapshot(i int) metrics.Snapshot {
	wave := func(base, amp, phase float64) float64 {
		return math.Max(0, math.Min(100, base+amp*math.Sin(float64(i)/6+phase)+amp/2*math.Sin(float64(i)/2.3)))
	}
	cores := make([]float64, 8)
	for c := range cores {
		cores[c] = wave(25+float64(c%3)*15, 18, float64(c))
	}
	s := fakeSource(context.Background())
	s.Host = metrics.HostInfo{Hostname: "web-01", OS: "Ubuntu 24.04 LTS", Uptime: 23*86400 + 5*3600, Cores: 8, Load: []float64{1.42, 1.18, 0.97}}
	s.CPU = metrics.CPU{Total: wave(38, 15, 0), PerCore: cores}
	s.Memory = metrics.Usage{Total: 16 << 30, Used: 11 << 30, Pct: 68.8}
	s.Swap = metrics.Usage{Total: 4 << 30, Used: 300 << 20, Pct: 7.3}
	s.Disks = []metrics.Disk{
		{Mount: "/", Usage: metrics.Usage{Total: 200 << 30, Used: 141 << 30, Pct: 70.5}},
		{Mount: "/var", Usage: metrics.Usage{Total: 100 << 30, Used: 93 << 30, Pct: 93}},
		{Mount: "/srv", Usage: metrics.Usage{Total: 500 << 30, Used: 120 << 30, Pct: 24}},
	}
	s.Network = metrics.Network{RxRate: (wave(40, 30, 1) + 5) * 40000, TxRate: (wave(30, 25, 2) + 3) * 12000}
	s.Processes = []metrics.Process{
		{PID: 1312, Name: "postgres: checkpointer", CPU: 23.4, RSS: 812 << 20, MemPct: 5.0},
		{PID: 2201, Name: "node /srv/app/server.js", CPU: 17.9, RSS: 640 << 20, MemPct: 3.9},
		{PID: 988, Name: "nginx: worker process", CPU: 6.2, RSS: 38 << 20, MemPct: 0.2},
		{PID: 1544, Name: "redis-server *:6379", CPU: 2.1, RSS: 96 << 20, MemPct: 0.6},
		{PID: 1, Name: "systemd", CPU: 0.1, RSS: 12 << 20, MemPct: 0.1},
	}
	s.Listeners = []metrics.Listener{
		{Proto: "tcp", Address: "0.0.0.0", Port: 22, PID: 812, Process: "sshd", Exposed: true},
		{Proto: "tcp", Address: "0.0.0.0", Port: 443, PID: 988, Process: "nginx", Exposed: true},
		{Proto: "tcp", Address: "0.0.0.0", Port: 6379, PID: 1544, Process: "redis-server", Exposed: true},
		{Proto: "tcp", Address: "127.0.0.1", Port: 3000, PID: 2201, Process: "node", Exposed: false},
		{Proto: "tcp", Address: "127.0.0.1", Port: 5432, PID: 1312, Process: "postgres", Exposed: false},
	}
	s.Time = time.Date(2026, 12, 13, 14, 32, 7, 0, time.UTC)
	return s
}

var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

type cell struct {
	r      rune
	fg, bg string
	bold   bool
}

// toSVG converts true-color ANSI text into an SVG "terminal window".
func toSVG(ansi string, cols int) string {
	const cw, lh, pad, top = 8.4, 18.0, 16.0, 34.0
	lines := strings.Split(ansi, "\n")
	fgDefault := "#c9d1e0"
	var b strings.Builder
	h := top + pad + lh*float64(len(lines))
	w := pad*2 + cw*float64(cols)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f">`, w, h, w, h)
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" rx="10" fill="#0b0d12"/><circle cx="20" cy="17" r="6" fill="#ff5f57"/><circle cx="40" cy="17" r="6" fill="#febc2e"/><circle cx="60" cy="17" r="6" fill="#28c840"/>`)
	b.WriteString(`<g font-family="ui-monospace,SFMono-Regular,Menlo,Consolas,monospace" font-size="14">`)
	for row, line := range lines {
		var cells []cell
		cur := cell{fg: fgDefault}
		idx := 0
		for _, m := range sgr.FindAllStringSubmatchIndex(line, -1) {
			for _, r := range line[idx:m[0]] {
				c := cur
				c.r = r
				cells = append(cells, c)
			}
			params := strings.Split(line[m[2]:m[3]], ";")
			for i := 0; i < len(params); i++ {
				switch p, _ := strconv.Atoi(params[i]); {
				case p == 0 || params[i] == "":
					cur = cell{fg: fgDefault}
				case p == 1:
					cur.bold = true
				case p == 39:
					cur.fg = fgDefault
				case p == 49:
					cur.bg = ""
				case (p == 38 || p == 48) && i+4 < len(params) && params[i+1] == "2":
					r, _ := strconv.Atoi(params[i+2])
					g, _ := strconv.Atoi(params[i+3])
					bl, _ := strconv.Atoi(params[i+4])
					col := fmt.Sprintf("#%02x%02x%02x", r, g, bl)
					if p == 38 {
						cur.fg = col
					} else {
						cur.bg = col
					}
					i += 4
				}
			}
			idx = m[1]
		}
		for _, r := range line[idx:] {
			c := cur
			c.r = r
			cells = append(cells, c)
		}
		y := top + pad + lh*float64(row)
		for i := 0; i < len(cells); {
			j := i
			for j < len(cells) && cells[j].fg == cells[i].fg && cells[j].bg == cells[i].bg && cells[j].bold == cells[i].bold {
				j++
			}
			x := pad + cw*float64(i)
			text := make([]rune, 0, j-i)
			for _, c := range cells[i:j] {
				text = append(text, c.r)
			}
			if cells[i].bg != "" {
				fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.0f" fill="%s"/>`, x, y-13, cw*float64(j-i), lh, cells[i].bg)
			}
			if strings.TrimSpace(string(text)) != "" {
				weight := ""
				if cells[i].bold {
					weight = ` font-weight="700"`
				}
				fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" fill="%s"%s textLength="%.1f" lengthAdjust="spacingAndGlyphs" xml:space="preserve">%s</text>`,
					x, y, cells[i].fg, weight, cw*float64(j-i), html.EscapeString(string(text)))
			}
			i = j
		}
	}
	b.WriteString("</g></svg>\n")
	return b.String()
}

func TestScreenshots(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	const w, h = 104, 34
	var m tea.Model = New(fakeSource, time.Second)
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	for i := 0; i < 160; i++ {
		m, _ = m.Update(snapMsg(demoSnapshot(i)))
	}
	shots := map[string][]string{"overview": nil, "processes": {"2"}, "ports": {"3"}}
	for name, keys := range shots {
		mm := m
		for _, k := range keys {
			mm, _ = mm.Update(key(k))
		}
		svg := toSVG(mm.View(), w)
		if err := os.WriteFile("../../docs/"+name+".svg", []byte(svg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
