---
change_id: 2612301221-remove-check-workflows-call
type: ci
issue_url: https://untill.atlassian.net/jira/browse/AIR-5605
domains: [devops]
scope: [dev]
---

# Change request: Removal of the call to the deleted shared check workflow

Refs:

- [AIR-5605: voedger: remove the call of the deleted ci-action check workflow](./issue-AIR-5605.md)

## Why

The `[Workflow checks]` of voedger call the shared workflow `check_workflows.yml`, which AIR-5602 deleted from ci-action, so the `Check workflows` run fails on every pull request and push to `main` and hides real problems. The shared CI now runs the same checks in `Validate code`, so voedger does not need the separate workflow; this change also contains the work that AIR-5603 describes.

## What

Contributors get the workflow checks only from the shared CI:

- The failing `Check workflows` run and its checks `Workflows / actionlint` and `Workflows / zizmor` go away, and no voedger workflow calls the deleted shared workflow
- Pull requests and pushes to `main` run actionlint and zizmor in `Validate code` with the voedger configuration, except when all changes are in `pkg/istorage/**`
- The daily test suite also runs the checks, and a finding stops the Go tests of the run
- The workflow documentation and the development architecture describe the checks as a part of the shared CI

## How

Decisions:

- Describe the workflow checks once, in the `[Shared CI workflows]` component of the development architecture, because it runs `Validate code` for `[Pull request validation]`, `[Main branch validation]` and `[Daily validation]`; the flows of these callers refer to it instead of repeating the description
- Merge without a change to the rules for `main`, because on 2026-12-30 they require no status checks
- Use the run of this pull request as the integration check: no `Check workflows` run starts, and `Validate code` runs both checks on the head commit of the pull request and audits the files of voedger

Assumptions:

- ci-action keeps the checks in `Validate code` for every caller, because after this change voedger has no other workflow check

Out of scope:

- Running the workflow checks in forks, where the callers of the shared CI skip their jobs
- Running the workflow checks for changes only in `pkg/istorage/**`

References (internal):

- [component boundaries and repository scope of the development architecture](../../../../specs/devops/dev/arch.md)
- [repository condition of the shared CI callers](../../../../../.github/workflows/ci_pr.yml)

References (external):

- [`Validate code` job of the shared CI](https://github.com/untillpro/ci-action/blob/main/.github/workflows/ci.yml)
- [ci-action #51: the checks moved into the shared CI](https://github.com/untillpro/ci-action/pull/51)

## Provisioning and configuration

- [x] delete: [workflows/check-workflows.yml](../../../../../.github/workflows/check-workflows.yml)
- [x] update: [.github/actionlint.yaml](../../../../../.github/actionlint.yaml): in the comment, refer to the actionlint version of the shared CI of ci-action instead of the ci-action shared workflow

## Technical design

- [x] update: [dev/arch.md](../../../../specs/devops/dev/arch.md)
  - remove: `[Workflow checks]` from the layers and from the components
  - update: `[Shared CI workflows]` component: `Validate code` runs actionlint, with ShellCheck on the `run` scripts, and zizmor on all workflows and composite actions of voedger, with the voedger configuration; a finding fails `Validate code`, and then the Go tests do not start; the check steps, the runner and the tool versions come from ci-action; move the `impl` links of `.github/actionlint.yaml` and `.github/zizmor.yml` here
  - update: "Validating pull requests", "Validating main branch changes" and "Running full validation" scenarios: `[Shared CI workflows]` also runs the workflow checks, and the `[Workflow checks]: always` steps are removed
  - update: Permissions concern: remove the `[Workflow checks]` exception
  - update: Dependency references concern: refer to the workflow checks of `[Shared CI workflows]` instead of `[Workflow checks]`

## Construction

- [x] update: [workflows/README.md](../../../../../.github/workflows/README.md)
  - remove: the `check-workflows.yml` row from the overview table
  - update: "What it does" list of the ci-action `ci.yml`: add the checks with actionlint and zizmor after the copyright check
  - update: "Workflow checks" section: `Validate code` of the ci-action `ci.yml` runs the checks for `ci.yml`, `ci_pr.yml` and `ci-full.yml`, except when all changes are in `pkg/istorage/**`; the configuration files stay in voedger; a finding fails `Validate code`, and then the Go tests do not start; the check steps, the runner and the tool versions come from ci-action; remove the check names
  - update: diagram 1: remove `check-workflows.yml`, `check_workflows.yml` and the event that starts them, with their links and styles
