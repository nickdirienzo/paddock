package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/nickdirienzo/paddock/internal/paddock"
)

func TestInboxListsPendingAcrossTasksIncludingStopped(t *testing.T) {
	store, err := paddock.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dir := filepath.Join(store.Home, "access")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{strings.Repeat("a", 24), strings.Repeat("b", 24), strings.Repeat("c", 24)} {
		task := paddock.Task{ID: id, Prompt: "Build " + id, Status: "stopped", Runtime: "openshell"}
		if err = store.Insert(task); err != nil {
			t.Fatal(err)
		}
		record := struct {
			Version int `json:"version"`
			paddock.AccessRequest
		}{1, paddock.AccessRequest{TaskID: id, ID: id[:8] + "-1111-4111-8111-111111111111", Status: "pending", Sandbox: id, Endpoints: "example.test:443", Rationale: "Run tests"}}
		if i == 2 {
			record.Status = "approved"
		}
		body, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, record.ID+".json"), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	result := readInbox(context.Background(), paddock.Service{Store: store}, false)
	if result.err != nil || len(result.rows) != 2 || !strings.HasPrefix(result.rows[0].taskLabel, "Build b") {
		t.Fatalf("queue: %+v", result)
	}
	m := inboxModel{width: 55, height: 24, page: "queue"}
	m.acceptQueue(result)
	m.move(1)
	m.acceptQueue(inboxQueue{rows: result.rows[1:]})
	if m.index != 0 || !strings.Contains(m.View(), "Run tests") || !strings.Contains(m.View(), "example.test:443") {
		t.Fatal(m.View())
	}
}

func TestInboxRequiresFreshMatchingReviewAndSupportedDecision(t *testing.T) {
	m := inboxModel{width: 35, height: 12, page: "review", scroll: viewport.New(35, 8), reason: textinput.New(),
		row: inboxRow{AccessRequest: paddock.AccessRequest{ID: "r1", TaskID: "t1"}, taskLabel: "Task"}}
	view := &paddock.AccessView{ID: "r1", TaskID: "t1", Status: "pending", Actionable: true, Revision: "seen",
		Review:             &paddock.AccessReview{Summary: "Network access requested", Details: []string{"Requested access:\n" + strings.Repeat("abcdef", 70) + "END", "Purpose: test\x1b[2J"}},
		SupportedDecisions: []string{"approve"}}
	response := paddock.AccessShowResponse{Request: view, Refresh: paddock.AccessRefresh{State: "fresh"}}
	m.show(response)
	if !m.allows("approve") || m.allows("reject") || strings.Contains(m.body, "\x1b") || !strings.Contains(m.body, "END") {
		t.Fatal(m.body)
	}
	m.scroll.GotoBottom()
	if !strings.Contains(m.scroll.View(), "Reject unavailable") || !strings.Contains(m.View(), "Reject (off)") {
		t.Fatal(m.View())
	}
	_, rejectCmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if rejectCmd != nil || m.page != "review" {
		t.Fatal("unsupported rejection enabled")
	}
	response.Refresh.State = "error"
	m.show(response)
	if m.allows("approve") || m.decide("approve", "") != nil {
		t.Fatal("failed refresh left review actionable")
	}
	view.TaskID = "different task"
	response.Refresh.State = "fresh"
	m.show(response)
	if m.allows("approve") {
		t.Fatal("enabled decision for different task")
	}
	view.TaskID = "t1"
	view.SupportedDecisions = []string{"reject"}
	m.show(response)
	m.startReason()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || m.page != "reason" {
		t.Fatal("rejected without a reason")
	}
	m.reason.SetValue("Decline this request")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || m.view != nil || m.decide("reject", "again") != nil {
		t.Fatal("duplicate submission was possible")
	}
}

func TestInboxBulkIgnoresOnlyConfirmedRevisionsAndRestoresThem(t *testing.T) {
	home := t.TempDir()
	m := inboxModel{client: inboxClient{ctx: context.Background(), home: home}, page: "queue"}
	row := func(task, id, revision string, inactive bool) inboxRow {
		return inboxRow{AccessRequest: paddock.AccessRequest{TaskID: task, ID: id, ReviewRevision: revision}, inactive: inactive}
	}
	a, b, c := row("t1", "r1", "v1", true), row("t1", "r2", "v1", true), row("t2", "r3", "v1", false)
	revised, arrived := row("t1", "r2", "v2", true), row("t1", "r4", "v1", true)
	m.acceptQueue(inboxQueue{rows: []inboxRow{a, b, c}})
	m.edit("inactive")
	if m.page != "confirm" || len(m.editKeys) != 2 {
		t.Fatal(m.editKeys)
	}
	// An in-flight refresh arrives after confirmation opens.
	rows := []inboxRow{arrived, revised, c, a}
	m.Update(inboxQueue{rows: rows})
	_, save := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if save == nil {
		t.Fatal("missing save")
	}
	m.Update(save())
	if len(m.rows) != 3 || m.ignoredCount != 1 {
		t.Fatal(m.rows, m.ignoredCount)
	}
	m.Update(inboxQueue{rows: rows, generation: 0})
	if len(m.rows) != 3 {
		t.Fatal("stale refresh restored ignored requests")
	}
	store, err := paddock.OpenStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ignored, err := store.IgnoredInboxRequests()
	if err != nil || len(ignored) != 2 || !ignored[a.InboxKey()] || !ignored[b.InboxKey()] {
		t.Fatal(ignored, err)
	}
	reopened := inboxModel{client: m.client, page: "queue"}
	reopened.acceptQueue(inboxQueue{rows: rows, ignored: ignored})
	reopened.Update(tea.KeyMsg{Type: tea.KeyTab})
	if len(reopened.rows) != 1 || reopened.rows[0].ID != a.ID {
		t.Fatal(reopened.rows)
	}
	restore := reopened.edit("request")
	reopened.Update(restore())
	ignored, err = store.IgnoredInboxRequests()
	if err != nil || ignored[a.InboxKey()] || !ignored[b.InboxKey()] {
		t.Fatal(ignored, err)
	}
}

func TestInboxIgnoreLegacyRevision(t *testing.T) {
	r := paddock.AccessRequest{ID: "request", TaskID: "task", Sandbox: "sandbox", Endpoints: "example.test:443"}
	key := r.InboxKey()
	r.UpdatedAt = "refreshed"
	r.Hits = "9"
	if key != r.InboxKey() {
		t.Fatal("poll counters changed ignore identity")
	}
	r.Rationale = "different purpose"
	if key == r.InboxKey() {
		t.Fatal("changed legacy request stayed hidden")
	}
}

func TestInboxPrioritizesReviewableRequestsWithoutChangingBulkScope(t *testing.T) {
	row := func(id string, review bool) inboxRow {
		return inboxRow{AccessRequest: paddock.AccessRequest{TaskID: "task", ID: id, ReviewRevision: "v1", InboxReviewable: review}}
	}
	a, b, c, d := row("a", false), row("b", true), row("c", true), row("d", true)
	m := inboxModel{page: "queue", width: 60, height: 25}
	m.acceptQueue(inboxQueue{rows: []inboxRow{a, b, c, d}, ignored: map[string]bool{c.InboxKey(): true}})
	if m.reviewCount != 2 || len(m.rows) != 3 || m.rows[0].ID != "b" || m.rows[1].ID != "d" || m.rows[2].ID != "a" ||
		!strings.Contains(m.View(), "2 to review · 1 other · 1 ignored") {
		t.Fatal(m.View())
	}
	m.edit("all")
	if len(m.editKeys) != 3 {
		t.Fatal(m.editKeys)
	}
}
