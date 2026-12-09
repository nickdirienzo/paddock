package paddock

import "testing"

func TestSessionLabel(t *testing.T) {
	const id = "aa2c45b3a1879dbad379c573"
	for _, c := range []struct{ name, role, source, want string }{
		{"", "", "", "paddock-" + id},
		{"", "", "arnold-slack", "arnold-slack-" + id},
		{"", "", "Arnold Slack!", "arnold-slack-" + id},
		{"", "", "///", "paddock-" + id},
		{"", "tp", "arnold-slack", "team-principal-" + id},
		{"licensing-recovery", "tp", "arnold-slack", "licensing-recovery-" + id},
	} {
		if got := sessionLabel(c.name, c.role, c.source, id); got != c.want {
			t.Errorf("sessionLabel(%q, %q, %q) = %q, want %q", c.name, c.role, c.source, got, c.want)
		}
	}
}

func TestValidateTaskName(t *testing.T) {
	for _, name := range []string{"", "arnold", "arnold-pr-6248"} {
		if err := validateTaskName(name); err != nil {
			t.Errorf("validateTaskName(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"Arnold", "-arnold", "arnold-", "a b", "a--b", "a/b", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
		if err := validateTaskName(name); err == nil {
			t.Errorf("validateTaskName(%q) accepted an invalid name", name)
		}
	}
}
