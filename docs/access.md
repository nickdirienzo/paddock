# Network access approval

Paddock exposes task-bound OpenShell network proposals for Arnold's Slack approval cards. The CLI uses `protocol_version: 1`; immutable network snapshots use `schema_version: 1`. Complete scope is displayed and sealed to a revision, while raw review tokens remain private host state.

## Team Principal review

The host runtime poller and `access pending` route fresh, sealed pending
proposals through the registry's saved Team Principal (TP) conversation.
The Rex requests pane opens the same host inbox. Desktop notification,
local ignore and TP delivery are independent. Neither a parent nor a sandbox
address is required. The host validates `tp/session.json` against its own
task record and caller, then uses native Codex or Claude delivery. It never
creates a TP or gives the sandbox a way to address more sessions.

Upgrades leave previously recorded revisions in the operator inbox. Only
newly observed pending revisions enter TP delivery. If a preexisting request
lacks a complete rule or review token, its first sealed revision stays in
the inbox for manual review. A request first seen after rollout can still
route when its missing token arrives. These distinctions survive restarts.
Cancel leaves the request pending and Ignore hides only the displayed
revision locally. Neither action grants access or enrolls historical rows.

An unchanged baseline never initiates a stopped-sandbox refresh. The poller
checks the content hash of idle ledgers so another host process can record
new work without restarting the poller. It checks decision outboxes
separately because their delivery receipts can change independently.
Automatic reload follow-ups apply to new decisions only.

Each review identifies the task, sandbox, proposal and revision. It includes
the full rule, validation and risk evidence as untrusted data. For snapshots
over 64 KiB, TP must fetch the complete matching revision using the supplied
host command. Raw review tokens and effective policies stay on the host.

TP checks direct operator instructions and confirmed project decisions under
`projects/`. An explicit authorization applies only within its original scope,
conditions and lifetime. A task assignment, prior isolated grant, benign
assessment or recommendation supplies no new authority. For new or ambiguous
scope TP asks once with its recommendation, risk and exact rule. The host
does not interpret prose as standing permission or approve on delivery.
As with other host CLI actions, the local OS caller and native tool approvals
remain the trust boundary. The reason records the basis for the decision.

After explicit authority, use the task ID, request ID and revision originally
reviewed. A fresh inspection guards the mutation. The same input retries
idempotently. A changed reason or action for the same review conflicts.

```sh
paddock access show REQUEST --task TASK --refresh --json
paddock access approve REQUEST --task TASK --revision REVISION --reason "$basis" --json
```

Use `reject` with a public reason only when the backend advertises pending-only
rejection. On stock OpenShell, withholding approval leaves the proposal pending.
Ignore only hides that revision locally. All decision surfaces share one winner.

Inspect `tp_review_status` with `paddock access pending --json` or open the
review in Rex. A waiting review needs a registered TP with a saved conversation.
Use `paddock tp` to open it. The poller retries definitely unsent reviews
after fresh inspection, including those from stopped retained tasks.
`delivered` means native queue acceptance. Inspect `claimed`, `uncertain` or
damaged receipts manually. Blind replay could duplicate a review. A new
revision gets a new review. A terminal proposal ends retries.

Confirmed grants, supported rejections and definite backend failures go to
the pinned originating conversation. When a pending or unknown reload later
matches the approved policy version and hash, the poller sends a single
loaded or failed update. It replaces a definitely unsent acknowledgement.
An ambiguous mutation stays unresolved for operator inspection. The sandbox
checks `policy_reloaded: true` before retrying the work.

## macOS notifications

On macOS 13 or later with the Xcode Command Line Tools installed, run this
from the checkout to update `~/.local/bin/paddock` and install the optional
`Paddock.app` beside it.

```sh
mise run install-notifications
```

Allow notifications when macOS asks. If you previously declined, enable
Paddock in **System Settings → Notifications**. Restart an existing background
poller with `paddock github stop && paddock github start` so it uses the updated
CLI. Run `paddock github start` if you want to start background polling for
the first time.

Each new request gets its own banner. Click it to inspect the full rule, then
choose **Approve**, **Ignore**, or **Cancel**. Paddock refreshes the request
before review and checks the revision again on approval. Changed, resolved,
or unsupported requests cannot be approved from the old banner.

Choose **Ignore** directly from the banner's options to hide just that revision
in the local inbox. OpenShell keeps the request pending. In `paddock access inbox`,
press **Tab** to see ignored requests and **I** to restore one. Closing a banner
leaves the inbox unchanged.

Already delivered banners stay informational. Use `paddock access inbox` for
those requests. If the helper is missing or can't post, Paddock falls back to
the original AppleScript banner. Set `PADDOCK_DESKTOP_NOTIFICATIONS=0` before
starting the poller to disable both.

## CLI contract

```sh
paddock access list --task TASK --status all --refresh --json
paddock access show REQUEST --task TASK --refresh --json
paddock access decide REQUEST --decision-file FILE --json
paddock access reconcile REQUEST --task TASK --json
```

The legacy operator `pending`, `show`, `approve`, and `reject` syntax remains as projections and wrappers over the same `access-v1` ledger. Structured RPC inspection is the only refresh path; no formatted CLI output is parsed and no second inbox is written. Existing `access/*.json` history is read-only compatibility input and cannot supply review tokens or grant authority. Desktop notification metadata is stored in the same ledger. Operator decisions use the same durable guarded executor as integrations. JSON failures retain a structured receipt whenever decision intent was recorded. Full task and request IDs are required by the versioned interface. The [wire schema and synthetic examples](access-wire-v1.json) define the fields.

The `integration_results` feature identifies Paddock-owned action qualification, complete plain-text `review` fields, and normalized `outcome` fields. A fresh list is required before enabling controls. Inspection failures retain cached requests for audit but never make them actionable. Requests include terminal records so old cards can be resolved after a restart. An authoritative `no_decision` result means the known request has no unresolved decision intent; the integration may retry its exact frozen input and external ID. Unknown requests, incomplete ledgers, and uncertain observations never prove absence of intent.

An integration renders `review.summary` and `review.details` without shortening the reviewed scope. It validates identity, freshness, and decision attribution, then consumes `outcome.state` instead of reimplementing backend states:

- `unresolved`: retain the receipt and reconcile; never infer failure or repeat a mutation.
- `settled`: automatic recovery is complete; the summary still distinguishes grant, application, and notification status, including outcomes needing operator inspection.
- `review_ended`: this attempt is stale/conflicting and did not acquire the request. A different frozen decision key may be submitted through the same guarded engine.
- `not_submitted`: authoritative absence of intent for a known request; only the exact frozen input/key may be retried.

These fields are derived for responses and do not create a second persisted source of decision state. Storage/uncertain-outcome errors remain unresolved even when an in-memory receipt reports success.

## Exact reviewed rule

Qualified approval has semantics `exact_reviewed_rule`: it applies the exact displayed credential-free REST network rule to the recorded sandbox, with the captured review token. It does not freeze independent administrator changes to global/provider policy. The policy map key, full rule, task and actual sandbox identity are sealed into the stored revision.

The initial adapter accepts explicit executable scope and exact-host inspected REST endpoints. Credential bindings, signing, provider/token-grant authority, unsafe or unknown fields, flagged proposals, and destinations overlapping credential authority remain unavailable through this path. See [the network guarantee](access-network-guarantee.md).

Stock OpenShell 0.1.6 rejection can also revoke an approved rule. Because it cannot atomically reject only a pending proposal, the adapter does not expose that rejection action. Unsupported controls remain unavailable; the operator can inspect them explicitly. No host credentials or other host execution are granted by network approval.

## Authentication and lifecycle

The local OS caller is authenticated separately from the Slack actor asserted by Arnold. Decisions are scoped to caller, task and external ID, and bind the complete input; identical retries return the same receipt, changed payloads conflict. One durable winner owns each request. After an ambiguous backend outcome, reconciliation observes state and does not blindly reissue mutations or replace tokens.

Grant approval, runtime policy application, and native notification are separate states. Notifications use stable native message receipts; pending messages can retry, while claimed/uncertain messages require inspection. Native delivery may resume the same saved conversation after idle expiry, but never creates a replacement task or follows a new sandbox incarnation. Target-loss evidence is rechecked under the actual messaging lease. Terminal disposition cannot hide an already claimed, delivered, or uncertain receipt.

Pending proposals and unresolved decisions/notifications retain the workspace. Pending proposals do not retain a safely completed agent process. A runtime poller reconciliation pass services durable notification outboxes for stopped retained tasks. Repository trust and tool configuration use the existing controls, separately from task-bound network approval.

## Agent instructions and validation

Every prepared sandbox receives `/sandbox/.paddock/access-guide.md`, discoverable with `paddock --help`. Paddock adds the same guide pointer to initial launch instructions and authored `paddock message` deliveries. Keyed authored deliveries freeze `delivery_body` at admission; retries preserve it across upgrades while `body` remains the original idempotency input. Internal notifications and legacy receipts keep their original payloads. No extra guidance poller or startup notice is used.

The guide gives a fixed `policy.local` submission and bounded-wait fallback if OpenShell's own advisor guide is missing. Requesting review grants nothing; the agent waits for `policy_reloaded` before retrying work.

Automated tests use disposable registries, structured RPC fixtures and deterministic native message delivery. No live grants or deployment settings are changed. Live qualification must separately verify the deployed mTLS/API configuration, runtime policy load, a real dependency installation, and Slack interaction authorization.
