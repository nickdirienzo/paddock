package paddock

import (
	"fmt"
	"strings"
)

const maxSessionLabelPrefix = 40

// validateTaskName accepts a caller-chosen terminal label prefix. The same
// string names Screen sessions, so it stays within a conservative alphabet.
func validateTaskName(name string) error {
	if name == "" {
		return nil
	}
	if len(name) > maxSessionLabelPrefix || name != labelSlug(name) {
		return fmt.Errorf("--name must be 1-%d lowercase letters, digits, or interior hyphens", maxSessionLabelPrefix)
	}
	return nil
}

// labelSlug reduces free text such as a requester source to a label prefix.
func labelSlug(v string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(v) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteRune(c)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
		if b.Len() >= maxSessionLabelPrefix {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// sessionLabel names a task's terminal session so its origin is visible in a
// session list. The full task ID stays in the label because Screen and the
// Rex label fallback identify sessions by this string.
func sessionLabel(name, role, requesterSource, id string) string {
	prefix := "paddock"
	if source := labelSlug(requesterSource); source != "" {
		prefix = source
	}
	if role == "tp" {
		prefix = "team-principal"
	}
	if name != "" {
		prefix = name
	}
	return prefix + "-" + id
}
