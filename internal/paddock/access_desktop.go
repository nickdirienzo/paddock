package paddock

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Only the routing key and a short preview go to Notification Center. In
// particular, don't serialize the ledger, review token or decision input.
type desktopNotice struct {
	Home  string `json:"home"`
	Key   string `json:"key"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

func postAccessNotifications(ctx context.Context, executable, home string, requests []AccessRequest) bool {
	if !filepath.IsAbs(executable) || filepath.Base(executable) != "paddock" {
		return false
	}
	helper := filepath.Join(filepath.Dir(executable), "Paddock.app", "Contents", "MacOS", "Paddock")
	notices := make([]desktopNotice, 0, len(requests))
	for _, r := range requests {
		preview := r.InboxOperation
		if preview == "" {
			preview = r.Endpoints
		}
		if preview == "" {
			preview = "Network rule"
		}
		if r.Binary != "" {
			preview += " · " + r.Binary
		}
		preview = strings.Join(strings.Fields(preview), " ")
		if p := []rune(preview); len(p) > 180 {
			preview = string(p[:179]) + "…"
		}
		notices = append(notices, desktopNotice{home, r.InboxKey(), "Network access · " + r.TaskID[:12], preview})
	}
	data, err := json.Marshal(notices)
	if err != nil {
		return false
	}
	// Only wait for scheduling. macOS launches the app separately on click.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper, "--post")
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Run() == nil
}

type DesktopAccessResult struct {
	Message    string `json:"message"`
	CanApprove bool   `json:"canApprove"`
}

// DesktopAccess handles one action for the exact inbox row that generated
// the banner. Never use the prefix-based operator command here: it would
// pick up a newer revision between review and confirmation.
func (s Service) DesktopAccess(ctx context.Context, action, key string) (DesktopAccessResult, error) {
	var result DesktopAccessResult
	parts := strings.Split(key, "/")
	if len(parts) != 3 || !validID(parts[0]) || !validAccessID(parts[1]) {
		return result, fmt.Errorf("invalid access notification")
	}
	task, id, revision := parts[0], parts[1], parts[2]
	switch action {
	case "ignore":
		// Ignore is local and works even when the gateway is offline.
		rows, err := s.Store.ListAccess(task, "pending")
		if err != nil {
			return result, err
		}
		for _, row := range rows {
			if row.InboxKey() == key {
				return result, s.Store.SetInboxIgnored([]string{key}, true)
			}
		}
		return result, fmt.Errorf("this request changed or is no longer pending")
	case "review":
		show := s.ShowAccessV1(ctx, task, id, true)
		if show.Error != nil {
			return result, show.Error
		}
		v := show.Request
		if show.Refresh.State != "fresh" || v == nil || v.Status != "pending" || v.Revision != revision || v.Review == nil {
			return result, fmt.Errorf("this request changed or is no longer pending")
		}
		result.CanApprove = v.Actionable && accessAllows(*v, "approve")
		result.Message = strings.Join(append([]string{v.Review.Summary}, v.Review.Details...), "\n\n")
		if !result.CanApprove && v.Outcome != nil {
			result.Message = v.Outcome.Summary + "\n\n" + result.Message
		}
		return result, nil
	case "approve":
		caller, err := LocalCaller()
		if err != nil {
			return result, err
		}
		response := s.DecideAccessV1(ctx, id, AccessDecisionInput{
			ProtocolVersion: 1, TaskID: task, Revision: revision, Decision: "approve",
			Actor: AccessActor{Source: "local-operator", UserID: caller}, ExternalID: "desktop:" + key,
		})
		result.Message = response.Outcome.Summary
		if response.Outcome.State == "unresolved" && response.Receipt != nil {
			result.Message += "\n\nCheck with paddock access reconcile " + id + " --task " + task + " --json."
		}
		return result, nil
	default:
		return result, fmt.Errorf("unknown access notification action")
	}
}
