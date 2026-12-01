package paddock

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// InboxKey identifies the version the operator saw. Pre-ledger requests have
// no sealed revision, so use their review fields and exclude poll counters.
func (r AccessRequest) InboxKey() string {
	revision := r.ReviewRevision
	if revision == "" {
		fields := []string{r.Sandbox, r.Rule, r.Binary, r.Binaries, r.Endpoints, r.Rationale,
			r.Prover, r.Confidence, r.ApplicationError, r.Candidate}
		b, _ := json.Marshal(append(fields, r.Security...))
		revision = fmt.Sprintf("legacy:%x", sha256.Sum256(b))
	}
	return r.TaskID + "/" + r.ID + "/" + revision
}

// Inbox preferences belong to the local registry. They never participate in
// admission, task retention, or upstream proposal state.
func (s *Store) IgnoredInboxRequests() (map[string]bool, error) {
	ignored := map[string]bool{}
	data, err := os.ReadFile(filepath.Join(s.Home, "access-inbox-ignored.json"))
	if errors.Is(err, os.ErrNotExist) {
		return ignored, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &ignored); err != nil {
		return nil, err
	}
	if ignored == nil {
		return nil, fmt.Errorf("invalid ignored requests file")
	}
	return ignored, nil
}

func (s *Store) SetInboxIgnored(keys []string, hide bool) error {
	return s.withLock(func() error {
		ignored, err := s.IgnoredInboxRequests()
		if err != nil {
			return err
		}
		for _, key := range keys {
			if hide {
				ignored[key] = true
			} else {
				delete(ignored, key)
			}
		}
		return writeJSONAtomic(filepath.Join(s.Home, "access-inbox-ignored.json"), ignored)
	})
}
