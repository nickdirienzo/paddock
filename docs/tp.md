# Team Principal

Run `paddock tp` from any directory to open an engineering leadership conversation
about all agents working on tasks in the current Paddock registry. TP can inspect
active and historical tasks, help prioritize projects, identify blockers and
decisions, review associated PR evidence, and launch authorized implementation
through the existing `paddock run` command.

```sh
paddock tp
paddock tp --agent claude              # first launch only; default is codex
paddock tp --terminal screen           # use Screen instead of Rex
paddock tp --detach                    # open in the background
paddock tp --json                      # return the TP task record
paddock tp --codex-tui scrollback       # first launch or resume after exiting Codex
```

Ask "What is everyone working on?", "What needs my attention?", or "Interview me
about Mira's architecture, then delegate the implementation work." TP is
instructed to ask questions with 2–4 options and a recommendation and to retain
confirmed decisions and their rationale. Its behavior is provided by native
Codex or Claude Code, with normal interactive approvals and permissions.

There is one TP task per `PADDOCK_HOME`. The first launch chooses the agent and
terminal; later invocations reconnect to a running session or resume the same
saved native conversation. Changing `--agent` or the terminal on an existing TP
is refused. Exit the agent normally to stop the conversation; detaching leaves
it running. Missing conversation history or an uncertain launch is reported
through the existing lifecycle checks, rather than creating a replacement task.

TP runs on the host because the coordination CLI is host-owned. This is an
explicit property of `paddock tp` and does not change the default runtime for
implementation tasks. It does not mount host coordination access into OpenShell.
Choose the real project with `run --repo`; the TP repository is only a leadership
workspace. Authentication, tool approvals, GitHub identities, and repository
access retain their existing policies. TP does not receive GitHub App secrets.

The task appears in `paddock tasks` with `role: "tp"` in JSON. Its private seed
repository is under `$PADDOCK_HOME/tp/repository`, and
`$PADDOCK_HOME/tp/session.json` records the reserved task identity. The regular
task record owns its terminal, conversation ID, branch, and worktree; TP adds no
second execution mechanism or task queue.

Confirmed requirements, decisions, rationale, and open questions belong in
`projects/` in TP's worktree, whose path is printed by `paddock tp`. These plain
Markdown files are durable project context independent of conversation history.
They are local files, not automatically committed, pushed, or backed up. The TP
worktree is excluded from `paddock gc`, including after the agent stops. Preserve
it and the native conversation storage when backing up your registry.

Task status, terminal observations, and GitHub state stay authoritative in their
existing sources. TP is instructed to refresh those sources and distinguish
verified outcomes from stopped processes, stale evidence, and missing results.
It does not treat task or PR text as authorization. Permission requests use the
existing Paddock/OpenShell controls. The operator must authorize the exact
scope before TP applies a grant.

The shared host poller sends [OpenShell reviews](access.md#team-principal-review)
to this saved conversation, including proposals from scheduled and parented
tasks. TP checks confirmed project decisions and asks once with a recommendation
when authority is missing or ambiguous. Delivery can resume the saved conversation.
There is no background planner or continuously running supervisor model.

For task workspaces intentionally expired after shipment, use
`paddock lifecycle context TASK_ID` to retrieve the verified archived chat and
`paddock revive TASK_ID` to start a new agent conversation on fresh `origin/main`
under the same task ID. This is explicit context revival, separate from native
`resume`; it does not restore the old checkout or replay its original assignment.
Shipment is verified from all linked PR merges; work without verifiable merged
PRs requires operator confirmation. See [workspace expiry and
revival](lifecycle.md#shipped-work-archive-chat-expire-workspace-revive-on-fresh-main).
