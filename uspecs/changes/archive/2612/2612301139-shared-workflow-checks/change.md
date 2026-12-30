---
change_id: 2612301122-shared-workflow-checks
type: ci
issue_url: https://untill.atlassian.net/jira/browse/AIR-5601
domains: [devops]
scope: [dev]
---

# Change request: Workflow checks from the shared ci-action workflow

Refs:

- [AIR-5601: voedger: run actionlint and zizmor from ci-action](./issue-AIR-5601.md)

## Why

The `[Workflow checks]` of voedger are a copy of the actionlint and zizmor checks. The copy can fall behind the shared checks, and each tool update must be repeated in voedger. ci-action now has the reusable workflow `check_workflows.yml` (AIR-5599), so voedger can call it instead of keeping the copy.

## What

Contributors get the same workflow checks, but from ci-action:

- Every pull request and every push to `main` still runs actionlint and zizmor, also when a pull request changes only `pkg/istorage/**`, and a finding still fails the check
- The check steps and the tool versions come from ci-action, so a tool update in ci-action applies to voedger with no change in voedger
- The checks still use the actionlint and zizmor configuration of voedger and audit the workflows of voedger
- The checks appear as `Workflows / actionlint` and `Workflows / zizmor`, so a rule for `main` that requires them must use these names
- The workflow documentation and the development architecture describe the shared check

## How

Decisions:

- Tie the `$/` ignore entries of the voedger actionlint configuration to the actionlint version of ci-action: voedger removes them after ci-action moves to a version that accepts `$/` references
- Keep the Dependabot configuration unchanged: ci-action updates the actions of the shared workflow, and the other voedger workflows still reference external actions
- Merge without a change to the rules for `main`, because on 2026-12-30 they require no status checks
- Use the run of this pull request as the integration check, because only GitHub resolves the call to the shared workflow: local actionlint and zizmor runs cannot show the check names or the files that the shared workflow audits

Assumptions:

- ci-action keeps the job names `actionlint` and `zizmor` in its shared workflow, because the names of the required checks contain them

Out of scope:

- Pinning the shared workflow to a verified ci-action commit instead of `main`
- Making the workflow checks required on `main`: this stays a manual step of the AIR-5591 rollout, with the new check names

References (internal):

- [actionlint exceptions for the `$/` references](../../../../../.github/actionlint.yaml)
- [Dependabot update scope](../../../../../.github/dependabot.yml)
- [dependency update rules of the development architecture](../../../../specs/devops/dev/arch.md)

References (external):

- [shared check workflow of ci-action](https://github.com/untillpro/ci-action/blob/main/.github/workflows/check_workflows.yml)
- [ci-action rules for callers and required check names](https://github.com/untillpro/ci-action/blob/main/README.md#check_workflowsyml---github-actions-checks)
- [ci-action guidance on pinning a caller to a commit](https://github.com/untillpro/ci-action/blob/main/README.md#pin-a-caller-to-a-verified-revision)

## Provisioning and configuration

- [x] update: [workflows/check-workflows.yml](../../../../../.github/workflows/check-workflows.yml): call the shared workflow of ci-action instead of the local check jobs
  - remove: the `actionlint` and `zizmor` jobs, with their steps, runner, timeout and tool versions
  - add: the job `workflows`, named `Workflows`, that calls `untillpro/ci-action/.github/workflows/check_workflows.yml@main` with `permissions: contents: read`, and without inputs or secrets
  - keep: the `pull_request` and `push` triggers without path filters, `permissions: {}` at the top level and the concurrency group
- [x] update: [.github/actionlint.yaml](../../../../../.github/actionlint.yaml): in the comment, refer to the actionlint version of the ci-action shared workflow instead of actionlint 1.7.12, as the condition to remove the `$/` ignore entries

## Technical design

- [x] update: [dev/arch.md](../../../../specs/devops/dev/arch.md)
  - update: `[Workflow checks]` component: calls the ci-action reusable workflow `check_workflows.yml` at `main`, which runs actionlint and zizmor on the files of voedger with the voedger configuration; the check steps, the runner and the tool versions come from ci-action
  - update: Permissions concern: `[Workflow checks]` gives `contents: read` to the job that calls the ci-action workflow, not to each check job
  - update: Dependency references concern: ci-action updates the actionlint and zizmor versions, and only the Terraform CLI and Go versions are updated by hand

## Construction

- [x] update: [workflows/README.md](../../../../../.github/workflows/README.md)
  - update: "Workflow checks" section: `check-workflows.yml` calls `untillpro/ci-action/.github/workflows/check_workflows.yml@main`; the check steps, the runner and the tool versions come from ci-action, and the configuration files stay in voedger; a required check must use the names `Workflows / actionlint` and `Workflows / zizmor`
  - update: diagram 1: add `check_workflows.yml` to the CI-Action reusable workflows, connect `check-workflows.yml` to it, and move the pass and fail outputs to it
