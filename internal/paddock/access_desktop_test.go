package paddock

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopAccessReviewAndConfirmation(t *testing.T) {
	s, task, backend, id := accessReviewFixture(t)
	rows, err := s.SyncAccess(t.Context(), task)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	key := rows[0].InboxKey()
	review, err := s.DesktopAccess(t.Context(), "review", key)
	if err != nil || !review.CanApprove || backend.approveCalls != 0 {
		t.Fatal(review, err)
	}
	for _, detail := range []string{task.ID, task.OpenShell.ID, "/packages/**", "/usr/bin/node", "Read packages"} {
		if !strings.Contains(review.Message, detail) {
			t.Fatalf("missing %q from %s", detail, review.Message)
		}
	}
	for range 2 {
		outcome, err := s.DesktopAccess(t.Context(), "approve", key)
		if err != nil || outcome.CanApprove || !strings.Contains(outcome.Message, "Access: approved") {
			t.Fatal(outcome, err)
		}
	}
	if backend.approveCalls != 1 || backend.approvedToken != "captured-review-token" {
		t.Fatal("duplicate or unbound grant")
	}
	if _, err := s.DesktopAccess(t.Context(), "review", key); err == nil {
		t.Fatal("reopened resolved request", id)
	}
}

func TestDesktopAccessChangedAfterReview(t *testing.T) {
	s, task, backend, id := accessReviewFixture(t)
	input := accessReviewInput(t, s, task, id)
	key := task.ID + "/" + id + "/" + input.Revision
	chunk := &backend.inspection.Chunks[0]
	chunk.Rule = json.RawMessage(strings.ReplaceAll(string(chunk.Rule), "/packages/**", "/**"))
	outcome, err := s.DesktopAccess(t.Context(), "approve", key)
	if err != nil || backend.approveCalls != 0 || !strings.Contains(outcome.Message, "stale") {
		t.Fatal(outcome, err)
	}
	for _, action := range []string{"review", "ignore", "dismiss"} {
		if _, err := s.DesktopAccess(t.Context(), action, key); err == nil {
			t.Fatal("accepted stale or unknown action", action)
		}
	}
}

func TestDesktopAccessIgnoreOffline(t *testing.T) {
	s, task, backend, id := accessReviewFixture(t)
	input := accessReviewInput(t, s, task, id)
	key := task.ID + "/" + id + "/" + input.Revision
	backend.inspectErr = errors.New("offline")
	if r, err := s.DesktopAccess(t.Context(), "review", key); err == nil || r.CanApprove {
		t.Fatal("enabled cached approval", r, err)
	}
	if _, err := s.DesktopAccess(t.Context(), "ignore", key); err != nil {
		t.Fatal(err)
	}
	ignored, err := s.Store.IgnoredInboxRequests()
	if err != nil || len(ignored) != 1 || !ignored[key] {
		t.Fatal(ignored, err)
	}
	backend.inspectErr = nil
	backend.inspection.Chunks[0].ReviewToken = "new"
	backend.inspection.ExactRuleBound = false
	rows, err := s.SyncAccess(t.Context(), task)
	if err != nil || len(rows) != 1 || ignored[rows[0].InboxKey()] || backend.approveCalls != 0 {
		t.Fatal(rows, err)
	}
	if r, err := s.DesktopAccess(t.Context(), "review", rows[0].InboxKey()); err != nil || r.CanApprove {
		t.Fatal("enabled unsupported approval", r, err)
	}
}

func TestDesktopAccessPostsIndividualNotices(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "paddock")
	helper := filepath.Join(dir, "Paddock.app", "Contents", "MacOS", "Paddock")
	if err := os.MkdirAll(filepath.Dir(helper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOTICE_FILE", filepath.Join(dir, "notices"))
	if err := os.WriteFile(helper, []byte(`#!/bin/sh
[ "$1" = "--post" ] || exit 1
cat > "$NOTICE_FILE"
`), 0700); err != nil {
		t.Fatal(err)
	}
	s, task, backend, _ := accessReviewFixture(t)
	second := backend.inspection.Chunks[0]
	second.ID = newAccessUUID()
	backend.inspection.Chunks = append(backend.inspection.Chunks, second)
	rows, err := s.SyncAccess(t.Context(), task)
	if err != nil || len(rows) != 2 || !postAccessNotifications(t.Context(), exe, s.Store.Home, rows) {
		t.Fatal(rows, err)
	}
	data, err := os.ReadFile(os.Getenv("NOTICE_FILE"))
	var notices []desktopNotice
	if err != nil || json.Unmarshal(data, &notices) != nil || len(notices) != 2 || strings.Contains(string(data), second.ReviewToken) {
		t.Fatal(string(data), err)
	}
	for i, notice := range notices {
		if notice.Key != rows[i].InboxKey() || notice.Home != s.Store.Home || !strings.Contains(notice.Body, "registry.example:443") {
			t.Fatal(notice)
		}
	}
}
