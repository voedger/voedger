# voedger: restrict workflow credentials and secure ctool infrastructure

- URL: https://untill.atlassian.net/jira/browse/AIR-5591
- ID: AIR-5591
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Linked issues: [AIR-5588](https://untill.atlassian.net/browse/AIR-5588) (parent)

## Why

The public `voedger/voedger` repository uses shared CI and cherry-pick workflows. Its ctool integration jobs currently use static AWS keys, share an SSH key, disable SSH host verification and pass credentials to Terraform. The cherry-pick workflow is disabled pending private validation.

## What

The repository changes are implemented on the branch `AIR-5591-restrict-workflow-credentials`, pending review and merge. The repository settings and the token review are done by hand before the merge. The secret deletion, the required checks and the re-enabling of `cp.yml` follow after the merge.

### Restrict `GITHUB_TOKEN` and checkout credentials

- Declare read-only `GITHUB_TOKEN` permissions in every workflow, also in the reusable storage test workflows, so that the read-only repository default is only a second barrier
- Disable checkout credential persistence in storage and ctool workflows. Use the shared checkout action that removes credentials after checkout
- Disable all `GITHUB_TOKEN` permissions in `linkIssue.yml` and `unlinkIssue.yml`
- Set the default workflow permissions of the repository to read-only

### Separate credentials

- Audit the permissions and repository access of `REPOREADING_TOKEN` and `PERSONAL_TOKEN`. Rotate credentials if previous exposure cannot be ruled out
- Keep the current use of `REPOREADING_TOKEN`. Replace `PERSONAL_TOKEN` with a fine-grained token that can write only the issues of `voedger/voedger`. [AIR-5592](https://untill.atlassian.net/browse/AIR-5592) proposes a separate release token
- Keep write, release and infrastructure credentials out of pull request builds and tests
- After the merge, delete `AWS_SSH_KEY`, which the changed workflow no longer uses, and the secrets that no workflow of `main` uses: `AUGMENT_SESSION_AUTH`, `CODECOV_TOKEN`, `DOCKER_USERNAME` and `DOCKER_PASSWORD`

### Protect ctool infrastructure

Both Terraform configurations of ctool must change, because they hold the credentials and connections that this section replaces. They create the instances with the shared `amazonKey` key pair, copy the shared private key to every node, connect over SSH without host key verification and declare the unused `gh_token`. They also install Go with `curl | bash` and take the latest provider versions at each run.

- Keep the static AWS credentials in both ctool jobs, because GitHub OIDC authentication needs an AWS administrator. Give them only to the step that configures AWS credentials
- Make no change that needs an AWS administrator, such as a new IAM role, a new IAM permission or a new AWS key pair. Keep the removal of test infrastructure working after failures
- Remove the unused `TF_VAR_gh_token` and corresponding `gh_token` declarations from both Terraform configurations
- Generate an SSH client key and an SSH host key in each job, and install them on every node through cloud-init instead of the shared `amazonKey` key pair. Verify the host key in the Terraform connections and in all runner `ssh` commands
- Generate the monitoring password in each job and mask it, instead of the hardcoded password
- Keep the Terraform plan and state on the runner, apply the saved plan, mark the key variables as sensitive, mask the private keys in the logs and upload no artifacts. Delete the plan, the state and the keys in an always-run step after destroy
- Install an exact Go version on the ctool node from the official Go archive, instead of `curl | bash`

### Secure dependencies and workflow changes

- Reference external actions by exact version tags and the ci-action reusable workflows and actions by `main`. Reference local actions and reusable workflows with `$/`
- Replace `curl | bash` in the milestone workflows with the bundled scripts of ci-action
- Use exact versions of the Terraform CLI, the Terraform providers, actionlint, zizmor, the service images and the Go of the ctool node. Let Dependabot propose weekly updates of actions and Terraform providers after a 7-day cooldown
- Restrict release branch writes to authorized automation. Apply environment approval rules where supported
- Run actionlint and zizmor on every pull request and push to `main` in `check-workflows.yml`, and fix the current findings instead of suppressing them. After the merge, require its checks on `main`

### Re-enable cherry-picking safely

1. Confirm that AIR-5590 records successful private validation of the shared ci-action changes
2. Complete the credential review and any required rotation
3. Re-enable `cp.yml` only after both conditions are met

## Acceptance criteria

- Checkout leaves no credentials in Git configuration. Pull request tests cannot access repository-write, release or cloud credentials
- Only authorized team members can initiate cherry-picks. Rejected requests leave release branches unchanged
- CI, storage tests, milestone updates and failure reporting continue to work
- ctool deployment, upgrade and cleanup use SSH credentials of each run and verified SSH hosts, and only the step that configures AWS credentials receives the static AWS keys. Cleanup also works after a failed run
- Every pull request and push to `main` runs actionlint and zizmor, and a finding fails the check
