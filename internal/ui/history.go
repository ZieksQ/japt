package ui

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"japt/internal/store"
)

// ---------------------------------------------------------------- state

type histTab int

const (
	tabAll histTab = iota
	tabTasks
)

type histRange int

const (
	rgToday histRange = iota
	rg7d
	rgMonth
	rgAll
)

var rangeNames = [...]string{"Today", "7 days", "This month", "All time"}

func parseTab(s string) histTab {
	if s == "tasks" {
		return tabTasks
	}
	return tabAll
}

func parseRange(s string) histRange {
	switch s {
	case "7d":
		return rg7d
	case "month":
		return rgMonth
	case "all":
		return rgAll
	}
	return rgToday
}

// span is the calendar window behind a range.
type span struct {
	from, to time.Time // [from, to), local midnights
	days     int
}

func dayStart(t time.Time) time.Time {
	y, mo, d := t.Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, t.Location())
}

// daysBetween counts whole calendar days from a to b (both midnights; DST safe).
func daysBetween(a, b time.Time) int { return int(math.Round(b.Sub(a).Hours() / 24)) }

func rangeSpan(r histRange, now, first time.Time, hasFirst bool) span {
	today := dayStart(now)
	sp := span{from: today, to: today.AddDate(0, 0, 1), days: 1}
	switch r {
	case rg7d:
		sp.from, sp.days = today.AddDate(0, 0, -6), 7
	case rgMonth:
		sp.from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		sp.days = now.Day()
	case rgAll:
		if hasFirst {
			sp.from = dayStart(first)
			sp.days = max(1, daysBetween(sp.from, sp.to))
		}
	}
	return sp
}

// summary is the work done inside a span.
type summary struct {
	focus, brk, pomos int
	activeDays, days  int
	perDay            []int // focus seconds per calendar day, oldest first
}

func summarize(ss []store.Session, sp span) summary {
	sum := summary{days: sp.days, perDay: make([]int, sp.days)}
	for _, s := range ss {
		i := daysBetween(sp.from, dayStart(s.Started))
		if i < 0 || i >= sp.days {
			continue
		}
		if s.Type != phWork {
			sum.brk += s.Actual
			continue
		}
		sum.focus += s.Actual
		sum.perDay[i] += s.Actual
		if s.Outcome == "completed" {
			sum.pomos++
		}
	}
	for _, v := range sum.perDay {
		if v > 0 {
			sum.activeDays++
		}
	}
	return sum
}

type averages struct {
	day, activeDay, week, month int
	showWeek, showMonth         bool
}

// avgs are rates over the whole span (idle days count), so a week of five
// busy days and two empty ones averages lower than "per active day".
func (s summary) avgs() averages {
	a := averages{day: s.focus / s.days}
	if s.activeDays > 0 {
		a.activeDay = s.focus / s.activeDays
	}
	a.week, a.showWeek = s.focus*7/s.days, s.days >= 7
	a.month, a.showMonth = int(float64(s.focus)*30.4375/float64(s.days)), s.days >= 28
	return a
}

// ---------------------------------------------------------------- loading

func (m *Model) openHistory() {
	m.stats, _ = m.db.History()
	todoTitle, todoWidth := "Left", 6
	if m.cfg.History.TodoDisplay == "ratio" {
		todoTitle, todoWidth = "Todos", 7
	}
	taskW := 18
	if m.w > 0 && m.w < 96 {
		taskW = max(8, 18-(96-m.w)/2)
	}
	cols := []table.Column{
		{Title: "Task", Width: taskW}, {Title: "Status", Width: 7}, {Title: "Pomos", Width: 6},
		{Title: "Focus", Width: 8}, {Title: "Break", Width: 8}, {Title: "Total", Width: 8},
		{Title: "+1m F", Width: 6}, {Title: "+1m B", Width: 6}, {Title: "Pauses", Width: 7},
		{Title: todoTitle, Width: todoWidth},
	}
	var rows []table.Row
	for _, s := range m.stats {
		todoCell := "-"
		if s.TodosTotal > 0 {
			if m.cfg.History.TodoDisplay == "ratio" {
				todoCell = fmt.Sprintf("%d/%d", s.TodosTotal-s.TodosUnchecked, s.TodosTotal)
			} else {
				todoCell = strconv.Itoa(s.TodosUnchecked)
			}
		}
		rows = append(rows, table.Row{
			s.Name, s.Status, strconv.Itoa(s.Pomodoros),
			fmtDur(s.FocusSecs), fmtDur(s.BreakSecs), fmtDur(s.FocusSecs + s.BreakSecs),
			strconv.Itoa(s.FocusExt), strconv.Itoa(s.BreakExt), strconv.Itoa(s.Pauses),
			todoCell,
		})
	}
	height := max(3, min(len(rows)+1, 6))
	m.tbl = table.New(table.WithColumns(cols), table.WithRows(rows), table.WithFocused(true), table.WithHeight(height))
	st := table.DefaultStyles()
	st.Header = st.Header.Bold(true).Foreground(m.sty.primary.GetForeground()).
		BorderStyle(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color(m.cfg.Theme.Border)).BorderBottom(true)
	st.Cell = st.Cell.Foreground(m.sty.text.GetForeground())
	st.Selected = lipgloss.NewStyle().Bold(true).Foreground(m.sty.accent.GetForeground())
	m.tbl.SetStyles(st)

	m.hTab, m.hRange = parseTab(m.cfg.History.Tab), parseRange(m.cfg.History.Range)
	m.loadSessions()
	m.loadRange()
	m.sc = scHistory
}

// loadSessions loads the graph data and the app list of the selected task.
func (m *Model) loadSessions() {
	m.sessions, m.taskApps = nil, nil
	if len(m.stats) == 0 {
		return
	}
	i := m.tbl.Cursor()
	if i >= 0 && i < len(m.stats) {
		id := m.stats[i].ID
		m.sessions, _ = m.db.SessionsFor(id)
		apps, _ := m.db.AppTotals(id, 0, store.NoLimit)
		m.taskApps = m.mergeApps(apps)
	}
}

// loadRange loads the "All" tab for the selected range.
func (m *Model) loadRange() {
	first, ok := m.db.FirstSession()
	m.span = rangeSpan(m.hRange, time.Now(), first, ok)
	ss, _ := m.db.SessionsBetween(m.span.from.Unix(), m.span.to.Unix())
	m.sum = summarize(ss, m.span)
	apps, _ := m.db.AppTotals(0, m.span.from.Unix(), m.span.to.Unix())
	m.rangeApps = m.mergeApps(apps)
}

// mergeApps applies [activity.names] and joins apps that end up with the same name.
func (m *Model) mergeApps(in []store.AppStat) []store.AppStat {
	names := map[string]string{}
	for k, v := range m.cfg.Activity.Names {
		names[strings.ToLower(strings.TrimSpace(k))] = v
	}
	sums := map[string]int{}
	for _, a := range in {
		n := a.App
		if v := names[strings.ToLower(a.App)]; v != "" {
			n = v
		}
		sums[n] += a.Secs
	}
	out := make([]store.AppStat, 0, len(sums))
	for n, s := range sums {
		out = append(out, store.AppStat{App: n, Secs: s})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Secs != out[j].Secs {
			return out[i].Secs > out[j].Secs
		}
		return out[i].App < out[j].App
	})
	return out
}

// ---------------------------------------------------------------- keys

func (m *Model) historyKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc", "q", "h":
		m.sc = scMenu
		return m, nil
	case "/":
		m.helpOpen = true
		return m, nil
	case "c":
		m.toggleCommands()
		return m, nil
	case "tab", "shift+tab":
		m.hTab = (m.hTab + 1) % 2
		return m, nil
	case "left", "right":
		if m.hTab == tabAll {
			d := 1
			if k.String() == "left" {
				d = len(rangeNames) - 1
			}
			m.hRange = (m.hRange + histRange(d)) % histRange(len(rangeNames))
			m.loadRange()
		}
		return m, nil
	}
	if m.hTab != tabTasks {
		return m, nil
	}
	var cmd tea.Cmd
	m.tbl, cmd = m.tbl.Update(k)
	m.loadSessions()
	return m, cmd
}

// ---------------------------------------------------------------- graph (per task)

type point struct{ focus, pauses, extF, extB float64 }

func buildPoints(ss []store.Session) []point {
	var pts []point
	for _, s := range ss {
		if s.Type == phWork {
			pts = append(pts, point{focus: float64(s.Actual) / 60, pauses: float64(s.Pauses), extF: float64(s.Ext)})
		} else if len(pts) > 0 {
			pts[len(pts)-1].extB += float64(s.Ext) // break extensions belong to the focus session before them
		}
	}
	return pts
}

func (m *Model) graph() string {
	pts := buildPoints(m.sessions)
	if len(pts) == 0 {
		return m.sty.muted.Render("No focus sessions recorded for this task yet.")
	}
	limit := 40
	if m.w > 0 {
		limit = max(10, min(40, m.w-26))
	}
	if len(pts) > limit {
		pts = pts[len(pts)-limit:]
	}
	n := len(pts)
	focus, pauses, extF, extB, strain := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	for i, p := range pts {
		focus[i], pauses[i], extF[i], extB[i] = p.focus, p.pauses, p.extF, p.extB
		strain[i] = p.pauses + p.extB // interruptions + needing longer breaks
	}
	row := func(label string, v []float64, st lipgloss.Style) string {
		return m.sty.muted.Render(fmt.Sprintf("%-11s", label)) + st.Render(spark(v)) +
			m.sty.muted.Render(fmt.Sprintf("  max %.0f", maxOf(v)))
	}
	lines := []string{
		m.sty.text.Bold(true).Render(fmt.Sprintf("Focus trend · last %d focus sessions", n)),
		row("Focus min", focus, m.sty.work),
		row("Pauses", pauses, m.sty.accent),
		row("+1m focus", extF, m.sty.short),
		row("+1m break", extB, m.sty.long),
		row("Strain", strain, m.sty.danger),
	}
	if n >= 4 {
		avg := func(v []float64) float64 {
			s := 0.0
			for _, x := range v {
				s += x
			}
			return s / float64(len(v))
		}
		a, b := avg(strain[:n/2]), avg(strain[n/2:])
		trend := m.sty.muted.Render("→ strain steady")
		switch {
		case b > a+0.5:
			trend = m.sty.danger.Render("↑ strain rising — consider longer breaks")
		case b < a-0.5:
			trend = m.sty.short.Render("↓ strain easing")
		}
		lines = append(lines, trend)
	}
	return strings.Join(lines, "\n")
}

// ---------------------------------------------------------------- views

// appsBlock lists the focused apps with time, share and a bar.
func (m *Model) appsBlock(title string, apps []store.AppStat) string {
	head := m.sty.text.Bold(true).Render(title)
	if len(apps) == 0 {
		msg := "No app activity recorded here yet."
		if !m.cfg.Activity.Enabled && !m.db.HasFocusLog() {
			msg = "App tracking is off. Set enabled = true under [activity] (or run: japt activity on)."
		}
		return head + "\n" + m.sty.muted.Render(msg)
	}
	total := 0
	for _, a := range apps {
		total += a.Secs
	}
	const barW = 12
	shown := min(len(apps), m.cfg.History.TopApps)
	lines := []string{head + m.sty.muted.Render("  total "+fmtDur(total))}
	for _, a := range apps[:shown] {
		pct := a.Secs * 100 / max(total, 1)
		f := min(barW, int(math.Round(float64(a.Secs)/float64(total)*barW)))
		bar := m.sty.work.Render(strings.Repeat(m.cfg.UI.BarFilled, f)) +
			m.sty.muted.Render(strings.Repeat(m.cfg.UI.BarEmpty, barW-f))
		lines = append(lines, fmt.Sprintf("%s %s %s %s",
			m.sty.text.Render(fmt.Sprintf("%-22s", trunc(a.App, 22))),
			m.sty.accent.Render(fmt.Sprintf("%8s", fmtDur(a.Secs))),
			m.sty.muted.Render(fmt.Sprintf("%3d%%", pct)), bar))
	}
	if rest := len(apps) - shown; rest > 0 {
		left := 0
		for _, a := range apps[shown:] {
			left += a.Secs
		}
		lines = append(lines, m.sty.muted.Render(fmt.Sprintf("+%d more · %s", rest, fmtDur(left))))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) tabsLine() string {
	var parts []string
	for i, n := range []string{"All", "Tasks"} {
		if histTab(i) == m.hTab {
			parts = append(parts, m.sty.primary.Bold(true).Render("["+n+"]"))
		} else {
			parts = append(parts, m.sty.muted.Render(" "+n+" "))
		}
	}
	return strings.Join(parts, " ")
}

func (m *Model) rangeLine() string {
	var parts []string
	for i, n := range rangeNames {
		if histRange(i) == m.hRange {
			parts = append(parts, m.sty.accent.Bold(true).Render(n))
		} else {
			parts = append(parts, m.sty.muted.Render(n))
		}
	}
	return m.sty.muted.Render("◂ ") + strings.Join(parts, m.sty.muted.Render(" · ")) + m.sty.muted.Render(" ▸")
}

func (m *Model) allView() string {
	s := m.sum
	lines := []string{m.rangeLine(), ""}
	if s.focus+s.brk == 0 {
		lines = append(lines, m.sty.muted.Render("No sessions in this range."))
	} else {
		head := fmt.Sprintf("Focus %s · Break %s · Pomodoros %d", fmtDur(s.focus), fmtDur(s.brk), s.pomos)
		if s.days > 1 {
			head += fmt.Sprintf(" · Active days %d/%d", s.activeDays, s.days)
		}
		lines = append(lines, m.sty.text.Render(head))
		if s.days > 1 {
			a := s.avgs()
			avg := fmt.Sprintf("Avg per day %s · per active day %s", fmtDur(a.day), fmtDur(a.activeDay))
			if a.showWeek {
				avg += " · per week " + fmtDur(a.week)
			}
			if a.showMonth {
				avg += " · per month " + fmtDur(a.month)
			}
			lines = append(lines, m.sty.muted.Render(avg))

			n := min(len(s.perDay), 30)
			if m.w > 0 {
				n = min(len(s.perDay), max(7, min(n, m.w-30))) // never more days than the range has
			}
			days := make([]float64, n)
			for i, v := range s.perDay[len(s.perDay)-n:] {
				days[i] = float64(v)
			}
			lines = append(lines, "",
				m.sty.muted.Render(fmt.Sprintf("%-11s", "Focus/day"))+m.sty.work.Render(spark(days))+
					m.sty.muted.Render("  last "+strconv.Itoa(n)+"d · best "+fmtDur(int(maxOf(days)))))
		}
	}
	lines = append(lines, "", m.appsBlock("Focused apps · "+strings.ToLower(rangeNames[m.hRange]), m.rangeApps))
	return strings.Join(lines, "\n")
}

func (m *Model) tasksView() string {
	if len(m.stats) == 0 {
		return m.sty.muted.Render("Nothing here yet.")
	}
	var f, br int
	for _, s := range m.stats {
		f += s.FocusSecs
		br += s.BreakSecs
	}
	name := m.stats[m.tbl.Cursor()].Name
	return m.sty.text.Render(fmt.Sprintf("Focus %s · Break %s · Total %s", fmtDur(f), fmtDur(br), fmtDur(f+br))) + "\n\n" +
		m.tbl.View() + "\n\n" + m.graph() + "\n\n" +
		m.appsBlock("Focused apps · "+trunc(name, 30), m.taskApps)
}

func (m *Model) historyView() string {
	var b strings.Builder
	b.WriteString(m.sty.primary.Bold(true).Render("History") + "   " + m.tabsLine() + "\n\n")
	if m.hTab == tabAll {
		b.WriteString(m.allView())
		if m.cfg.UI.ShowCommands {
			b.WriteString("\n\n" + m.hint("tab tasks · ←/→ range · / cmds · esc back"))
		}
	} else {
		b.WriteString(m.tasksView())
		if m.cfg.UI.ShowCommands {
			b.WriteString("\n\n" + m.hint("↑/↓ select task · tab all · / cmds · esc back"))
		}
	}
	st := lipgloss.NewStyle().Padding(1, 2)
	if m.w > 0 {
		st = st.MaxWidth(m.w)
	}
	if m.h > 0 {
		st = st.MaxHeight(m.h)
	}
	out := st.Render(b.String())
	if m.w > 0 && m.h > 0 {
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Top, out)
	}
	return out
}

// trackLine is the one-line app-tracking status on the timer screen.
func (m *Model) trackLine() string {
	st := m.rec.Status()
	switch {
	case !st.Active:
		return ""
	case st.Err != "":
		return "⌖ " + trunc(st.Err, 56)
	case st.Backend == "":
		return "⌖ looking for a window manager…"
	case st.App == "":
		return "⌖ " + st.Backend
	}
	return "⌖ " + st.Backend + " · " + trunc(st.App, 32)
}
