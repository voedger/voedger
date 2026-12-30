# voedger: remove the call of the deleted ci-action check workflow

- URL: https://untill.atlassian.net/jira/browse/AIR-5605
- ID: AIR-5605
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Linked issues: [AIR-5588](https://untill.atlassian.net/browse/AIR-5588) (parent)

## Problem

The `Check workflows` run fails in voedger on every pull request and every push to `main`. The failure hides real problems and gives a wrong signal to developers.

## Cause

voedger calls a shared check workflow that ci-action no longer has. The shared CI now runs the same checks, so voedger does not need the separate workflow.

## Technical details

AIR-5602 is merged ([ci-action #51](https://github.com/untillpro/ci-action/pull/51), 30 December 2026). It added actionlint and zizmor to the `Validate code` job of the shared CI, and deleted the shared workflow `check_workflows.yml` that voedger calls. The last change of the workflow checks in voedger is [voedger #4719](https://github.com/voedger/voedger/pull/4719) (AIR-5601), which added the call. This issue removes it, and contains the work that AIR-5603 describes, because `main` of voedger does not have it yet.

### What

- Delete [check-workflows.yml](https://github.com/voedger/voedger/blob/b75b2271812cd20b4fb119754fbd95523ca55422/.github/workflows/check-workflows.yml)
- Do not change `ci.yml`, `ci_pr.yml` and `ci-full.yml`. They already call the shared CI, and get the checks from it without a setting
- Keep `.github/actionlint.yaml` and `.github/zizmor.yml`. The checks read them from voedger. Keep the `ref-pin` policy, because zizmor rejects `@main` by default
- Before the merge, make sure that no rule for `main` requires `Workflows / actionlint` or `Workflows / zizmor`. These checks no longer report a result
- In [workflows/README.md](https://github.com/voedger/voedger/blob/b75b2271812cd20b4fb119754fbd95523ca55422/.github/workflows/README.md), remove `check-workflows.yml` from the table, the sections and the diagram, and describe the checks as a part of the shared CI
- In [dev/arch.md](https://github.com/voedger/voedger/blob/b75b2271812cd20b4fb119754fbd95523ca55422/uspecs/specs/devops/dev/arch.md), remove the `[Workflow checks]` component, and move its description, flows, permissions and dependency rules to the components that call the shared CI

Note: `ci.yml` and `ci_pr.yml` skip changes that are only in `pkg/istorage/**`. The checks do not run for these changes, so do not make `Validate code` a required check while this filter exists.

Note: The daily test suite also runs the checks. A finding or a new security advisory for a used action stops the Go tests in each run, because they start only after `Validate code` passes.

Note: An open pull request fails in `Validate code` if its branch does not have the workflow changes from `main`. Update such a branch from `main`.

### Acceptance criteria

- `check-workflows.yml` does not exist, and `workflows/README.md` and `dev/arch.md` do not refer to it
- No workflow of voedger calls `check_workflows.yml` of ci-action
- Pull requests and pushes to `main` run actionlint and zizmor in `Validate code`, except when all changes are in `pkg/istorage/**`
- The zizmor log lists the workflow files of voedger, not of ci-action
