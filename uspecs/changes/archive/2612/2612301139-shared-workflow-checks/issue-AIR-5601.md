# voedger: run actionlint and zizmor from ci-action

- URL: https://untill.atlassian.net/jira/browse/AIR-5601
- ID: AIR-5601
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Linked issues: [AIR-5588](https://untill.atlassian.net/browse/AIR-5588) (parent), AIR-5599 (dependency)

## Problem

voedger keeps its own copy of the security checks for its build automation. The copy can fall behind the shared checks, and each tool update must be repeated in voedger.

## Cause

voedger copied the checks because ci-action had no shared version.

## Technical details

Depends on AIR-5599, which adds the reusable workflow `check_workflows.yml` to ci-action. Merge AIR-5599 into `main` of ci-action first. Before that, GitHub does not find the shared workflow, and the run fails.

### What

- In [check-workflows.yml](https://github.com/voedger/voedger/blob/41aa0acfdcc2f864b8c6b9046e7e018540d36ebf/.github/workflows/check-workflows.yml), replace the `actionlint` and `zizmor` jobs with a call to `untillpro/ci-action/.github/workflows/check_workflows.yml@main`
- Give the calling job `contents: read`. Keep `permissions: {}` at the workflow level. If the calling job grants less, GitHub does not start the workflow
- Pass no inputs and no secrets. Do not set `runs-on`, `steps` or `timeout-minutes` in the calling job, because the shared workflow sets them
- Keep the triggers without path filters and the concurrency group, so that the check can be a required check
- Keep `.github/actionlint.yaml` and `.github/zizmor.yml`. The shared workflow reads them from voedger. Keep the `ref-pin` policy in `.github/zizmor.yml`, because zizmor rejects `@main` by default
- In [workflows/README.md](https://github.com/voedger/voedger/blob/41aa0acfdcc2f864b8c6b9046e7e018540d36ebf/.github/workflows/README.md) and in the `[Workflow checks]` component of [dev/arch.md](https://github.com/voedger/voedger/blob/41aa0acfdcc2f864b8c6b9046e7e018540d36ebf/uspecs/specs/devops/dev/arch.md), state that the check steps and tool versions come from ci-action

  - In the diagram of `workflows/README.md`, add `check_workflows.yml` to the reusable workflows of ci-action, and connect `check-workflows.yml` to it
  - In `dev/arch.md`, state that `[Workflow checks]` gives `contents: read` to the calling job, not to each check job
  - In `dev/arch.md`, state that the versions of actionlint and zizmor are updated in ci-action, not by hand in voedger
- If the rules for `main` require the workflow checks, as the AIR-5591 rollout plans, use the new check names. Each name starts with the name of the calling job: `Workflows / actionlint` and `Workflows / zizmor`
- Keep the checks in their own workflow. `ci.yml` and `ci_pr.yml` skip pull requests that change only `pkg/istorage/**`, so a required check there would block these pull requests

The calling job:

```yaml
jobs:
  workflows:
    name: Workflows
    permissions:
      contents: read
    uses: untillpro/ci-action/.github/workflows/check_workflows.yml@main
```

### Acceptance criteria

- Every pull request and every push to `main` runs actionlint and zizmor, also when a pull request changes only `pkg/istorage/**`
- The checks appear as `Workflows / actionlint` and `Workflows / zizmor`, and the zizmor log lists the workflow files of voedger, not of ci-action
- A finding of actionlint or zizmor fails the check
- No workflow of voedger contains the check steps or the tool versions
- `workflows/README.md` and `dev/arch.md` describe the shared check
