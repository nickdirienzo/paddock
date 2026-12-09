package paddock

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"
)

// Task owns its worktree. Agent and terminal details belong to its Session.
type TaskArchiveState struct {
	Phase                string `json:"phase"`
	File                 string `json:"file"`
	SHA256               string `json:"sha256"`
	SourceConversationID string `json:"source_conversation_id"`
	SourceGeneration     int    `json:"source_generation"`
	PreviousBranch       string `json:"previous_branch"`
	PreviousWorktree     string `json:"previous_worktree"`
	CapturedAt           string `json:"captured_at"`
	ContextSHA256        string `json:"context_sha256"`
}

type TaskPullRequest struct {
	Repo     string `json:"repo"`
	Number   int    `json:"number"`
	HeadRepo string `json:"head_repo"`
	HeadRef  string `json:"head_ref"`
}

type Task struct {
	InputImages        []InputImage      `json:"input_images,omitempty"`
	PullRequests       []TaskPullRequest `json:"pull_requests,omitempty"`
	LastWorkAt         string            `json:"last_work_at,omitempty"`
	ShipmentSource     string            `json:"shipment_source,omitempty"`
	Archive            *TaskArchiveState `json:"archive,omitempty"`
	launchNotice       string            // transient startup context; never changes the user's objective
	Launcher           *LauncherConfig   `json:"launcher,omitempty"`
	Provenance         TaskProvenance    `json:"provenance,omitzero"`
	Role               string            `json:"role,omitempty"`
	Runtime            string            `json:"runtime,omitempty"` // empty on legacy host tasks
	OpenShell          *OpenShellTask    `json:"openshell,omitempty"`
	ID                 string            `json:"id"`
	Name               string            `json:"name,omitempty"`
	SignalID           string            `json:"signal_id,omitempty"`
	RelatedTaskID      string            `json:"related_task_id,omitempty"`
	ParentID           string            `json:"parent_id,omitempty"`
	Prompt             string            `json:"prompt"`
	Repo               string            `json:"repo"`
	CommonDir          string            `json:"common_dir"`
	Base               string            `json:"base"`
	BaseCommit         string            `json:"base_commit"`
	Branch             string            `json:"branch"`
	Worktree           string            `json:"worktree"`
	Status             string            `json:"status"`
	Error              string            `json:"error,omitempty"`
	CreatedAt          string            `json:"created_at"`
	UpdatedAt          string            `json:"updated_at"`
	LastActivityAt     string            `json:"last_activity_at,omitempty"`
	IdleTTL            string            `json:"idle_ttl,omitempty"`
	Idle               *IdleState        `json:"idle,omitempty"`
	ShippedAt          string            `json:"shipped_at,omitempty"`
	ShippedCommit      string            `json:"shipped_commit,omitempty"`
	WorkspaceCommit    string            `json:"workspace_commit,omitempty"`
	WorkspaceRemovedAt string            `json:"workspace_removed_at,omitempty"`
	Session            Session           `json:"session"`
}

// TaskProvenance is fixed when the trusted host creates a task. Requester and
// context are assertions from the caller, never authentication evidence.
type TaskProvenance struct {
	Launcher        string            `json:"launcher,omitempty"`
	Caller          string            `json:"caller,omitempty"`
	Requester       string            `json:"requester,omitempty"`
	RequesterSource string            `json:"requester_source,omitempty"`
	ExternalID      string            `json:"external_id,omitempty"`
	Context         map[string]string `json:"context,omitempty"`
	Identity        string            `json:"identity,omitempty"`
	GitHubActor     string            `json:"github_actor,omitempty"`
	Profile         string            `json:"profile,omitempty"`
	Capabilities    []string          `json:"capabilities,omitempty"`
}

type Session struct {
	ContextFile     string     `json:"context_file,omitempty"`
	ContextSHA256   string     `json:"context_sha256,omitempty"`
	RevivedFrom     string     `json:"revived_from,omitempty"`
	Generation      int        `json:"generation,omitempty"`
	Resume          bool       `json:"resume,omitempty"`
	ResumeNotice    string     `json:"resume_notice,omitempty"`
	ConversationID  string     `json:"conversation_id,omitempty"`
	GoalInitialized bool       `json:"goal_initialized,omitempty"`
	LastTurn        *AgentTurn `json:"last_turn,omitempty"` // last native turn observed before this session stopped
	AgentHome       string     `json:"agent_home,omitempty"`
	Agent           string     `json:"agent"`
	CodexTUI        string     `json:"codex_tui,omitempty"`
	TrustProject    bool       `json:"trust_project,omitempty"`
	AgentPath       string     `json:"agent_path"`
	Backend         string     `json:"backend"`
	TerminalPath    string     `json:"terminal_path"`
	Endpoint        string     `json:"endpoint,omitempty"`
	Name            string     `json:"name"`
	ID              string     `json:"id,omitempty"`
	GroupID         string     `json:"group_id,omitempty"` // Rex session selected before creating a task tab
	BlockID         string     `json:"block_id,omitempty"`
	WindowID        string     `json:"window_id,omitempty"`
	ExitCode        *int       `json:"exit_code,omitempty"`
	StartedAt       string     `json:"started_at,omitempty"`
	EndedAt         string     `json:"ended_at,omitempty"`

	// Empty means Claude's default config lookup; nil identifies older task records.
	ClaudeConfigDir *string `json:"claude_config_dir,omitempty"`
}

type Observation struct {
	State string `json:"state"` // running, exited, missing, unknown
	Error string `json:"error,omitempty"`
}

// AgentTurn describes the last native model turn, independently of the
// interactive terminal's lifetime. A read failure is unknown, not completion.
type AgentTurn struct {
	ID    string `json:"id,omitempty"`
	State string `json:"state"` // none, inProgress, completed, failed, interrupted, unknown
	Error string `json:"error,omitempty"`
}

type Detail struct {
	Task
	Terminal       Observation     `json:"terminal"`
	LastTurn       *AgentTurn      `json:"last_turn,omitempty"`
	Children       []Task          `json:"children"`
	AccessRequests []AccessRequest `json:"access_requests,omitempty"`
	Blocked        bool            `json:"blocked"`
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func newID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func StateHome() (string, error) {
	if p := os.Getenv("PADDOCK_HOME"); p != "" {
		return filepath.Abs(p)
	}
	if p := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(p) {
		return filepath.Join(p, "paddock"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "paddock"), nil
}
