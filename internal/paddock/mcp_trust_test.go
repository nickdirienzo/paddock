package paddock

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mcpTrustFixture(t *testing.T) (*Store, string, string) {
	t.Helper()
	s := openTestStore(t, t.TempDir())
	repo := repoFixture(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	binary := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PADDOCK_CODEX_BIN", binary)
	config := `[mcp_servers.observe]
url = "https://observe.example/mcp"
http_headers = { Authorization = "Bearer host-only-secret" }
disabled_tools = ["disabled_tool"]
[mcp_servers.metabase]
url = "https://metabase.tailnet.ts.net/api/metabase-mcp"
[mcp_servers.local]
command = "/usr/bin/false"
[mcp_servers.disabled]
url = "https://disabled.example/mcp"
enabled = false
`
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRepo(context.Background(), "project", repo); err != nil {
		t.Fatal(err)
	}
	return s, repo, home
}

func TestMCPTrustScopedPinnedAndRevocable(t *testing.T) {
	s, repo, host := mcpTrustFixture(t)
	ctx := context.Background()
	common, err := s.SetRepoMCPTrust(ctx, "project", []string{"observe"}, true)
	if err != nil {
		t.Fatal(err)
	}
	set, err := loadTrustedMCPs(s.Home, common, nil)
	if err != nil || len(set.names) != 1 || set.names[0] != "observe" {
		t.Fatalf("%+v %v", set, err)
	}
	if set.binary != os.Getenv("PADDOCK_CODEX_BIN") {
		t.Fatalf("host Codex path was not pinned: %q", set.binary)
	}
	if err = set.authorize(s.Home, common, "metabase"); err == nil {
		t.Fatal("unselected server authorized")
	}
	if err = set.authorize(s.Home, common, "observe"); err != nil {
		t.Fatal(err)
	}
	if other, err := loadTrustedMCPs(s.Home, "another-repository", nil); err != nil || len(other.names) != 0 {
		t.Fatal("trust leaked across repositories")
	}
	linked := filepath.Join(t.TempDir(), "linked")
	gitTest(t, repo, "worktree", "add", "-b", "linked", linked)
	if _, err = s.SetRepoMCPTrust(ctx, linked, []string{"metabase"}, true); err != nil {
		t.Fatal(err)
	}
	set, err = loadTrustedMCPs(s.Home, common, nil)
	if err != nil || len(set.names) != 2 {
		t.Fatalf("linked worktree lost grants: %v", err)
	}
	saved, err := os.ReadFile(filepath.Join(s.Home, "repos.json"))
	if err != nil || strings.Contains(string(saved), "host-only-secret") {
		t.Fatal("trust record contains credentials", err)
	}
	if _, err = s.SetRepoMCPTrust(ctx, "project", []string{"observe"}, false); err != nil {
		t.Fatal(err)
	}
	if err = set.authorize(s.Home, common, "observe"); err == nil {
		t.Fatal("revocation did not affect an active broker")
	}
	if err = set.authorize(s.Home, common, "metabase"); err != nil {
		t.Fatal("revocation affected another grant", err)
	}
	if trusted, _ := RepoTrusted(s.Home, common); !trusted {
		t.Fatal("individual MCP revocation removed project trust")
	}
	configPath := filepath.Join(host, "config.toml")
	config, _ := os.ReadFile(configPath)
	config = []byte(strings.ReplaceAll(string(config), "metabase.tailnet.ts.net", "replacement.example"))
	if err = os.WriteFile(configPath, config, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = loadTrustedMCPs(s.Home, common, nil); err == nil {
		t.Fatal("changed endpoint retained trust")
	}
	if _, err = s.SetRepoMCPTrust(ctx, "project", []string{"metabase"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetRepoTrust(ctx, "project", false); err != nil {
		t.Fatal(err)
	}
	if set, err = loadTrustedMCPs(s.Home, common, nil); err != nil || len(set.names) != 0 {
		t.Fatal("project untrust retained MCP access", err)
	}
	if _, err = s.SetRepoTrust(ctx, "project", true); err != nil {
		t.Fatal(err)
	}
	if set, err = loadTrustedMCPs(s.Home, common, nil); err != nil || len(set.names) != 0 {
		t.Fatal("project trust silently restored revoked MCP grants", err)
	}
}

func TestMCPTrustUsesPinnedCodexWithMinimalBackgroundPath(t *testing.T) {
	s, _, _ := mcpTrustFixture(t)
	common, err := s.SetRepoMCPTrust(context.Background(), "project", []string{"observe"}, true)
	if err != nil {
		t.Fatal(err)
	}
	set, err := loadTrustedMCPs(s.Home, common, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("PADDOCK_CODEX_BIN", "")
	if binary, err := trustedMCPBinary(set); err != nil || binary != set.binary {
		t.Fatalf("background launch lost pinned host Codex: %q %v", binary, err)
	}
}

func TestMCPTrustRejectsUnsafeOrUnknownServersAtomically(t *testing.T) {
	s, _, _ := mcpTrustFixture(t)
	for _, name := range []string{"missing", "local", "disabled", "bad.name", "../observe", ""} {
		if _, err := s.SetRepoMCPTrust(context.Background(), "project", []string{"observe", name}, true); err == nil {
			t.Fatalf("trusted %q", name)
		}
	}
	data, err := readRepoConfig(s.Home)
	if err != nil || len(data.TrustedMCPs) != 0 || len(data.TrustedRepositories) != 0 {
		t.Fatal("failed grant partially persisted", err)
	}
	for _, endpoint := range []string{"http://example.com/mcp", "https://user:secret@example.com/mcp", "https://example.com/mcp?token=secret", "https://example.com/mcp#secret", "file:///tmp/mcp"} {
		if _, err := fingerprintMCP("/host", map[string]any{"url": endpoint}); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("accepted unsafe endpoint or leaked credentials")
		}
	}
}

type fakeMCPNative struct{ calls []string }

func (f *fakeMCPNative) call(_ context.Context, method string, params any, result any) error {
	f.calls = append(f.calls, method)
	var value any
	switch method {
	case "mcpServerStatus/list":
		value = map[string]any{"data": []any{map[string]any{"name": "observe", "tools": map[string]any{
			"search":        map[string]any{"name": "search", "inputSchema": map[string]any{"type": "object"}},
			"disabled_tool": map[string]any{"name": "disabled_tool", "inputSchema": map[string]any{"type": "object"}},
		}, "resources": []any{}, "resourceTemplates": []any{}}}}
	case "mcpServer/tool/call":
		p := params.(map[string]any)
		if p["server"] != "observe" || p["threadId"] != "host-thread" || p["tool"] != "search" {
			panic("incorrect native destination")
		}
		value = map[string]any{"content": []any{map[string]string{"type": "text", "text": "found"}}}
	case "mcpServer/resource/read":
		value = map[string]any{"contents": []any{map[string]string{"uri": "resource://one", "text": "value"}}}
	default:
		panic("unexpected native method: " + method)
	}
	b, _ := json.Marshal(value)
	return json.Unmarshal(b, result)
}

func TestMCPBrokerOnlyForwardsTrustedMCPMethodsAndCatalogTools(t *testing.T) {
	s, _, _ := mcpTrustFixture(t)
	common, err := s.SetRepoMCPTrust(context.Background(), "project", []string{"observe"}, true)
	if err != nil {
		t.Fatal(err)
	}
	set, err := loadTrustedMCPs(s.Home, common, nil)
	if err != nil {
		t.Fatal(err)
	}
	native := &fakeMCPNative{}
	broker := mcpBroker{storeHome: s.Home, commonDir: common, set: set, native: native, thread: "host-thread"}
	for _, tc := range []struct {
		server, method, params string
		wantError              bool
	}{
		{"observe", "initialize", `{"protocolVersion":"2025-06-18"}`, false},
		{"observe", "tools/list", `{}`, false},
		{"observe", "tools/call", `{"name":"search","arguments":{"q":"query"}}`, false},
		{"observe", "resources/read", `{"uri":"resource://one"}`, false},
		{"observe", "tools/call", `{"name":"disabled_tool"}`, true},
		{"metabase", "tools/call", `{"name":"search"}`, true},
		{"observe", "turn/start", `{}`, true},
		{"observe", "process/spawn", `{}`, true},
		{"observe", "mcpServer/tool/call", `{"server":"metabase","tool":"search"}`, true},
		{"observe", "tools/call", `{invalid`, true},
	} {
		response := broker.dispatch(context.Background(), tc.server, mcpRequest{JSONRPC: "2.0", ID: json.RawMessage(`"client-id"`), Method: tc.method, Params: json.RawMessage(tc.params)})
		encoded, _ := json.Marshal(response)
		var reply struct {
			ID    string `json:"id"`
			Error any    `json:"error"`
		}
		if json.Unmarshal(encoded, &reply) != nil || reply.ID != "client-id" || (reply.Error != nil) != tc.wantError {
			t.Fatalf("%s %s: %s", tc.server, tc.method, encoded)
		}
		if tc.method == "tools/list" && strings.Contains(string(encoded), "disabled_tool") {
			t.Fatal("disabled host tool leaked into sandbox catalog")
		}
	}
	before := len(native.calls)
	if _, err = s.SetRepoTrust(context.Background(), "project", false); err != nil {
		t.Fatal(err)
	}
	response := broker.dispatch(context.Background(), "observe", mcpRequest{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "tools/call", Params: json.RawMessage(`{"name":"search"}`)})
	encoded, _ := json.Marshal(response)
	if !strings.Contains(string(encoded), `"error"`) || len(native.calls) != before {
		t.Fatal("revoked broker reached upstream")
	}
}

func TestLauncherMCPAllowlist(t *testing.T) {
	s, _, _ := mcpTrustFixture(t)
	ctx := context.Background()
	common, err := s.SetRepoMCPTrust(ctx, "project", []string{"observe", "metabase"}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		list []string
		want string
	}{
		{"inherit", nil, "metabase,observe"},
		{"none", []string{}, ""},
		{"triage", []string{"observe", "missing"}, "observe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.SetLauncherConfig(tc.name, LauncherConfig{Runtime: "openshell", MCPAllowlist: tc.list}); err != nil {
				t.Fatal(err)
			}
			opts := RunOptions{Launcher: tc.name}
			if err := (Service{Store: s}).resolveLauncher(&opts); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(Task{CommonDir: common, Launcher: &opts.launcher})
			if err != nil {
				t.Fatal(err)
			}
			var task Task
			if err = json.Unmarshal(raw, &task); err != nil {
				t.Fatal(err)
			}
			set, err := loadTaskMCPs(s.Home, task)
			if err != nil || strings.Join(set.names, ",") != tc.want || len(set.grants) != len(set.names) {
				t.Fatalf("got %v: %v", set.names, err)
			}
			if tc.name != "triage" {
				return
			}
			native := &fakeMCPNative{}
			broker := mcpBroker{storeHome: s.Home, commonDir: common, set: set, native: native}
			for _, method := range []string{"tools/list", "tools/call", "resources/read"} {
				reply := broker.dispatch(ctx, "metabase", mcpRequest{JSONRPC: "2.0", Method: method})
				denied, ok := reply.(map[string]any)["error"].(map[string]any)
				if !ok || denied["code"] != -32001 || len(native.calls) != 0 {
					t.Fatal("excluded server reached the host")
				}
			}
			if err = set.authorize(s.Home, common, "observe"); err != nil {
				t.Fatal(err)
			}
			if _, err = s.SetRepoMCPTrust(ctx, "project", []string{"observe"}, false); err != nil {
				t.Fatal(err)
			}
			if err = set.authorize(s.Home, common, "observe"); err == nil {
				t.Fatal("revoked grant remained available")
			}
		})
	}
}

func TestLauncherMCPRestrictions(t *testing.T) {
	for _, invalid := range []LauncherConfig{
		{Runtime: "host", MCPAllowlist: []string{}},
		{MCPAllowlist: []string{"*"}},
		{MCPAllowlist: []string{"observe", "observe"}},
	} {
		if invalid.validate() == nil {
			t.Fatalf("accepted %+v", invalid)
		}
	}
	parent := Task{Launcher: &LauncherConfig{Runtime: "openshell", MCPAllowlist: []string{"observe"}}}
	for _, list := range [][]string{nil, {"metabase"}, {"observe", "metabase"}} {
		if parent.checkChildMCPs(LauncherConfig{Runtime: "openshell", MCPAllowlist: list}) == nil {
			t.Fatal("child widened permissions")
		}
	}
	if err := parent.checkChildMCPs(LauncherConfig{Runtime: "openshell", MCPAllowlist: []string{}}); err != nil {
		t.Fatal(err)
	}
}

func TestLauncherMCPRechecksOnlyItsTrustScope(t *testing.T) {
	s, _, host := mcpTrustFixture(t)
	common, err := s.SetRepoMCPTrust(context.Background(), "project", []string{"observe", "metabase"}, true)
	if err != nil {
		t.Fatal(err)
	}
	all, err := loadTaskMCPs(s.Home, Task{CommonDir: common})
	if err != nil {
		t.Fatal(err)
	}
	triage, err := loadTaskMCPs(s.Home, Task{CommonDir: common, Launcher: &LauncherConfig{MCPAllowlist: []string{"observe"}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(host, "config.toml")
	config, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(config), "metabase.tailnet.ts.net", "changed.example")), 0600); err != nil {
		t.Fatal(err)
	}
	if err := all.authorize(s.Home, common, "observe"); err == nil {
		t.Fatal("unrestricted bridge ignored changed pin")
	}
	if err := triage.authorize(s.Home, common, "observe"); err != nil {
		t.Fatal(err)
	}
}
