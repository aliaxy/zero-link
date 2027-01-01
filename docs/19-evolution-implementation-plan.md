# zero-link evolution implementation plan

**Status** — [M0 passed](21-m0-verification.md) at `66e5cb1`. The
[M1 task list](22-m1-admin-sessions.md) records the decisions agreed against `adddd72`.
The [design notes](18-optimization-and-agent-evolution.md) explain the failure cases,
candidate solutions and demo. [Stages 1–9](16-implementation-plan.md) remain the
history of the existing system.

## Product and scope

Build an open-source Go backend that one developer can run locally, measure and explain in an interview. A visitor must
be able to follow a short link independently of the agent, its host and any model provider. The first agent demo asks
which of three channels gained the most recorded visits in the last seven complete UTC days compared with the preceding
seven. The answer must cite the links and dates, distinguish relative from absolute gains, and state what the data
cannot establish. A request to disable a link must be denied.

Use roughly 60% of the effort for Go backend engineering, 25% for MCP integration and access control,
and 15% for agent behavior and evaluation. These proportions guide scope decisions. Advance on evidence
without a calendar deadline. Keep the single-admin installation practical. Require a measured need and
an operational plan before adding infrastructure such as a durable event stream or analytics store.

## Delivery sequence

Work through M0 → M1 → M2 → M3 → M4 → M5 → M6 in order. M1, M2 and M3 can each build on M0
once their fixtures are stable. The sequential order lets one developer study each problem and
attribute changes to a specific revision. Decide whether M7 is worth doing after M6.

| Milestone                                | Technical prerequisites             | Evidence required to finish                                                                                                                                                                 | Decision to revisit at entry                                                                               |
| ---------------------------------------- | ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| M0 · Reproducible baseline               | Existing services and migrations    | [Exit checklist](20-m0-reproducible-baseline.md#exit-checklist), including two isolated runs, CI and Baseline A                                                                             | Resolve fixture failures against the actual loaders and HTTP contracts                                     |
| M1 · Admin sessions                      | M0                                  | [Exit checklist](22-m1-admin-sessions.md#exit-checklist) including seven CI checks, real browser login, recovery, concurrent rotation, session revocation, dependency failures and rollback | [Session contract](22-m1-admin-sessions.md#session-contract) and cutover constraints                       |
| M2 · Short-code ownership and resolution | M0                                  | One owner under contention, archived codes remain reserved, two RPC instances resolve committed links despite missed notifications. Verify edit, disable, deletion, expiry and restart      | Case compatibility, rollout and rollback, filter misses, stale reads and dependency errors                 |
| M3 · Visit accounting                    | M0 and stable link fixtures         | For 100 accepted visits by one IP on one UTC day, verify 100 PV and 1 UV. Cover two IPs, date boundaries, failures, queue loss and shutdown under race detection                            | Transaction and deduplication design, loss budget and whether durable delivery is justified                |
| M4 · Performance evidence                | M1–M3                               | Repeatable comparisons, spread, trace and bottleneck explanation. Demonstrate one improvement or document a measured limit                                                                  | Select the bottleneck from measurements and set targets against a control                                  |
| M5 · Read-only MCP                       | M1–M4                               | Real host discovery and calls, denied out-of-scope reads and writes, expiry, revocation and timeouts. Repeat redirects with MCP off and during concurrent reads                             | Pin host, SDK and protocol. Review a local stdio adapter, restricted link-api identity and resource checks |
| M6 · Agent evaluation                    | M5                                  | Compare deterministic and agent reports on 20 tasks over three runs. Require at least 18 correct per run, zero unauthorized results or writes and zero fabricated figures                   | Freeze fixtures, scoring rules, model configuration, cost and time limits                                  |
| M7 · Optional controlled creation        | M6 and demonstrated need for writes | Human approval tied to the exact operation, auditable outcome, safe replay and independent write shutdown. Test denial, expiry, concurrency and crashes                                     | Decide whether creation merits the added trust, persistence and recovery requirements                      |

The numerical criteria are targets. Use the detailed [design scenarios](18-optimization-and-agent-evolution.md)
when defining tests. Keep multi-tenancy, autonomous remediation, remote MCP hosting, a dedicated chat UI
and a general-purpose public API in the [backlog](15-future-roadmap.md) or out of scope.

### Independent release points

| Point                                   | Demonstration                                                                                       | What to retain                                                                       |
| --------------------------------------- | --------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| Backend Release · M4                    | Reproduce a two-instance failure, show the fix and explain its cost                                 | Regression tests, paired runs, trace and known limits                                |
| Agent Release · M6                      | Five-minute demo with a seven-day comparison, citations, a missing-evidence case and a denied write | Synthetic dataset, sanitized tool transcript, scoring sheet and one failure analysis |
| Controlled Agent Release · M7, optional | Approve one creation, replay it safely and deny an altered request                                  | Approval, audit, replay and recovery evidence                                        |

Choose version numbers when preparing each release. A release point is a usable stopping point.
Publishing, tagging and deployment are separate operations.

## Engineering decisions

| Area           | Decision and rationale                                                                                                                                                                                                  |
| -------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Development    | Use Nix and devenv for pinned tools and host processes. Keep [local infrastructure](../deploy/docker-compose.infra.yml) and [full deployment](../deploy/docker-compose.yml) separate because they share resource names. |
| Commands       | Keep the developer interface in Make. Reuse it from devenv and GitHub Actions. Document new commands when they land.                                                                                                    |
| Testing        | Keep one root Go module. Use build tags and `tests/internal/testenv` to share isolated infrastructure between tests and benchmarks. Production packages must never import test helpers.                                 |
| CI             | Use GitHub Actions on PRs and pushes to main. Verify real test execution, both service builds, the SPA and Compose. Keep benchmarks separate and deployment out of scope.                                               |
| Measurements   | Provide k6 in an optional devenv profile. Version workloads and sanitized findings. Preserve raw outputs separately and identify each run by revision and run ID.                                                       |
| Agent boundary | Enforce identity, resource access and request budgets in the backend. Keep business calculations deterministic and use the agent to select tools, explain results and disclose uncertainty.                             |

Record consequential decisions in English in `docs/adr/` alongside the task that makes them.
Include context, alternatives, decision, trade-offs, evidence and conditions for reconsideration.
For example, an ADR about keeping the in-memory queue should cite measured losses and the agreed
loss budget. Leave unresolved options open until the relevant review.

## Performance comparisons

| Point      | Revision to preserve                                           | Question                                    |
| ---------- | -------------------------------------------------------------- | ------------------------------------------- |
| Baseline A | Clean commit containing the M0 harness, before service changes | How does the original business code behave? |
| Baseline B | After M1–M3 and before M4 optimizations                        | What changed with correctness fixes?        |
| Experiment | One candidate change relative to a named control               | Which measurement moved and why?            |
| Final      | Selected M4 implementation                                     | Does the effect persist across repeat runs? |

Keep the service SHA, harness revision, dependency versions, machine limits, seed, configuration
and exact commands for each point. Rerun matched controls in M4. Compare A with B for the combined
cost of correctness changes and B with Final for optimization effects. Isolate individual changes
with paired experiments. If dependencies, fixtures or schema change, document compatibility and rerun
on separate disposable stores. Label unmatched results as observations and avoid causal claims.

The [M0 control](20-m0-reproducible-baseline.md#baseline-a-protocol) measures a fixed arrival rate.
Keep the M4 concurrency sweep and overload tests separate. At the chosen steady load require correct
destinations, no unexpected errors and no queue drops. Investigate a median p99 regression over 10%
at equal offered load. Report run-to-run spread and unresolved accounting differences.

## How a task ships

1. Start the requested task on a plain branch from current `main` using `git checkout -b <type>/<name>`.
   Follow [AGENTS.md](../AGENTS.md) and the [Git workflow](17-git-workflow.md). Keep one task per branch.
2. Inspect the current implementation, reproduce the problem safely and save the before-state.
   Explain the mechanism, compare alternatives and agree on observable acceptance criteria.
3. Update the design note or ADR as needed. Add tests, make the smallest change and collect
   after-state evidence. Review schema changes, backfills and recovery separately before migration work.
4. Review the diff and tests. Record verification commands, results, limitations and rollback steps.
   Assign each follow-up to a milestone. Keep secrets and machine-specific values out of Git.
5. Show staged changes and the proposed English Conventional Commit message. Wait for explicit
   confirmation before each commit, including a merge or squash commit. Omit automated attribution.
6. Through M0-03, use the existing reviewed branch workflow. Use M0-04 as the first workflow PR
   and verify the checks on its PR and subsequent main push. From then on, push one task per PR,
   include context, approach, evidence, risks and rollback, and squash only after review, passing
   checks and confirmation. Verify main before deleting the merged task branch. Leave remote branch
   protection settings unchanged.

## Milestone review and learning

At each exit, compare the results to the acceptance criteria, preserve evidence and assign remaining
defects. Before implementing the next milestone, run a fresh design interview using those findings.
Confirm scope, alternatives, dependencies, risks and rollback, then write its detailed English task plan.
Detailed task plans exist for M0 and M1. Approval of a plan does not start implementation.

Use a separate, non-blocking mock interview. The developer explains the result first, then reviews
follow-up questions, corrections and remaining knowledge gaps. Keep reusable decisions in the repository
and personal practice in conversation.

| Milestone | Interview prompt                                                          |
| --------- | ------------------------------------------------------------------------- |
| M0        | How do you prove CI ran the suite and never touched development data?     |
| M1        | What happens when two requests refresh one session at the same time?      |
| M2        | How can a committed link return a false 404 on another instance?          |
| M3        | Which failures can separate a 302, a committed event and daily PV?        |
| M4        | Which profile, trace and paired measurement support the bottleneck claim? |
| M5        | Why must scopes and ownership checks survive a direct HTTP call?          |
| M6        | How do you score a plausible answer that cites incomplete data?           |
| M7        | What prevents a retry from replaying approval for a different target?     |
