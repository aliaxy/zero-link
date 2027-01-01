# Git Workflow

## Branch Workflow

Keep `main` free of direct changes. From M1 onward, create one branch per milestone
from current `main`. Reuse it across planning, implementation and local acceptance.
Use a separate branch for standalone work outside the milestone.

Choose the prefix for the overall purpose of the branch. A feature branch can also contain
documentation, test and CI commits.

| Prefix   | Use                                                        |
| -------- | ---------------------------------------------------------- |
| `docs/`  | Documentation-only changes                                 |
| `chore/` | Project maintenance, configuration, and repository hygiene |
| `feat/`  | New user-facing or system capability                       |
| `fix/`   | Bug fixes                                                  |
| `ci/`    | CI/CD changes                                              |

Examples:

```text
chore/config-example-local
docs/update-local-development
feat/m1-admin-sessions
fix/cache-invalidation
ci/add-github-actions
```

## Commit Message Format

zero-link uses Conventional Commits:

```text
<type>(<scope>): <subject>
```

The scope is optional. The subject must be concise, written in English, and no longer than 72 characters.

## Allowed Types

| Type       | Use                                        |
| ---------- | ------------------------------------------ |
| `feat`     | New user-facing or system capability       |
| `fix`      | Bug fix                                    |
| `docs`     | Documentation-only change                  |
| `style`    | Formatting or style-only change            |
| `refactor` | Code restructuring without behavior change |
| `test`     | Test changes                               |
| `chore`    | Project maintenance                        |
| `ci`       | CI/CD changes                              |
| `build`    | Build system, dependencies, packaging      |
| `perf`     | Performance improvement                    |
| `revert`   | Revert a previous commit                   |
| `security` | Security improvement or vulnerability fix  |

## Valid Examples

```text
docs: add project documentation set
chore(project): initialize repository skeleton
build(nix): add go-zero tooling
feat(link-api): add redirect route
fix(cache): invalidate stale short link cache
test(link-rpc): add redirect resolution tests
security(auth): harden password hashing
```

## Invalid Examples

```text
add docs
Docs: add docs
feat add api
chore_: random cleanup
docs: this subject is intentionally written far beyond the maximum subject length and should fail
```

## Local Hook Installation

Install repository hooks with:

```bash
make install-hooks
```

This configures Git to read hooks from `.githooks/`.

## Bypassing The Hook

Avoid bypassing the hook. If an emergency requires it, Git supports `--no-verify`, but the commit message should still
be corrected before review.

## Milestone pull requests

1. Start once with `git checkout -b <type>/<name>` from current `main`. Continue on the same
   branch for each [planned task](19-evolution-implementation-plan.md#how-a-task-ships).
   Keep local configuration, credentials, raw test events and benchmark output out of Git.
2. Explain each task, review the diff, fix findings and review the fixes. Run the relevant
   local checks and record sanitized evidence. Split each task into one or more focused commits.
   For every commit, run `git diff --cached --check`, show the staged changes and proposed
   English message and wait for explicit user confirmation. Omit automated attribution.
3. After the last task, review `git diff main...HEAD` and the full commit series. Run the
   milestone's complete local checks and acceptance scenarios. With authorization, push the
   branch and open one PR targeting `main`. Map tasks to commits and include the problem,
   approach, verification commands, results, limitations, risks and rollback.
4. Check the [workflow](../.github/workflows/ci.yml) for the exact PR revision. Require
   Quality, Race and coverage, Service build, SPA build, Compose and Isolated E2E.
   [M1-07](22-m1-admin-sessions.md#m1-07-require-frontend-session-tests) adds Frontend
   Session Tests as a seventh check. Verify each job's final phase, exit and cleanup.
   For Go test jobs check counts and `verified=true`. Inspect the race coverage artifact,
   the sanitized E2E lifecycle transcript and the frontend execution summary once available.
   Keep named local test results and raw events private under the [CI evidence policy](adr/0004-github-actions.md#evidence).
   Fix failures on the same branch and recheck the updated PR revision.
5. After approval and passing checks, use **Rebase and merge** to retain the reviewed commit
   sequence. GitHub assigns new commit IDs. Verify the merged content and the separate push
   run for the resulting `main` revision. Report both run links and the merged SHA to the
   user in the final acceptance summary. Delete the local and remote branches only after all checks
   pass and cleanup is authorized. Leave branch protection unchanged.

The [M0 verification record](21-m0-verification.md#hosted-checks) illustrates how to distinguish
a PR test merge from the subsequent push to `main`.
