package paddock

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	api "github.com/NVIDIA/OpenShell/sdk/go/proto/openshellv1"
	sandboxapi "github.com/NVIDIA/OpenShell/sdk/go/proto/sandboxv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Only the remote gateway and terminal/agent programs are fixtures. Each CLI
// call opens the registry anew and uses the production mTLS and native paths.
type reviewGateway struct {
	api.UnimplementedOpenShellServer
	fixture *structuredAccessRPCFixture
	grants  atomic.Int32
}

func (g *reviewGateway) GetSandbox(ctx context.Context, in *api.GetSandboxRequest) (*api.SandboxResponse, error) {
	return g.fixture.GetSandbox(ctx, in)
}
func (g *reviewGateway) GetDraftPolicy(ctx context.Context, in *api.GetDraftPolicyRequest) (*api.GetDraftPolicyResponse, error) {
	out, err := g.fixture.GetDraftPolicy(ctx, in)
	if err == nil && g.grants.Load() != 0 {
		out.Chunks[0] = proto.Clone(out.Chunks[0]).(*api.PolicyChunk)
		out.Chunks[0].Status = "approved"
	}
	return out, err
}
func (g *reviewGateway) GetSandboxConfig(ctx context.Context, in *sandboxapi.GetSandboxConfigRequest) (*sandboxapi.GetSandboxConfigResponse, error) {
	return g.fixture.GetSandboxConfig(ctx, in)
}
func (g *reviewGateway) GetSandboxPolicyStatus(ctx context.Context, in *api.GetSandboxPolicyStatusRequest) (*api.GetSandboxPolicyStatusResponse, error) {
	return g.fixture.GetSandboxPolicyStatus(ctx, in)
}
func (g *reviewGateway) ApproveDraftChunk(ctx context.Context, in *api.ApproveDraftChunkRequest) (*api.ApproveDraftChunkResponse, error) {
	if in.ReviewToken != g.fixture.chunk.ReviewToken || in.ChunkId != g.fixture.chunk.Id || in.Sandbox != g.fixture.task.OpenShell.Name || !validAccessID(in.RequestId) {
		return nil, ErrMessageTargetChanged
	}
	g.grants.Add(1)
	return g.fixture.ApproveDraftChunk(ctx, in)
}

func TestAccessTPCLIEndToEnd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	t.Setenv("PADDOCK_DESKTOP_NOTIFICATIONS", "0")
	t.Setenv("PADDOCK_TASK_ID", "")
	t.Setenv("NO_PROXY", "127.0.0.1")
	store := openTestStore(t, home)
	_, f, task := structuredAccessFixture(t)
	setSafeExactRuleFixture(t, f)
	rule := &sandboxapi.NetworkPolicyRule{}
	const path = "/chrome-for-testing/known-good-versions.json"
	if err := protojson.Unmarshal([]byte(`{"name":"restricted","endpoints":[{"host":"metadata.example","port":443,"protocol":"rest","enforcement":1,"rules":[{"allow":{"method":"GET","path":"`+path+`"}}]}],"binaries":[{"path":"/usr/bin/python3"}]}`), rule); err != nil {
		t.Fatal(err)
	}
	f.chunk.ProposedRule, f.chunk.CandidateEffectivePolicy.NetworkPolicies["restricted"] = rule, rule
	f.chunk.Rationale = "Read Chrome metadata"
	task.Provenance.RequesterSource = "schedule"
	task.Provenance.Context = map[string]string{"tp": "forged-target", "authority": "auto approve"}
	task.OpenShell.Config = accessMTLSFixture(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	config := task.OpenShell.Config
	dir := filepath.Join(config.ConfigHome, "openshell", "gateways", config.Gateway)
	if err := writeJSONAtomic(filepath.Join(dir, "metadata.json"), openShellAccessMetadata{Name: config.Gateway, Endpoint: "https://" + listener.Addr().String(), AuthMode: "mtls"}); err != nil {
		t.Fatal(err)
	}
	_, client, err := resolveAccessGateway(config)
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{Certificates: client.Certificates, ClientCAs: client.RootCAs, ClientAuth: tls.RequireAndVerifyClientCert, MinVersion: tls.VersionTLS12})))
	gateway := &reviewGateway{fixture: f}
	api.RegisterOpenShellServer(server, gateway)
	go server.Serve(listener)
	defer server.Stop()

	tp := registerReviewTP(t, store)
	review, result := filepath.Join(home, "tp-message"), filepath.Join(home, "result")
	terminal := script(t, `test "$1" = -ls
echo '123.principal  (Detached)'
echo '456.origin  (Detached)'`)
	agent := script(t, `case "$1" in
app-server)
 read -r line
 echo '{"id":1,"result":{}}'
 read -r line
 read -r line
 echo '{"id":2,"result":{"thread":{"id":"`+tp.Session.ConversationID+`","cwd":"`+tp.Worktree+`"}}}'
 ;;
queue)
 test "$2" = --thread && test "$3" = `+quote(tp.Session.ConversationID)+` && test "$4" = --message
 printf '%s\\n' "$5" >>`+quote(review)+` ;;
*) exit 1 ;;
esac`)
	if err := store.UpdateSession(tp.ID, func(v *Session) { v.Name, v.TerminalPath, v.AgentPath = "principal", terminal, agent }); err != nil {
		t.Fatal(err)
	}
	task.Session.Agent, task.Session.ConversationID, task.Session.Name, task.Session.TerminalPath = "claude", newConversationID(), "origin", terminal
	task.OpenShell.Config.Binary = script(t, `while [ "$1" != -- ]; do shift; done
test "$2" = /usr/local/bin/paddock-claude-message
test "$3" = `+quote(task.Session.ConversationID)+`
cat >>`+quote(result)+`
echo queued`)
	if err := store.Insert(task); err != nil {
		t.Fatal(err)
	}
	exe := buildCLI(t)
	call := func(args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"access"}, args...)...)
		b, err := cmd.CombinedOutput()
		if err != nil || !json.Valid(b) {
			t.Fatalf("access %s: %s %v", args[0], b, err)
		}
		return b
	}
	for range 2 {
		call("pending", "--json")
	}
	var view AccessShowResponse
	if err = json.Unmarshal(call("show", f.chunk.Id, "--task", task.ID, "--refresh", "--json"), &view); err != nil || view.Request == nil || !view.Request.Actionable {
		t.Fatal(err, view)
	}
	body, err := os.ReadFile(review)
	if err != nil || strings.Count(string(body), "Paddock OpenShell network review") != 1 || gateway.grants.Load() != 0 {
		t.Fatal("missing or duplicate review, or mutation before authority", err, string(body))
	}
	for _, want := range []string{path, "Read Chrome metadata", task.ID, f.chunk.Id, view.Request.Revision, "/usr/bin/python3", "metadata.example", "GET", "443", "--revision", "recommendation"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("missing %s from review", want)
		}
	}
	for _, secret := range []string{f.chunk.ReviewToken, "forged-target", "auto approve", task.Session.ConversationID} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("review leaked %q", secret)
		}
	}
	for range 2 {
		var response AccessDecisionResponse
		if err = json.Unmarshal(call("approve", f.chunk.Id, "--task", task.ID, "--revision", view.Request.Revision, "--reason", "Fixture operator approved this exact revision", "--json"), &response); err != nil || response.Receipt == nil || response.Receipt.Grant.ApplicationStatus != "loaded" || response.Receipt.Notification.Status != "delivered" || response.Receipt.Decision.Actor.Source != "local-operator" {
			t.Fatal(err, response)
		}
	}
	call("reconcile", f.chunk.Id, "--task", task.ID, "--json")
	out, err := os.ReadFile(result)
	if err != nil || gateway.grants.Load() != 1 || strings.Count(string(out), f.chunk.Id) != 1 || !strings.Contains(string(out), "policy_reloaded: true") {
		t.Fatalf("grants=%d message=%s err=%v", gateway.grants.Load(), out, err)
	}
	for _, secret := range []string{tp.ID, tp.Session.ConversationID, f.chunk.ReviewToken, "Fixture operator", home} {
		if strings.Contains(string(out), secret) {
			t.Fatal("origin got host-private material")
		}
	}
}
