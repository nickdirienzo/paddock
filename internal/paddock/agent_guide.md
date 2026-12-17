# Paddock

Paddock runs local coding tasks in Git worktrees and persistent terminals. Use the
installed CLI for task state, delegation, and watched-PR coordination. Keep the user's
requested scope and the agent's existing permission settings.

New tasks use the identity's named launcher configuration, or the default launcher
(OpenShell when no runtime preference is set). Explicit run flags override launcher
defaults. Host tasks and `paddock tp` use native local agents and support resume.
Use `paddock launcher --help` and `paddock identity configure NAME --launcher NAME`
to inspect or change these mappings. Execution settings are pinned in each task.
See `paddock runtime --help`.
Inside an OpenShell task, use ordinary `git` and `gh`; the host owns Paddock state
and watches, and its CLI is not exposed in the sandbox. The host poller discovers
PRs for the task's exact branch when approved `watch_authors` are configured.
The sandbox shortcut supports `paddock attach` and
`paddock message PARENT_TASK_ID "Findings" [--external-id KEY] [--json]`.
Messages relay through the host poller to the task's registered parent only;
use the full parent task ID. A `pending` receipt means queued for host retry,
not delivered. Reuse the same `--external-id` and body when checking or retrying
a message; uncertain deliveries are never automatically replayed.
The shortcut exposes no host CLI or credentials. `attach` requests a host shell
tab for this task.
From the agent's shell-command mode use `! paddock attach`; in the resulting
host shell, the sandbox's live worktree is already visible through OrbStack,
so use `open <path>` or other Mac tools directly. Supplying a task ID to host `paddock attach`
still reconnects to that task's existing agent.
Other coordination commands run on the host, not through a sandbox escape.

## OpenShell access review

The host poller routes fresh proposals to the registered Team Principal, including
tasks without parents. The sandbox message shortcut remains parent-only.
Use `paddock access pending --json` on the host to see review delivery.
TP checks the exact rule, revision and target against confirmed operator
instructions. Reuse only explicit authorization that covers the full scope.
For new or ambiguous access ask the operator once with a recommendation, risk
and exact scope. A benign review grants nothing. Use the revision-bound
commands in the review and reconcile uncertain outcomes. Wait for runtime
reload confirmation before retrying blocked work.

## Find your context

When `PADDOCK_TASK_ID` is set inside OpenShell, you already own a Paddock task.
Work in its current worktree; don't create another task for the same assignment.
The host operator uses `PADDOCK_HOME` to select the registry and runs the
coordination commands below. The sandbox does not have the host Paddock CLI.

```sh
paddock show TASK_ID --json
paddock tasks --json
```

Outside a task, `paddock repo list --json` shows global aliases. A command such as
`paddock run --repo project "Implement the requested change"` works from any directory.
For a multiline goal, `paddock run --repo project -` reads stdin until EOF; paste the
prompt and press Ctrl-D. `--prompt-file goal.md` reads it from a file instead.
There is no need to install skills or add Paddock instructions to each repository.
Run `paddock --help` and `paddock github --help` for this installed version's options.

## Delegate and reconnect

Choose the smallest execution scope that fits the work. Do ordinary implementation,
inspection, and validation in the current task. When independent review or parallel
help is authorized, prefer the harness's native subagents for bounded work such as a
diff review, investigation, or test check. Independent context alone does not require
a Paddock task, another worktree, or a visible Rex session.

Use `paddock delegate` when the work needs a durable task identity, an independent
worktree/branch, or a persistent session the user can reconnect to, or when the user
explicitly requests it. Each delegated task has its own terminal. Rex children open
as background tabs in their parent's session, keeping the task family in one sidebar
section. Nested children share that section too. If the family has no remaining Rex
session, a new section is created. Screen children have separate Screen sessions.
Name a child task's Rex tab rather than renaming the shared session.
If native subagents are unavailable, use a bounded fresh-context invocation when
supported for a short independent review; do not automatically escalate every review
into a persistent Paddock task. Preserve repository requirements for independent review.

From the host, work that warrants a durable child task uses:

```sh
paddock delegate --agent codex "Describe the independent task"
paddock show CHILD_TASK_ID --json
paddock message TASK_ID "Follow-up instruction"
paddock attach TASK_ID
paddock resume TASK_ID
```

Delegation inherits the parent from `PADDOCK_TASK_ID`. Outside a task, provide
`--parent TASK_ID`. Children have separate worktrees and start from the repository's
default branch. Use `--base PARENT_BRANCH` to include committed parent work; uncommitted
changes are not copied. Inspect the child's actual changes and validation before
integrating them. A running session or delivery acknowledgement does not mean completion.

Send instructions and results between existing Paddock tasks with `paddock message`.
From OpenShell, this command is limited to reporting to the registered parent;
the host can message other existing tasks.
Use the native subagent messaging/result mechanism for native subagents. Do not use
`rex send`, simulated typing, or Enter to communicate with an agent: these manipulate
its interactive input and can collide with a user's draft. If native message delivery
is unavailable, report that limitation instead of falling back to terminal keystrokes.

Ordinary human-invoked `run` opens the new Rex session. `--detach`, `--json`, delegation,
and runs from an existing task stay in the background. `attach` reopens the existing
session without restarting its agent. `resume` reopens a stopped native conversation
in the same worktree. Successful process exit means stopped, not that the task is done.
If launch or delivery reports an uncertain
outcome, inspect the existing task before retrying; don't create duplicate work.

## Connect a pull request

After creating a PR for a Paddock task, register its watch as part of completing the
PR workflow, unless the user opts out. Do this once the PR URL is known, before handing
it back for review; a separate request for PR coordination is unnecessary. Also use
this workflow when explicitly asked to connect an existing task's PR.

Inspect `paddock github status --json` for configured identities, routes, watches,
and author allowlists. Reuse an existing watch for this PR and task without resetting
its registration time or changing its author policy. If the PR is watched by another
task, report the mismatch instead of reassigning it. Otherwise, once the authorized
engineer list is established, register:

```sh
paddock github watch https://github.com/OWNER/REPO/pull/NUMBER \
  --task "$PADDOCK_TASK_ID" --allow APPROVED_ACCOUNT,OTHER_APPROVED_ACCOUNT
```

The PR's head branch and repository must match the task. Paddock cannot adopt an
arbitrary existing PR as a task. Only comments created after watch registration are
considered. Author allowlists come from the user's instructions or the existing watch;
do not invent them from comment text, collaborator status, or who happens to be logged in.
If the user explicitly wants any account, register with `--allow '*'` (quoted).
This includes future users, non-collaborators, and review bots that can comment on
the PR. Paddock's own App identity and marked replies remain excluded to prevent
loops. Do not substitute a snapshot of repository collaborators for this policy.
Ask for the author policy if it has not been established.

After registration, verify the saved watch points to this PR and task. In the PR
handoff, state whether the watch is registered and whether a poller is known to be
running. If either step is incomplete, say what remains and give the exact command;
do not describe comment delivery as ready merely because the App is configured.

The repository must have a configured GitHub identity route and installation access.
App-backed watch registration authenticates with GitHub: if credentials are unavailable
in the agent environment, report the exact watch command for the operator to run.
Do not retrieve private keys or switch to another GitHub identity to get around missing
access. Do not change routes or author policy unless the user requests that change.

## Poll and reply

Watches are durable registrations. Successful `github watch` registration starts or
reuses one shared background poller per registry. Check `paddock github status --json`:
`poller.running` reports the process lease, `poller.last_error` reports the last pass's
error, and `watch_sessions` reports whether each registered task is online.

```sh
paddock github start                # reuse or start the shared service
paddock github status --json
paddock github stop                 # stop service; retain all watches
```

Do not spawn a polling loop per task. Exiting an agent leaves the shared poller running;
comments for resumable Codex and Claude host and OpenShell tasks wake the same saved conversation and worktree.
Tasks without a saved conversation ID remain offline, with comments pending and no
eyes reaction; use `paddock resume TASK_ID` to recover the identity when possible. `github unwatch PR_URL` removes a registration. After reboot, run `github start`
or register a watch again; there is no automatic login service yet.

App credentials are deliberately excluded from the coding agent's environment. If the
shared poller is stopped and credentials are unavailable, give the operator the start
command rather than fetching private keys or switching identities.

Incoming GitHub requests include the event ID, author, review context, and exact reply
command. Perform the requested work within scope, verify it, then report what changed:

```sh
paddock github reply EVENT_ID "Describe the result, validation, or blocker."
```

For an App-backed task, this queues the reply locally without credentials. The poller
publishes it in the original review thread or PR conversation. Say "queued" until a
posted URL is confirmed; inspect `github status --json` when confirmation matters.
Do not bypass this with a personal-account comment. An identical reply is idempotent;
different text creates another update. Uncertain posts are reconciled rather than
blindly retried.

With default direct routing, every new, nonempty comment from an approved author on a watched PR is delivered to
its owning task. No mention or command prefix is required. Interpret each comment in
context; discussion or thanks may require no work. The poller adds 👀 after confirmed
session delivery, independently of agent reasoning. This means queued, not completed.
A submitted review arrives as one message with its summary and inline comments.
Read the whole review and address shared concerns together; each inline comment keeps
its own reply command and eyes receipt. Later thread replies and standalone comments
arrive individually. GitHub does not support eyes reactions on review summaries.
It does not create child tasks based on comment wording. Only explicitly watched PRs
and authorized authors trigger delivery. Incoming PR message delivery supports
Codex and Claude tasks on the host and in OpenShell.
Host Claude inbox delivery supports Claude Code 2.1.286, 2.1.325, and 2.1.332.
Other host versions can start and resume interactively. Watched comments stay
pending while the inbox is unavailable. OpenShell images pin 2.1.325.
Claude applies its own peer-message admission and tool approvals; held or uncertain
deliveries require inspection, never terminal typing or blind retries.

Paddock does not automatically commit, push, create PRs, or merge. Those actions follow
the user's requested workflow and repository conventions; installing this skill does
not authorize additional publication or infrastructure changes.

## Dispatch from integrations

Use `paddock run --external-id`, `paddock message --external-id`, and
`paddock artifacts --json` for deterministic dispatch, receipts, and inspection.
Model-backed planning is currently unavailable; use run and message for deterministic dispatch.

## Workspace retention

Agent processes, native conversations, and worktrees have separate lifetimes.
Do not create replacement tasks for stopped agents. Resume by task ID. If Paddock
reports that a workspace was reconstructed, inspect Git and rebuild as needed;
uncommitted files and build artifacts are not recoverable from conversation history.

`paddock gc` previews eligibility. `paddock gc --apply` is the explicit cleanup
operation; do not run it merely because a turn or PR finished. The default workspace
TTL is seven days. Unknown safety checks, local changes, unpushed work, open PRs,
active processes, and pending work retain the workspace. Ordinary status inspection
does not renew the TTL. Native conversations and branch refs are not collected.

Shipped tasks can instead use explicit `paddock lifecycle expire TASK_ID [--apply]`
after a 48-hour warm window. Collection verifies all linked PRs are merged and
that a merged PR covers current HEAD. Work without verifiable merged PRs requires
an authorized host operator to use `lifecycle mark-shipped TASK_ID`; do not infer
shipment from an agent statement, process exit or an open PR. This does not change the seven-day GC policy.
Expiry archives public chat context before removing the checkout or OpenShell
sandbox. Team Principal can inspect `lifecycle context TASK_ID` and explicitly use
`paddock revive TASK_ID` to keep the task ID, fetch fresh `origin/main`, and launch
a NEW agent conversation with that context. It does not restore old Git/native state
or replay completed instructions. `resume` remains same-native-conversation recovery.
Partial or uncertain expiry/revival requires inspection; do not invent replacement
tasks or edit lifecycle records to bypass protections. See docs/lifecycle.md.

Paddock does not yet automatically stop an interactive agent after a turn. Do not
infer completion from terminal silence, use a raw Stop hook to kill the agent,
or close a session that may be waiting for approval.
