package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/nickdirienzo/paddock/internal/paddock"
	"golang.org/x/term"
)

type inboxRow struct {
	paddock.AccessRequest
	taskLabel string
	inactive  bool
}

type inboxQueue struct {
	rows       []inboxRow
	ignored    map[string]bool
	generation int
	err        error
}

// Read the same pending projection as "access pending", including requests
// belonging to stopped tasks. The host poller maintains it between visits.
func readInbox(ctx context.Context, service paddock.Service, forceRefresh bool) inboxQueue {
	var syncErr error
	poller, err := service.Store.GitHubPollerStatus()
	if err != nil {
		syncErr = err
	}
	if forceRefresh || (err == nil && !poller.Running) {
		syncErr = errors.Join(syncErr, service.SyncRunningAccess(ctx))
	}
	requests, err := service.Store.ListAccess("", "pending")
	ignored, prefErr := service.Store.IgnoredInboxRequests()
	result := inboxQueue{err: errors.Join(syncErr, err, prefErr), ignored: ignored}
	slices.Reverse(requests)
	type taskSummary struct {
		label    string
		inactive bool
	}
	tasks := map[string]taskSummary{}
	for _, r := range requests {
		task, ok := tasks[r.TaskID]
		if !ok {
			task.label = short(r.TaskID)
			if t, e := service.Store.Get(r.TaskID); e == nil {
				if t.Prompt != "" {
					task.label = strings.SplitN(strings.TrimSpace(t.Prompt), "\n", 2)[0] + " · " + task.label
				}
				task.inactive = t.Status == "stopped" || t.Status == "failed" || t.Status == "interrupted"
			}
			tasks[r.TaskID] = task
		}
		result.rows = append(result.rows, inboxRow{r, task.label, task.inactive})
	}
	return result
}

// Keep each asynchronous command's registry handle alive until it finishes,
// including when the operator closes the pane during a refresh.
type inboxClient struct {
	ctx                      context.Context
	home, executable, caller string
}

func (c inboxClient) command(page string, fn func(paddock.Service) tea.Msg) tea.Cmd {
	return func() tea.Msg {
		store, err := paddock.OpenStore(c.home)
		if err != nil {
			return inboxFailure{page, err}
		}
		defer store.Close()
		return fn(paddock.Service{Store: store, Executable: c.executable})
	}
}

type inboxFailure struct {
	page string
	err  error
}
type inboxTick time.Time

func nextInboxTick() tea.Cmd {
	return tea.Tick(10*time.Second, func(t time.Time) tea.Msg { return inboxTick(t) })
}

type inboxModel struct {
	client                   inboxClient
	rows                     []inboxRow
	snapshot                 inboxQueue
	showIgnored              bool
	ignoredCount, generation int
	reviewCount              int
	editKeys                 []string
	editScope                string
	index, width, height     int
	page                     string // queue, review, reason, result
	busy, notice             string
	loading                  bool
	row                      inboxRow
	view                     *paddock.AccessView
	body                     string
	scroll                   viewport.Model
	reason                   textinput.Model
}

func runAccessInbox(service paddock.Service, out io.Writer) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return fmt.Errorf("access inbox needs an interactive terminal")
	}
	caller, err := paddock.LocalCaller()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &inboxModel{client: inboxClient{ctx, service.Store.Home, service.Executable, caller},
		page: "queue", width: 50, height: 20, scroll: viewport.New(50, 16), reason: textinput.New()}
	m.reason.Placeholder = "Why decline this request?"
	m.reason.CharLimit = 1024
	_, err = tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(out)).Run()
	return err
}

func (m *inboxModel) queue(forceRefresh bool) tea.Cmd {
	if m.loading {
		return nil
	}
	m.loading = true
	generation := m.generation
	return m.client.command("queue", func(s paddock.Service) tea.Msg {
		q := readInbox(m.client.ctx, s, forceRefresh)
		q.generation = generation
		return q
	})
}

func (m *inboxModel) Init() tea.Cmd { return tea.Batch(m.queue(false), nextInboxTick()) }

func (m *inboxModel) openReview() tea.Cmd {
	if m.index < 0 || m.index >= len(m.rows) {
		return nil
	}
	m.row = m.rows[m.index]
	m.page, m.busy, m.view = "review", "Checking request with OpenShell…", nil
	m.setBody("")
	task, request := m.row.TaskID, m.row.ID
	return m.client.command("review", func(s paddock.Service) tea.Msg {
		return s.ShowAccessV1(m.client.ctx, task, request, true)
	})
}

func (m *inboxModel) allows(action string) bool {
	return m.view != nil && m.view.Actionable && slices.Contains(m.view.SupportedDecisions, action)
}

func (m *inboxModel) decide(action, reason string) tea.Cmd {
	if m.busy != "" || !m.allows(action) {
		return nil
	}
	// Capture the revision displayed to this person before starting any I/O.
	request := m.view.ID
	input := paddock.AccessDecisionInput{ProtocolVersion: 1, TaskID: m.view.TaskID, Revision: m.view.Revision,
		Decision: action, Reason: reason, Actor: paddock.AccessActor{Source: "local-operator", UserID: m.client.caller},
		ExternalID: "inbox:" + rand.Text()}
	m.busy = "Submitting decision…"
	m.view = nil
	m.page = "review"
	return m.client.command("review", func(s paddock.Service) tea.Msg { return s.DecideAccessV1(m.client.ctx, request, input) })
}

func inboxText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r != '\n' && !unicode.IsPrint(r) {
			fmt.Fprintf(&b, "\\u{%x}", r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (m *inboxModel) setBody(s string) {
	m.body = inboxText(s)
	m.resize()
	m.scroll.GotoTop()
}

func (m *inboxModel) resize() {
	m.scroll.Width, m.scroll.Height = max(1, m.width), max(1, m.height-4)
	m.scroll.SetContent(ansi.Hardwrap(m.body, m.scroll.Width, true))
	m.reason.Width = max(1, m.width-4)
}

func (m *inboxModel) show(r paddock.AccessShowResponse) {
	m.busy, m.view = "", nil
	v := r.Request
	parts := []string{m.row.taskLabel}
	if m.row.TPReviewStatus != "" && v != nil && m.row.ReviewRevision == v.Revision {
		parts = append(parts, "Team Principal review delivery: "+m.row.TPReviewStatus)
	}
	if v != nil && v.ID == m.row.ID && v.TaskID == m.row.TaskID && v.Review != nil {
		if m.row.ReviewRevision != "" && m.row.ReviewRevision == v.Revision && m.row.InboxOperation != "" {
			parts = append(parts, m.row.InboxOperation)
		}
		if !m.showIgnored && v.Revision != "" {
			m.row.ReviewRevision = v.Revision
		}
		parts = append(parts, v.Review.Summary)
		if v.Error != nil {
			parts = append(parts, v.Error.Message)
		}
		// Show the stated purpose before the IDs and complete policy document.
		for _, detail := range v.Review.Details {
			if strings.HasPrefix(detail, "Purpose: ") {
				parts = append(parts, detail)
			}
		}
		for _, detail := range v.Review.Details {
			if !strings.HasPrefix(detail, "Purpose: ") {
				parts = append(parts, detail)
			}
		}
		if v.Outcome != nil {
			parts = append(parts, v.Outcome.Summary)
		}
		if r.Error == nil && r.Refresh.State == "fresh" {
			m.view = v
		}
	} else {
		parts = append(parts, "Requested destination: "+m.row.Endpoints, "Purpose: "+m.row.Rationale)
	}
	if r.Error != nil {
		parts = append(parts, r.Error.Message)
	}
	if !m.allows("reject") {
		parts = append(parts, "Reject unavailable. Rejection requires a fresh pending request and a backend that can decline it without revoking an existing grant.")
	}
	m.setBody(strings.Join(parts, "\n\n"))
}

func (m *inboxModel) acceptQueue(q inboxQueue) {
	m.loading = false
	m.snapshot = q
	m.notice = ""
	if q.err != nil {
		m.notice = "Refresh incomplete: " + oneLine(inboxText(q.err.Error()))
	}
	m.filterRows()
}

func (m *inboxModel) filterRows() {
	previous := ""
	if m.index < len(m.rows) {
		previous = m.rows[m.index].ID
	}
	m.rows, m.ignoredCount, m.reviewCount = nil, 0, 0
	for _, row := range m.snapshot.rows {
		ignored := m.snapshot.ignored[row.InboxKey()]
		if ignored {
			m.ignoredCount++
		} else if row.InboxReviewable {
			m.reviewCount++
		}
		if ignored == m.showIgnored {
			m.rows = append(m.rows, row)
		}
	}
	if !m.showIgnored {
		sort.SliceStable(m.rows, func(i, j int) bool { return m.rows[i].InboxReviewable && !m.rows[j].InboxReviewable })
	}
	m.index = max(0, min(m.index, len(m.rows)-1))
	for i, row := range m.rows {
		if row.ID == previous {
			m.index = i
			break
		}
	}
}

// Freeze the displayed keys before confirmation. New arrivals and changed
// revisions stay visible even when another pane refreshes during the prompt.
func (m *inboxModel) edit(scope string) tea.Cmd {
	if m.page != "review" && len(m.rows) == 0 {
		return nil
	}
	m.editScope, m.editKeys = scope, nil
	switch scope {
	case "request":
		row := m.row
		if m.page == "queue" {
			row = m.rows[m.index]
		}
		m.editKeys = []string{row.InboxKey()}
		return m.saveEdits()
	case "task", "all", "inactive":
		for _, row := range m.rows {
			if scope == "all" || (scope == "task" && row.TaskID == m.rows[m.index].TaskID) || (scope == "inactive" && row.inactive) {
				m.editKeys = append(m.editKeys, row.InboxKey())
			}
		}
		if len(m.editKeys) == 0 {
			m.notice = "No requests from inactive tasks."
			return nil
		}
		m.page = "confirm"
	}
	return nil
}

type inboxEdited struct {
	keys []string
	hide bool
	err  error
}

func (m *inboxModel) saveEdits() tea.Cmd {
	keys, hide := m.editKeys, !m.showIgnored
	m.generation++
	m.loading = false
	m.busy = "Saving inbox…"
	return m.client.command("edit", func(s paddock.Service) tea.Msg {
		return inboxEdited{keys, hide, s.Store.SetInboxIgnored(keys, hide)}
	})
}

func (m *inboxModel) back() tea.Cmd {
	m.page, m.view = "queue", nil
	return m.queue(false)
}

func (m *inboxModel) pageSize() int { return max(1, (m.height-5)/3) }

func (m *inboxModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
		m.resize()
	case inboxQueue:
		if v.generation == m.generation {
			m.acceptQueue(v)
		}
	case inboxEdited:
		m.page, m.busy, m.view = "queue", "", nil
		if v.err != nil {
			m.notice = "Could not save: " + oneLine(inboxText(v.err.Error()))
			break
		}
		if m.snapshot.ignored == nil {
			m.snapshot.ignored = map[string]bool{}
		}
		for _, key := range v.keys {
			if v.hide {
				m.snapshot.ignored[key] = true
			} else {
				delete(m.snapshot.ignored, key)
			}
		}
		m.filterRows()
		return m, m.queue(false)
	case inboxTick:
		if m.page == "queue" && !m.loading && m.busy == "" {
			return m, tea.Batch(m.queue(false), nextInboxTick())
		}
		return m, nextInboxTick()
	case paddock.AccessShowResponse:
		m.show(v)
	case paddock.AccessDecisionResponse:
		m.busy, m.page = "", "result"
		result := v.WithOutcome()
		message := result.Outcome.Summary
		if result.Outcome.State == "unresolved" {
			message += "\n\nCheck the receipt with paddock access reconcile " + m.row.ID + " --task " + m.row.TaskID + " --json."
		}
		m.setBody(message)
	case inboxFailure:
		if v.page == "queue" || v.page == "edit" {
			if v.page == "edit" {
				m.busy, m.page = "", "queue"
			}
			m.loading = false
			m.notice = inboxText(v.err.Error())
		} else {
			m.busy = ""
			m.page = "result"
			m.setBody(v.err.Error())
		}
	case tea.MouseMsg:
		if m.busy == "" && v.Action == tea.MouseActionPress && v.Button == tea.MouseButtonLeft {
			if m.page == "queue" && v.Y >= 1 && v.Y < 1+3*m.pageSize() {
				i := m.index/m.pageSize()*m.pageSize() + (v.Y-1)/3
				if i < len(m.rows) {
					m.index = i
					return m, m.openReview()
				}
			}
			if m.page == "review" && v.Y == 1+m.scroll.Height {
				approveButton, rejectButton := m.buttons()
				if v.X < len(approveButton) {
					return m, m.decide("approve", "")
				}
				editX := len(approveButton) + len(rejectButton) + 4
				if v.X >= editX && v.X < editX+len("[I] "+m.editLabel()) {
					return m, m.edit("request")
				}
				if v.X >= len(approveButton)+2 && v.X < len(approveButton)+2+len(rejectButton) {
					return m, m.startReason()
				}
			}
		}
		if m.page == "queue" && v.Button == tea.MouseButtonWheelDown {
			m.move(1)
		}
		if m.page == "queue" && v.Button == tea.MouseButtonWheelUp {
			m.move(-1)
		}
	case tea.KeyMsg:
		k := v.String()
		if k == "ctrl+c" || (k == "q" && m.page != "reason") {
			return m, tea.Quit
		}
		if m.busy != "" {
			return m, nil
		}
		switch m.page {
		case "confirm":
			switch k {
			case "esc":
				m.page, m.editKeys = "queue", nil
			case "enter":
				return m, m.saveEdits()
			}
		case "queue":
			switch k {
			case "tab":
				m.showIgnored = !m.showIgnored
				m.filterRows()
				m.index = 0
			case "i":
				return m, m.edit("request")
			case "b":
				return m, m.edit("all")
			case "t":
				return m, m.edit("task")
			case "s":
				return m, m.edit("inactive")
			case "esc":
				return m, tea.Quit
			case "up", "k":
				m.move(-1)
			case "down", "j":
				m.move(1)
			case "pgup":
				m.move(-m.pageSize())
			case "pgdown":
				m.move(m.pageSize())
			case "enter":
				return m, m.openReview()
			case "r":
				return m, m.queue(true)
			}
		case "review":
			switch k {
			case "i":
				return m, m.edit("request")
			case "esc":
				return m, m.back()
			case "a":
				return m, m.decide("approve", "")
			case "r":
				return m, m.startReason()
			}
		case "reason":
			switch k {
			case "esc":
				m.page = "review"
				return m, nil
			case "enter":
				if reason := strings.TrimSpace(m.reason.Value()); reason != "" {
					return m, m.decide("reject", reason)
				}
				return m, nil
			}
		case "result":
			if k == "esc" || k == "enter" {
				return m, m.back()
			}
		}
	}
	var cmd tea.Cmd
	switch m.page {
	case "review", "result":
		m.scroll, cmd = m.scroll.Update(msg)
	case "reason":
		m.reason, cmd = m.reason.Update(msg)
	}
	return m, cmd
}

func (m *inboxModel) move(n int) { m.index = max(0, min(len(m.rows)-1, m.index+n)) }

func (m *inboxModel) startReason() tea.Cmd {
	if !m.allows("reject") {
		return nil
	}
	m.page = "reason"
	m.reason.Reset()
	return m.reason.Focus()
}

func (m *inboxModel) buttons() (string, string) {
	approve, reject := "[A] Approve", "[R] Reject"
	if !m.allows("approve") {
		approve = "Approve (off)"
	}
	if !m.allows("reject") {
		reject = "Reject (off)"
	}
	return approve, reject
}

var inboxHeading = lipgloss.NewStyle().Bold(true)
var inboxSelected = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
var inboxDim = lipgloss.NewStyle().Faint(true)

func (m *inboxModel) line(s string) string {
	return ansi.Truncate(oneLine(inboxText(s)), max(1, m.width), "…")
}

func (m *inboxModel) editLabel() string {
	if m.showIgnored {
		return "Restore"
	}
	return "Ignore"
}

func (m *inboxModel) View() string {
	if m.page == "confirm" {
		group := "across all tasks"
		if m.editScope == "task" {
			group = "from the selected task"
		} else if m.editScope == "inactive" {
			group = "from stopped, failed, or interrupted tasks"
		}
		summary := fmt.Sprintf("%s %d requests %s?", m.editLabel(), len(m.editKeys), group)
		return inboxHeading.Render(ansi.Hardwrap(summary, max(1, m.width), true)) +
			"\n\n" + ansi.Hardwrap("This changes only your local inbox. New and changed requests stay visible.", max(1, m.width), true) +
			"\n\n" + m.line("Enter Confirm · Esc Cancel")
	}
	if m.page == "queue" {
		heading := fmt.Sprintf("%d to review · %d other · %d ignored", m.reviewCount, len(m.snapshot.rows)-m.ignoredCount-m.reviewCount, m.ignoredCount)
		if m.showIgnored {
			heading = fmt.Sprintf("Ignored requests · %d", m.ignoredCount)
		}
		lines := []string{inboxHeading.Render(m.line(heading))}
		start := m.index / m.pageSize() * m.pageSize()
		for i := start; i < min(len(m.rows), start+m.pageSize()); i++ {
			row := m.rows[i]
			label := m.line(row.taskLabel)
			if row.InboxReviewable && !m.showIgnored {
				label = "Review · " + label
			}
			title := "  " + label
			if i == m.index {
				title = inboxSelected.Render("› " + label)
			}
			dest, why := row.Endpoints, row.Rationale
			if row.InboxOperation != "" {
				dest = row.InboxOperation
			}
			if dest == "" {
				dest = "Destination unavailable"
			}
			if why == "" {
				why = "No reason supplied"
			}
			lines = append(lines, ansi.Truncate(title, m.width, "…"), m.line("→ "+dest), inboxDim.Render(m.line(why)))
		}
		if len(m.rows) == 0 && !m.loading && m.notice == "" {
			empty := "No pending requests in your inbox."
			if m.showIgnored {
				empty = "No ignored requests."
			}
			lines = append(lines, m.line(empty))
		}
		status := m.notice
		if m.loading {
			status = "Refreshing requests…"
		}
		if status != "" {
			lines = append(lines, m.line(status))
		}
		tab := "Ignored"
		if m.showIgnored {
			tab = "Inbox"
		}
		lines = append(lines, m.line("I "+m.editLabel()+" · S Inactive · B All"), m.line("T Task · Tab "+tab+" · Enter Review"), inboxDim.Render(m.line("↑↓ Select · R Refresh · Q Close")))
		return strings.Join(lines, "\n")
	}
	if m.page == "reason" {
		return inboxHeading.Render("Reject request") + "\n" + m.line(m.row.taskLabel) + "\n\n" + m.reason.View() + "\n" + m.line("Enter Reject · Esc Cancel")
	}
	title := "Review request"
	controls := m.busy
	if m.page == "result" {
		title = "Decision result"
		controls = "Enter  Back to requests"
	}
	if m.page == "review" && m.busy == "" {
		approve, reject := m.buttons()
		if !m.allows("approve") {
			approve = inboxDim.Render(approve)
		}
		if !m.allows("reject") {
			reject = inboxDim.Render(reject)
		}
		controls = approve + "  " + reject + "  [I] " + m.editLabel()
	}
	return inboxHeading.Render(title) + "\n" + m.scroll.View() + "\n" + ansi.Truncate(controls, max(1, m.width), "…") + "\n" + inboxDim.Render(m.line("↑↓ Scroll · Esc Back · Q Close"))
}
