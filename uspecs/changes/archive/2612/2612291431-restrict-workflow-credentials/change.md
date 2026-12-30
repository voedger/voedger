---
change_id: 2612291239-restrict-workflow-credentials
type: ci
issue_url: https://untill.atlassian.net/jira/browse/AIR-5591
domains: [devops]
scope: [dev]
---

# Change request: Restricted workflow credentials and secured ctool infrastructure

Refs:

- [AIR-5591: voedger: restrict workflow credentials and secure ctool infrastructure](./issue-AIR-5591.md)

## Why

The public repository runs shared CI and cherry-pick workflows. The ctool integration jobs use static AWS keys, a shared SSH key and disabled SSH host verification, and they pass credentials to Terraform. Write, release and cloud credentials are therefore exposed more widely than the workflows need, and the cherry-pick workflow stays disabled until this exposure is closed.

## What

Contributors get CI and release workflows that give each job only the credentials it needs, with no change to what the workflows deliver:

- Pull Request builds and tests cannot reach repository-write, release or cloud credentials, and checkout leaves no credentials in the Git configuration
- Each workflow job gets read-only `GITHUB_TOKEN` access by default, and each Repository Secret is scoped to the operations that need it, after an audit and any required rotation
- ctool deployment, upgrade and cleanup use an SSH key of each run and verified SSH hosts, give the AWS keys only to the step that needs them, and cleanup also works after a failed run
- External actions and tools run at exact versions, the shared ci-action workflows run from `main`, and workflow changes pass workflow security checks
- Only authorized team members can start a cherry-pick, and a rejected request leaves release branches unchanged; the cherry-pick workflow is re-enabled only after private validation and the credential review are complete
- CI, storage tests, milestone updates and failure reporting continue to work as before

## How

Decisions:

- Keep the static AWS keys `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, because temporary credentials through a GitHub OIDC role need an AWS administrator; give them only to the AWS credentials action, and let all steps, also the always-run destroy, use the credentials that it exports to the job, without explicit key variables
- Generate a new SSH client key pair in each job, and authorize its public key on every node through cloud-init user data instead of the shared `amazonKey` key pair, because an AWS key pair of the run needs key pair permissions that only an AWS administrator can check or grant; keep the private key in runner temporary storage and in Terraform variables marked as sensitive, and load it without `webfactory/ssh-agent`
- Generate a new SSH host key in each job and install it on every node through the same cloud-init user data; verify it in the Terraform provisioner connections and in all runner `ssh` commands against a known hosts file of the run; accept that AWS account users who can read instance attributes can read this key until the run ends
- Keep copying the client key to the nodes for the SSH connections of ctool between nodes, also with the too-open file mode that the cluster init test needs, because the key opens only the instances of one run
- Generate the monitoring password in each job, and mask it with `add-mask` before its first use
- Keep the local Terraform backend on the ephemeral runner, and apply the saved plan instead of a new plan; after destroy, delete the plan, the state and all generated credentials in an always-run step, and upload no artifacts
- Use an exact Terraform CLI version in the workflow and exact provider versions in both configurations, without lock files, because a lock file update needs the HashiCorp release site, which is blocked for the development network; Terraform still checks the provider signatures
- Install an exact Go version on the ctool node from the official archive, instead of the `git.io` installer script
- Reference external actions by exact version tags and ci-action by `@main`, and let zizmor accept these references with the `ref-pin` policy of ci-action; accept that a publisher can move a tag, and that a ci-action change reaches voedger when it is merged
- Run the milestone scripts through the ci-action `bundled-scripts` action, which takes them from the same ci-action commit, instead of downloading them; the authorization and branch checks of cherry-picks stay in ci-action, and the voedger `cp.yml` keeps its inputs
- Add Dependabot with weekly `github-actions` updates for the workflows and composite actions and `terraform` updates for both configurations, with the 7-day cooldown of ci-action; without these updates, the exact versions stay unchanged also when a new version fixes a vulnerability; Dependabot does not change the `@main` references, and it does not read the Terraform CLI, Go, actionlint and zizmor versions in action inputs, environment variables and scripts, so these are updated by hand
- Add a workflow that runs actionlint 1.7.12 and zizmor 1.33.1, the versions of the ci-action checks, on each pull request and push to `main` without path filters, so that it can be a required check; fix the current findings in all workflows and composite actions instead of suppressing them, mainly by giving `${{ }}` values to `run` scripts through environment variables
- Reference local actions and reusable workflows with the `$/` syntax that zizmor recommends, as AIR-5589 does, and let actionlint ignore only its errors for this syntax
- Declare `permissions` in each workflow, also in the reusable `ci_cas.yml` and `ci_amazon.yml`, so that the read-only repository default is only a second barrier
- Keep `PERSONAL_TOKEN` for failure issues and milestone removal, and replace it with a fine-grained token that can write only the issues of `voedger/voedger`
- Record secret deletion, the required checks and the re-enabling of `cp.yml` as administrator steps after the merge, as AIR-5589 does; the repository settings and the token review and replacement are done by hand before the merge, outside this plan; delete the `AWS_SSH_KEY` secret after the merge, because the changed workflow no longer uses it

Assumptions:

- The IAM user of the static AWS keys can apply the changed configurations, because they call the same AWS actions as before
- The Ubuntu AMI of both configurations runs cloud-init, which installs authorized keys and SSH host keys from user data
- `PERSONAL_TOKEN` is a secret of `voedger/voedger` only, and no other repository uses it

Out of scope:

- The SSH options of ctool for connections between cluster nodes, which still skip host key checks; they are product behavior of ctool
- Temporary AWS credentials through a GitHub OIDC role, and the rotation or narrowing of the static AWS keys, because they need an AWS administrator
- Removal of resources after the loss of the runner itself; the local state is lost with the runner, so an administrator removes such resources in AWS

References (internal):

- [ctool deploy, upgrade and cleanup jobs](../../../../../.github/workflows/ctool-integration-test.yml)
- [Terraform plan and apply steps](../../../../../.github/actions/infrastructure-create-action/action.yml)
- [client key copy and sshd setup on the nodes](../../../../../cmd/ctool/scripts/terraform/modules/provision-sshd/main.tf)
- [Go installation and ctool build on the ctool node](../../../../../cmd/ctool/scripts/terraform/modules/provision-ctool/main.tf)
- [too-open key test in cluster init](../../../../../.github/actions/cluster-init-action/action.yml)
- [monitoring password handling](../../../../../.github/scripts/mon_password_set.sh)
- [ctool SSH options between nodes](../../../../../cmd/ctool/scripts/drafts/utils.sh)

References (external):

- [ci-action caller permissions and tokens](https://github.com/untillpro/ci-action/blob/main/README.md#caller-permissions-and-tokens)
- [cloud-init authorized keys and SSH host keys](https://cloudinit.readthedocs.io/en/latest/reference/modules.html#ssh)
- [Terraform connection host key](https://developer.hashicorp.com/terraform/language/resources/provisioners/connection)
- [zizmor pinning policies](https://docs.zizmor.sh/audits/#unpinned-uses)

## Provisioning and configuration

Versions:

| Dependency                              | Version |
| --------------------------------------- | ------- |
| `untillpro/ci-action`                   | `main`  |
| `actions/checkout`                      | v7.0.1  |
| `aws-actions/configure-aws-credentials` | v6.3.3  |
| `hashicorp/setup-terraform`             | v4.0.1  |
| `zizmorcore/zizmor-action`              | v0.9.2  |
| Terraform CLI                           | 1.17.3  |
| `hashicorp/aws` provider                | 6.75.0  |
| `hashicorp/null` provider               | 3.3.2   |
| `amazon/dynamodb-local` image           | 3.3.2   |
| Go on the ctool node                    | 1.27.5  |
| actionlint                              | 1.7.12  |
| zizmor                                  | 1.33.1  |

Use these versions in the items below: reference each action by its exact version tag, and ci-action by `@main`.

### Tools for local checks

- [x] install: actionlint 1.7.12
  - `go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12`
- [x] install: zizmor 1.33.1
  - `uv tool install zizmor==1.33.1`
- [x] install: ShellCheck 0.12.0, which actionlint runs on the `run` scripts, as on the runner
  - `winget install --exact --id koalaman.shellcheck --version 0.12.0`
- [x] install: OpenTofu 1.13.13, for offline format checks of the Terraform configurations
  - `winget install --exact --id OpenTofu.Tofu --version 1.13.13`, then `tofu fmt -check -recursive cmd/ctool/scripts`
  - the HashiCorp and OpenTofu registries are blocked for the development network, so `validate` runs only in the ctool workflow
  - both configurations are formatted with `tofu fmt -recursive cmd/ctool/scripts`, so the check passes, and each changed or new file must keep passing it

### Local changes before this plan

- [x] update: [ci.yml](../../../../../.github/workflows/ci.yml), [ci-full.yml](../../../../../.github/workflows/ci-full.yml), [cp.yml](../../../../../.github/workflows/cp.yml) and [ctool-integration-test.yml](../../../../../.github/workflows/ctool-integration-test.yml): add `permissions: contents: read`
- [x] update: [ci-pkg-storage.yml](../../../../../.github/workflows/ci-pkg-storage.yml) and [ctool-integration-test.yml](../../../../../.github/workflows/ctool-integration-test.yml): add `persist-credentials: false` to each checkout
- [x] update: [linkIssue.yml](../../../../../.github/workflows/linkIssue.yml) and [unlinkIssue.yml](../../../../../.github/workflows/unlinkIssue.yml): add `permissions: {}`

### CI and milestone workflows

- [x] update: [ci-pkg-storage.yml](../../../../../.github/workflows/ci-pkg-storage.yml): use the exact version of `actions/checkout`
- [x] update: [ci_cas.yml](../../../../../.github/workflows/ci_cas.yml) and [ci_amazon.yml](../../../../../.github/workflows/ci_amazon.yml)
  - add: `permissions: contents: read` at the top level
  - update: use the exact tag of the `amazon/dynamodb-local` service image in `ci_amazon.yml`
- [x] update: [linkIssue.yml](../../../../../.github/workflows/linkIssue.yml) and [unlinkIssue.yml](../../../../../.github/workflows/unlinkIssue.yml)
  - replace: `curl ... | bash` with a step that uses `untillpro/ci-action/bundled-scripts@main`, followed by `bash "$CI_ACTION_SCRIPTS/linkmilestone.sh"` or `bash "$CI_ACTION_SCRIPTS/unlinkmilestone.sh"`

### ctool integration test workflow

- [x] update: [ctool-integration-test.yml](../../../../../.github/workflows/ctool-integration-test.yml)
  - add: `timeout-minutes: 180` to `deploy` and `upgrade`
  - update: use the exact version of `aws-actions/configure-aws-credentials`, which keeps receiving the static AWS keys
  - remove: `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` from all other steps, `TF_VAR_gh_token`, `secrets.AWS_SSH_KEY`, and the `webfactory/ssh-agent` step
  - add: a step after checkout that generates an Ed25519 client key and an Ed25519 host key in `$RUNNER_TEMP`, exports them as Terraform variables, and writes a known hosts file of the run with the host key for all hosts
  - update: `SSH_OPTIONS`: use the client key, `IdentitiesOnly=yes`, `StrictHostKeyChecking=yes` and the known hosts file of the run, instead of `UserKnownHostsFile=/dev/null` and `StrictHostKeyChecking=no`
  - update: generate `MON_PASSWORD` in each job with `openssl rand`, and mask it with `add-mask` before it is written to `GITHUB_ENV`, instead of `test_voedger_pass`
  - add: always-run step after "Terraform destroy" that deletes `terraform.tfplan`, the Terraform state, `.terraform/` and the generated keys
  - update: use the exact version of `actions/checkout`
- [x] update: [infrastructure-create-action/action.yml](../../../../../.github/actions/infrastructure-create-action/action.yml)
  - update: use the exact version of `hashicorp/setup-terraform`, with `terraform_version: 1.17.3`
  - update: apply the saved plan: `terraform apply -auto-approve terraform.tfplan`

### Terraform configurations

Apply each change to both configurations: [terraform](../../../../../cmd/ctool/scripts/terraform/) for `n5` and [drafts/ce/terraform](../../../../../cmd/ctool/scripts/drafts/ce/terraform/) for `n1`. Their `modules` folders are identical copies.

The configurations change because they hold what this change replaces:

- `gh_token` receives `REPOREADING_TOKEN`, but no resource uses it
- The instances use the shared `amazonKey` key pair, and the provisioners copy the shared private key to every node; a client key of the run, which cloud-init authorizes, replaces both
- The provisioner connections do not check host keys; a host key of the run and `host_key` let Terraform verify each node
- The provisioners install Go with an installer script from a shortened URL
- Without version constraints, each run takes the latest provider versions

Items:

- [x] create: [versions.tf](../../../../../cmd/ctool/scripts/terraform/versions.tf): require `hashicorp/aws` and `hashicorp/null` as exact versions
- [x] update: [variables.tf](../../../../../cmd/ctool/scripts/terraform/variables.tf)
  - remove: `gh_token`
  - update: mark `ssh_private_key` as `sensitive`
  - add: `ssh_public_key`, `ssh_host_public_key` and `ssh_host_private_key` (sensitive)
- [x] update: [cluster.tf](../../../../../cmd/ctool/scripts/terraform/cluster.tf) and [voedger_ce.tf](../../../../../cmd/ctool/scripts/drafts/ce/terraform/voedger_ce.tf)
  - remove: `key_name = "amazonKey"` from the instances
  - add: cloud-init `user_data` that authorizes `ssh_public_key` with `ssh_authorized_keys`, installs the host key with `ssh_keys`, deletes the host keys of the AMI with `ssh_deletekeys`, and generates no other host keys with `ssh_genkeytypes: []`
  - update: give `ssh_host_public_key` to the provisioning modules
- [x] update: [provision-sshd/main.tf](../../../../../cmd/ctool/scripts/terraform/modules/provision-sshd/main.tf) and [provision-ctool/main.tf](../../../../../cmd/ctool/scripts/terraform/modules/provision-ctool/main.tf)
  - add: `host_key` in each `connection` block
  - update: install Go 1.27.5, the version of `cmd/ctool/go.mod`, from `https://go.dev/dl/go1.27.5.linux-amd64.tar.gz` into the same `$HOME/.go`, instead of `curl -L https://git.io/vQhTU | bash`

### Workflow checks

- [x] fix: the `template-injection` and `self-repository` findings of zizmor in all workflows and composite actions
  - `zizmor --fix=all .`, then review each change
  - `run` scripts receive the `${{ }}` values that zizmor flags through environment variables, and local actions and workflows are referenced with `$/` instead of `./`
- [x] create: [.github/zizmor.yml](../../../../../.github/zizmor.yml): accept exact version tags and `@main` in `uses` with the `ref-pin` policy of `unpinned-uses`, as ci-action does
- [x] create: [.github/actionlint.yaml](../../../../../.github/actionlint.yaml): ignore only the actionlint errors for `$/` references, as ci-action does
- [x] fix: the ShellCheck findings that actionlint reports in the `run` scripts
- [x] create: [workflows/check-workflows.yml](../../../../../.github/workflows/check-workflows.yml)
  - run on each pull request and push to `main`, without path filters, with `permissions: {}` at the top level, `contents: read` for each job and `timeout-minutes: 5`
  - run actionlint from its GitHub release archive
  - run zizmor through `zizmorcore/zizmor-action`, with `advanced-security: false`
  - check out with `actions/checkout` and `persist-credentials: false`

### Repository automation

- [x] create: [.github/dependabot.yml](../../../../../.github/dependabot.yml)
  - weekly `github-actions` updates for `/` and `/.github/actions/*`, and weekly `terraform` updates for both configurations
  - `cooldown` of 7 days, and one group for each ecosystem

### Manual steps for administrators

These steps are not to-do items, because they need administrator rights in GitHub, or a rollout decision. Track them in AIR-5591.

After the merge:

1. Delete the `AWS_SSH_KEY` secret, which the changed workflow no longer uses.
   - `gh secret delete AWS_SSH_KEY -R voedger/voedger`
2. Delete the secrets that no workflow of `main` uses: `AUGMENT_SESSION_AUTH`, `CODECOV_TOKEN`, `DOCKER_USERNAME` and `DOCKER_PASSWORD`.
3. In the rules for `main`, require the checks of `check-workflows.yml`.

Notes:

- The `rc` and `release` branches keep the old workflow files. Their old ctool workflow stops working when `AWS_SSH_KEY` is deleted, and the new version reaches them when `rc` is created again from `main`
- The `release` branch refers to `DOCKER_USERNAME` and `DOCKER_PASSWORD` only through `cd-voedger.yml@main`, which `main` does not have

## Technical design

- [x] update: [dev/arch.md](../../../../specs/devops/dev/arch.md)
  - add: `*AWS` to the external systems, as the account in which the ctool integration test creates and destroys its instances
  - add: `[Workflow checks]` to the validation entry points, with actionlint, zizmor and their configuration files, and add it without path filters to the "Validating pull requests" and "Validating main branch changes" scenarios
  - add: `[ctool integration test]` component and a scenario for its manual run: the static AWS keys of the AWS credentials step, the SSH client and host keys of the run that cloud-init installs, deploy, upgrade, and cleanup
  - add: `[Milestone updates]` and `[Cherry-pick requests]` components for the issue-triggered workflows, which run the ci-action bundled scripts and reusable workflow from `main`; the cherry-pick jobs run in the `release-automation` environment
  - update: "Permissions" concern: each workflow declares its permissions, so that the read-only repository default is a second barrier; name the jobs that need more than `contents: read`, and the Repository Secrets that each workflow passes
  - add: "Dependency references" concern: exact version tags for external actions, `main` for ci-action, `$/` for local actions and reusable workflows, and weekly Dependabot updates with a 7-day cooldown

## Construction

- [x] update: [workflows/README.md](../../../../../.github/workflows/README.md)
  - add: `check-workflows.yml` to the "Workflows Overview" table and to the overall workflow diagram, and correct the `cp.yml` trigger to an issue opened with a `cprc` or `cprelease` title
  - update: the `ci_pr.yml` example, which passes `GITHUB_TOKEN` as `reporeading_token`
  - update: "CI-Action Scripts Used": the milestone workflows take their scripts from `untillpro/ci-action/bundled-scripts@main` through `CI_ACTION_SCRIPTS`, and the cherry-pick scripts run inside the ci-action `cp.yml`
  - add: "Workflow checks" and "ctool integration test" sections with the trigger and the main steps of each workflow, and a "Credentials and dependencies" section that links to the "Permissions" and "Dependency references" concerns of [dev/arch.md](../../../../specs/devops/dev/arch.md) instead of repeating them

## Quick start

Check a workflow change locally before you push it:

1. Install actionlint, zizmor, ShellCheck and OpenTofu, as the items in "Tools for local checks" show.
2. Make sure that ShellCheck is in `PATH`.
3. In the repository root, use this command: `actionlint`.
4. In the repository root, use this command: `zizmor --offline .`.
5. If you changed a Terraform configuration of ctool, use this command: `tofu fmt -check -recursive cmd/ctool/scripts`.
6. If a command shows a finding, correct the finding. Then do steps 3 to 5 again.

Note: actionlint uses ShellCheck to examine the `run` scripts. Without ShellCheck, actionlint does not show the ShellCheck findings that `check-workflows.yml` shows.
