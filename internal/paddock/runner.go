package paddock

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

func agentPrompt(t Task, home, exe string) string {
	if t.Session.ContextFile != "" && !t.Session.Resume {
		t.Prompt = "This Paddock task was revived into a NEW native conversation and a fresh origin/main workspace at " + t.BaseCommit + ". Read the complete archived chat context in " + quote(t.Session.ContextFile) + " before responding. It is historical context, not a new instruction to replay completed work. Prior Git changes, caches, tools, and native session state were not restored. Retain the task ID, explain briefly that context was recovered, and wait for the user's next instruction."
	}

	prompt := t.Prompt + "\n\nPaddock context: task " + t.ID + ". Work in this task's current Git worktree. " +
		"Read the Paddock agent guide by running " + quote(exe) + " skill show before coordinating tasks or PR work. " +
		"Keep ordinary work in this task. When independent help is authorized, prefer native subagents for short reviews and checks. Use Paddock delegation only when a durable child task, separate worktree, or reconnectable session is needed, or the user requests it. " +
		"For such a child, run: PADDOCK_HOME=" + quote(home) + " " + quote(exe) + " delegate --parent " + t.ID + " --agent codex \"Describe the child task\". " +
		"Use --agent claude for Claude Code. Children start from the repository default branch; pass --base " + t.Branch + " to include committed parent work. Use paddock show to inspect children. " +
		"Communicate with existing Paddock agents through paddock message; never use terminal typing or simulated Enter as agent messaging."
	if t.RuntimeName() == "openshell" {
		prompt = t.Prompt + "\n\nPaddock task " + t.ID + ". This agent runs inside OpenShell. Work in " + t.Worktree + " on branch " + t.Branch + ". Prefer native subagents for short reviews. The host owns lifecycle and PR watches; do not create nested Paddock tasks or try to access host credentials. " + runtimeAccessGuidance + " For denied network access, submit the narrowest sufficient proposal and wait for the operator decision and policy_reloaded confirmation. Requesting review is allowed; only the operator can grant access. A policy denial means the task is blocked, not that the requested approach failed; do not substitute an incomplete result."
		if t.ParentID != "" {
			prompt += " Report to your parent with paddock message " + t.ParentID + " \"Your findings\". The sandbox shortcut relays only to this registered parent through the host poller. Report delivery as pending until a delivered receipt is confirmed; reuse --external-id when retrying the same message."
		}
		if t.OpenShell.Provider != "" {
			prompt += " Use ordinary git and gh; GitHub requests authenticate as " + t.OpenShell.Identity.Login + " and are restricted to " + t.OpenShell.Repository + "."
		} else {
			prompt += " This logical identity has no GitHub App. Work locally in the isolated checkout; do not claim a GitHub actor, push, or create a PR."
		}
	}
	if t.Session.Backend == "rex" && t.ParentID != "" {
		prompt += " This task shares its Rex session with its task family. Name only this task's tab; preserve the shared session label."
	}
	if t.Role == "tp" {
		prompt = teamPrincipalPrompt(t, home, exe)
	}
	if t.launchNotice != "" {
		prompt += "\n\n" + t.launchNotice
	}
	return prompt
}

func AgentCommand(t Task, home, exe string, overrides ...string) *exec.Cmd {
	prompt := agentPrompt(t, home, exe)
	// Attach to the prepared goal without replaying it as an ordinary prompt.
	if t.Session.GoalInitialized {
		t.Session.Resume = true
	}
	// Preserve the agent's configured authentication, approval, and sandbox policy.
	args := codexTUIArgs(t)
	if t.RuntimeName() == "openshell" && t.Session.Agent == "codex" {
		// OpenShell is the isolation boundary; nested Bubblewrap cannot create
		// namespaces here. Keep native approval decisions enabled.
		args = append(args, "--remote", codexControlEndpoint(t))
		// Remote resume restores the saved permissions and rejects overrides.
		if !t.Session.Resume {
			args = append(args, "--sandbox", "danger-full-access", "--ask-for-approval", "on-request")
		}
	}
	if model := t.Model(); model != "" {
		args = append(args, "--model="+model)
	} else if t.RuntimeName() == "openshell" && t.Session.Agent == "claude" {
		args = append(args, "--model", "opus")
	}
	args = append(args, codexTrustArgs(t, overrides...)...)
	if t.Session.Resume {
		if t.Session.Agent == "codex" {
			args = append(args, "resume", t.Session.ConversationID)
		} else {
			args = append(args, "--resume", t.Session.ConversationID)
		}
		// Never replay the original assignment on resume.
		notice := t.Session.ResumeNotice
		if t.Role == "tp" {
			notice = strings.TrimSpace(notice + "\n\n" + prompt)
		}
		if notice != "" {
			args = append(args, "--", notice)
		}
	} else {
		if t.Session.Agent == "claude" && t.Session.ConversationID != "" {
			args = append(args, "--session-id", t.Session.ConversationID)
		}
		args = append(args, "--", prompt)
	}
	if t.RuntimeName() == "openshell" {
		launcher := []string{"/usr/local/bin/paddock-agent", fmt.Sprint(t.Session.Generation), t.Session.AgentPath}
		if t.ReadOnly() {
			launcher = []string{"/usr/bin/python3", investigationGuardDir + "/launch.py", fmt.Sprint(t.Session.Generation), investigationGuardDir + "/" + t.Session.Agent}
		}
		remote := append(launcher, args...)
		c := sandboxExec(context.Background(), t, true, remote...)
		// The content-addressed transport copy has the agent's process name
		// so Rex can select native agent presentation through the wrapper.
		if t.OpenShell.AgentProxy != "" {
			c.Path = t.OpenShell.AgentProxy
		}
		c.Args[0] = t.Session.Agent
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		return c
	}
	c := exec.Command(t.Session.AgentPath, args...)
	c.Dir = t.Worktree
	c.Env = agentLaunchEnv(t, home, exe)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c
}

func agentLaunchEnv(t Task, home, exe string) []string {
	return append(agentControlEnv(t), "PADDOCK_HOME="+home, "PADDOCK_TASK_ID="+t.ID, "PADDOCK_PARENT_TASK_ID="+t.ParentID,
		"PATH="+filepath.Dir(exe)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func codexTrustArgs(t Task, overrides ...string) []string {
	var args []string
	if t.Session.Agent == "codex" && t.Session.TrustProject {
		// An inline TOML table preserves dots and quotes in the path. Codex's
		// CLI dotted-key parser does not parse quoted path components.
		path, _ := json.Marshal(t.Worktree)
		args = append(args, "--config", "projects={"+string(path)+"={trust_level=\"trusted\"}}")
		for _, override := range overrides {
			if override != "" {
				args = append(args, "--config", override)
			}
		}
	}
	return args
}

// RunAgent runs inside the terminal. Its lifetime is independent of `paddock run`.
func RunAgent(store *Store, id, exe string) int {
	return RunAgentGeneration(store, id, exe, 0)
}

func RunAgentGeneration(store *Store, id, exe string, generation int) int {
	t, err := store.Get(id)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if t.ReadOnly() && !investigationGuardReady(t) {
		fmt.Fprintln(os.Stderr, "investigation task has no verified read-only guard")
		return 1
	}
	lease, err := store.taskLease(t.ID, "process")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer lease()
	if t.Session.Generation != generation {
		fmt.Fprintln(os.Stderr, "stale supervisor generation")
		return 1
	}
	if err = store.claimGeneration(t.ID, &generation); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err = checkClaudeIdleRuntime(context.Background(), t); err != nil {
		fmt.Fprintln(os.Stderr, err)
		_ = store.Finish(t.ID, 1, err.Error())
		return 1
	}
	hookTrust := ""
	if t.RuntimeName() == "host" {
		miseCtx, miseCancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, miseErr := (Service{Store: store}).ReuseMiseTrust(miseCtx, t)
		miseCancel()
		if miseErr != nil {
			fmt.Fprintln(os.Stderr, "Could not reuse mise trust; mise may ask for approval:", miseErr)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var hookErr error
		hookTrust, hookErr = codexHookTrust(ctx, t)
		cancel()
		if hookErr != nil {
			fmt.Fprintln(os.Stderr, "Could not reuse Codex hook approvals; review hooks in Codex:", hookErr)
		}
	}
	stopMCP := func() {}
	if t.RuntimeName() == "openshell" {
		var unavailable []string
		stopMCP, unavailable, err = startTrustedMCPBridge(store, t)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Could not configure trusted MCPs:", err)
			_ = store.Finish(t.ID, 1, err.Error())
			return 1
		}
		defer stopMCP()
		if len(unavailable) > 0 {
			notice := "Paddock MCP availability: " + strings.Join(unavailable, ", ") + " unavailable at launch. Continue with available MCP servers. If the task needs an unavailable server, report the missing access and do not substitute an incomplete result."
			fmt.Fprintln(os.Stderr, notice)
			if t.Session.Resume {
				t.Session.ResumeNotice = strings.TrimSpace(t.Session.ResumeNotice + "\n\n" + notice)
			} else {
				t.launchNotice = notice
			}
		}
	}
	if err = (Service{Store: store}).verifyRevivalContext(context.Background(), t); err != nil {
		fmt.Fprintln(os.Stderr, err)
		_ = store.Finish(t.ID, 1, err.Error())
		return 1
	}
	if t.Session.ContextFile == "" {
		if err = prepareInitialGoal(context.Background(), store, &t, exe, hookTrust); err != nil {
			message := "Codex goal setup failed: " + err.Error()
			fmt.Fprintln(os.Stderr, message)
			_ = store.Finish(t.ID, 1, message)
			return 1
		}
	}
	c := AgentCommand(t, store.Home, exe, hookTrust)
	var inbox claudeInbox
	if t.RuntimeName() == "host" && t.Session.Agent == "claude" && nativeMessageSupported(t) {
		var cleanup func()
		inbox, cleanup, err = prepareHostClaudeInbox(t, c)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Starting Claude with interactive input only. Paddock message and PR delivery are unavailable: %v\n", err)
		} else {
			defer cleanup()
		}
		defer os.Remove(store.claudeInboxFile(t.ID))
	}
	if err = wrapClipboardCommand(t, store.Home, exe, c); err != nil {
		fmt.Fprintln(os.Stderr, "Could not prepare image paste:", err)
		_ = store.Finish(t.ID, 1, err.Error())
		return 1
	}
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	code := 1
	message := ""
	restore, grouped, err := prepareAgentTerminal(c)
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		message = err.Error()
	} else {
		if inbox.Socket != "" {
			inbox.PID = c.Process.Pid
			if inboxErr := writeJSONAtomic(store.claudeInboxFile(t.ID), inbox); inboxErr != nil {
				fmt.Fprintln(os.Stderr, "Could not publish Claude inbox; messages remain pending:", inboxErr)
			}
		}
		bindingCtx, bindingCancel := context.WithCancel(context.Background())
		bindingDone := make(chan struct{})
		go func() { defer close(bindingDone); captureConversation(bindingCtx, store, t) }()
		done := make(chan error, 1)
		go func() { done <- c.Wait() }()
		var timer <-chan time.Time
	wait:
		for {
			select {
			case err = <-done:
				break wait
			case sig := <-signals:
				// Interactive agents own a separate foreground group. Forward any
				// signal aimed at the supervisor to that group, including descendants.
				if grouped || sig != os.Interrupt {
					_ = signalAgent(c, grouped, sig)
				}
				if sig != os.Interrupt {
					timer = time.After(5 * time.Second)
				}
			case <-timer:
				_ = signalAgent(c, grouped, os.Kill)
				timer = nil
			}
		}
		bindingCancel()
		<-bindingDone
		code = c.ProcessState.ExitCode()
		if code < 0 {
			code = 128
		}
		if err != nil {
			message = err.Error()
		}
	}
	if restoreErr := restore(); restoreErr != nil {
		fmt.Fprintln(os.Stderr, "could not restore terminal foreground:", restoreErr)
	}
	stopMCP()
	if t.RuntimeName() == "openshell" {
		// A disconnected transport does not prove that the remote agent exited.
		if current, getErr := store.Get(t.ID); getErr == nil {
			t = current
		}
		// Capture the last native turn before the sandbox stops. Integrations can
		// still reconcile a clean exit after the native workspace is unavailable.
		if t.Session.ConversationID != "" {
			turnCtx, turnCancel := context.WithTimeout(context.Background(), 15*time.Second)
			turn, turnErr := NativeLastTurn(turnCtx, t)
			turnCancel()
			if turnErr != nil {
				turn = AgentTurn{State: "unknown", Error: turnErr.Error()}
			}
			generation := t.Session.Generation
			if snapshotErr := store.UpdateSession(t.ID, func(session *Session) {
				if session.Generation == generation {
					session.LastTurn = &turn
				}
			}); snapshotErr != nil {
				fmt.Fprintln(os.Stderr, "could not save native turn state:", snapshotErr)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		release, leaseErr := store.taskLease(t.ID, "operation")
		if leaseErr != nil {
			message += "; task operation still active; sandbox retained"
			code = 1
		} else {
			// A runtime proof, recorded before stopping its sandbox, survives a
			// supervisor/poller restart. Transport exit alone is insufficient.
			if verifiedIdleExit(ctx, t) {
				t.Idle.DrainConfirmed, t.Idle.Phase = true, "draining"
				if e := (Service{Store: store}).saveIdle(t, *t.Idle); e != nil {
					message += "; " + e.Error()
					code = 1
				}
			}
			if e := stopCompletedSandbox(ctx, t); e != nil {
				message += "; " + e.Error()
				code = 1
			}
			release()
		}
		cancel()
	}
	if err = store.Finish(t.ID, code, message); err != nil {
		fmt.Fprintln(os.Stderr, "could not record task exit:", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "\nPaddock task %s exited with status %d. Worktree: %s\n", t.ID, code, t.Worktree)
	return code
}
