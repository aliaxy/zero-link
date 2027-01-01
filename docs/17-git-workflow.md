# Git Workflow

## Branch Workflow

Do not make task changes directly on `main`. Create a task branch from `main` before implementation work.

Branch prefixes should match the task type:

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
feat/link-redirect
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

## Task pull requests

1. Start from current `main` with `git checkout -b <type>/<name>`. Use one plain branch per task.
   Keep local configuration, credentials, raw test events and benchmark output out of the diff.
2. Follow the [delivery plan](19-evolution-implementation-plan.md#how-a-task-ships). Review the
   staged diff and run `git diff --cached --check`. Agents must show the staged changes and proposed
   English commit message and obtain explicit confirmation before each commit, including a merge
   or squash commit. Omit automated attribution.
3. With authorization, push the branch and open a PR targeting `main`. Describe the problem,
   approach, verification commands, sanitized results, limitations, risks and rollback.
4. Check the [workflow](../.github/workflows/ci.yml) for the PR revision. Require successful
   Quality, Race and coverage, Service build, SPA build, Compose and Isolated E2E jobs.
   Review each job's final `phase=complete exit=0`. For test jobs, check counts
   and `verified=true`. Inspect the race coverage artifact and the sanitized
   E2E lifecycle transcript. A verified test stream alone cannot establish job success.
   [CI publishes limited evidence](adr/0004-github-actions.md#evidence). Check individual
   test names in the local `.cache/test-results/<suite>.<suffix>/summary.txt` only.
   Keep that file and raw test events out of PRs and uploaded artifacts.
5. Squash after review, passing checks and confirmation. Verify the separate push run on
   `main` and the merged revision before deleting the task branch. Leave branch protection unchanged.

The [M0 verification record](21-m0-verification.md#hosted-checks) links both runs for
[PR #1](https://github.com/aliaxy/zero-link/pull/1). That PR used Rebase and merge by explicit
request. Squash remains the default for subsequent tasks.
