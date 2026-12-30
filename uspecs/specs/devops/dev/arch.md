# Context architecture: devops/dev

Development workflow automation for CI validation and Repository Rules. This overview covers the retained validation entry points, the ctool integration test, the issue-triggered automation and contributor guidance.

## External actors

Roles:

- `@NonWriter`
  - Opens and updates Pull Requests with below-Write repository permission
- `@Writer`
  - Reviews Pull Requests and decides whether changes can be merged

Systems:

- `*GitHub`
  - Hosts the repository, Pull Requests, workflow events, execution results, and Repository Secrets
- `*AWS`
  - Account in which `[ctool integration test]` creates and destroys the instances, network and DNS records of each run in `us-east-2`

## Components

### Layers

```text
Contributor guidance
    [Repository rules]

Validation entry points
    [Pull request validation]
    [Main branch validation]
    [Daily validation]
    [Storage validation]
    [Workflow checks]
    [ctool integration test]

Test execution
    [Shared CI workflows]
    [Storage test workflows]

Issue automation
    [Milestone updates]
    [Cherry-pick requests]
```

### Contributor guidance

- `[Repository rules]`
  - Versioned guidance for contributors and development tools, retained independently of automated Pull Request reviews
  - impl: [AGENTS.md](../../../../AGENTS.md)
  - impl: [.augment/rules/ar-common-develop.md](../../../../.augment/rules/ar-common-develop.md)
  - impl: [.augment/rules/ar-golang.md](../../../../.augment/rules/ar-golang.md)
  - impl: [.augment/rules/ar-markdown.md](../../../../.augment/rules/ar-markdown.md)

### Validation entry points

- `[Pull request validation]`
  - Uses short tests with the race detector disabled and TinyGo installation enabled; changes confined to `pkg/istorage/**` do not trigger this workflow
  - impl: [.github/workflows/ci_pr.yml](../../../../.github/workflows/ci_pr.yml)
- `[Main branch validation]`
  - Uses the same test options for pushes to `main`, excluding changes confined to `pkg/istorage/**`; successful validation precedes the delivery workflow
  - impl: [.github/workflows/ci.yml](../../../../.github/workflows/ci.yml)
- `[Daily validation]`
  - Requests full tests with the race detector and TinyGo installation enabled; failures trigger issue creation with the workflow run URL
  - impl: [.github/workflows/ci-full.yml](../../../../.github/workflows/ci-full.yml)
- `[Storage validation]`
  - Handles Pull Request and push events affecting storage or elections paths and selects backend test workflows using changed-file outputs and job conditions
  - impl: [.github/workflows/ci-pkg-storage.yml](../../../../.github/workflows/ci-pkg-storage.yml)
- `[Workflow checks]`
  - Calls the ci-action reusable workflow `check_workflows.yml` at `main` for every Pull Request and push to `main`, without path filters, so that it can be a required check
  - The ci-action workflow runs actionlint, with ShellCheck on the `run` scripts, and zizmor on all workflows and composite actions of voedger, with the voedger configuration in `.github/actionlint.yaml` and `.github/zizmor.yml`; a finding fails the job
  - The check steps, the runner and the tool versions come from ci-action
  - impl: [.github/workflows/check-workflows.yml](../../../../.github/workflows/check-workflows.yml)
  - impl: [.github/actionlint.yaml](../../../../.github/actionlint.yaml)
  - impl: [.github/zizmor.yml](../../../../.github/zizmor.yml)
- `[ctool integration test]`
  - Started manually with a cluster type; the `deploy` job creates a cluster with the current ctool, and the `upgrade` job creates one with an earlier ctool commit and upgrades it; each job creates its infrastructure with Terraform, runs the cluster tests over SSH and destroys the infrastructure, also after a failure
  - impl: [.github/workflows/ctool-integration-test.yml](../../../../.github/workflows/ctool-integration-test.yml)
  - impl: [.github/actions/infrastructure-create-action/action.yml](../../../../.github/actions/infrastructure-create-action/action.yml)
  - impl: [cmd/ctool/scripts/terraform/cluster.tf](../../../../cmd/ctool/scripts/terraform/cluster.tf)
  - impl: [cmd/ctool/scripts/drafts/ce/terraform/voedger_ce.tf](../../../../cmd/ctool/scripts/drafts/ce/terraform/voedger_ce.tf)

### Test execution

- `[Shared CI workflows]`
  - Reusable workflows referenced from `untillpro/ci-action` at `main`; local callers supply test options and credentials
  - impl: [.github/workflows/ci_pr.yml](../../../../.github/workflows/ci_pr.yml)
  - impl: [.github/workflows/ci.yml](../../../../.github/workflows/ci.yml)
  - impl: [.github/workflows/ci-full.yml](../../../../.github/workflows/ci-full.yml)
- `[Storage test workflows]`
  - Run backend and storage tests with the race detector against ScyllaDB or DynamoDB Local services; push-triggered failures invoke issue creation
  - impl: [.github/workflows/ci_cas.yml](../../../../.github/workflows/ci_cas.yml)
  - impl: [.github/workflows/ci_amazon.yml](../../../../.github/workflows/ci_amazon.yml)

### Issue automation

- `[Milestone updates]`
  - Links a closed issue to the only open milestone, or reopens the issue when there is not exactly one, and unlinks a reopened issue from its milestone, with the scripts of the ci-action `bundled-scripts` action at `main`
  - impl: [.github/workflows/linkIssue.yml](../../../../.github/workflows/linkIssue.yml)
  - impl: [.github/workflows/unlinkIssue.yml](../../../../.github/workflows/unlinkIssue.yml)
- `[Cherry-pick requests]`
  - Passes an issue whose title starts with `cprc` or `cprelease` to the ci-action cherry-pick reusable workflow at `main`, which checks that the author is in the `DevOps_cp` team and runs its jobs in the `release-automation` environment
  - impl: [.github/workflows/cp.yml](../../../../.github/workflows/cp.yml)

## Scenarios

### Validating pull requests

```text
@NonWriter or @Writer opens or updates a Pull Request
  -> *GitHub: pull_request event
      -> [Pull request validation]: when its path filter matches
          -> [Shared CI workflows]: short tests
      -> [Storage validation]: when its path filter matches
          -> [Storage test workflows]: selected backend jobs
      -> [Workflow checks]: always
```

### Validating main branch changes

```text
*GitHub: push to main
  -> [Main branch validation]: when its path filter matches
      -> [Shared CI workflows]: short tests
  -> [Storage validation]: when its path filter matches
      -> [Storage test workflows]: selected backend jobs
  -> [Workflow checks]: always
```

### Running full validation

```text
*GitHub: daily schedule at 05:00 UTC or workflow_dispatch
  -> [Daily validation]
      -> [Shared CI workflows]: full tests with race detection
```

### Running the ctool integration test

```text
@Writer starts the workflow with cluster type n1 or n5
  -> *GitHub: workflow_dispatch event
      -> [ctool integration test]: deploy job, then upgrade job; both jobs run these steps
          - generates an Ed25519 client key and an Ed25519 host key of the run in runner temporary storage
          - writes a known hosts file of the run that accepts only the host key, for all hosts
          - the AWS credentials step exports the credentials of the static AWS keys to the job
          -> *AWS: Terraform applies the saved plan
              - cloud-init on every node authorizes the client key and replaces the host keys of the AMI with the host key of the run
              - Terraform provisioners verify the host key, copy the client key to the nodes for ctool and build ctool
          - initializes the cluster and runs the cluster tests over SSH with the client key and the known hosts file
          - upgrade job only: upgrades the cluster to the current ctool before the cluster tests
          -> *AWS: Terraform destroy; always
          - deletes the plan, the state, .terraform and the keys of the run; always
```

### Handling issue events

```text
@NonWriter or @Writer opens, closes or reopens an issue
  -> *GitHub: issues event
      -> [Milestone updates]: closed or reopened
      -> [Cherry-pick requests]: opened, with a cprc or cprelease title
```

## Cross-cutting concerns

### Permissions

- Every workflow of a Component in `Validation entry points`, `Test execution` and `Issue automation` declares `permissions` at the top level, so that the read-only default workflow permissions of the repository are only a second barrier
- No job requests write permissions for `GITHUB_TOKEN`; every write uses a Repository Secret from the table below
- Every job has `contents: read`, except for these differences:
  - `[Pull request validation]` and `[Storage validation]` also declare `pull-requests: read`
  - `[Workflow checks]` declares `permissions: {}` at the top level and gives `contents: read` to the job that calls the ci-action workflow, not to each check job
  - `[Milestone updates]` declares `permissions: {}`
- Every Component receives only the Repository Secrets in this table, and passes each one only to the step or reusable workflow that needs it

| Component                   | Repository Secrets                                                                                                              |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `[Pull request validation]` | None; passes `GITHUB_TOKEN` to `[Shared CI workflows]`                                                                          |
| `[Main branch validation]`  | `REPOREADING_TOKEN` for `[Shared CI workflows]`                                                                                 |
| `[Daily validation]`        | `REPOREADING_TOKEN` for `[Shared CI workflows]`, and `PERSONAL_TOKEN` for the failure issue                                     |
| `[Storage validation]`      | `REPOREADING_TOKEN` for pushes and `GITHUB_TOKEN` for Pull Requests, which `[Storage test workflows]` use for the failure issue |
| `[ctool integration test]`  | `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, only for the AWS credentials step                                              |
| `[Milestone updates]`       | `REPOREADING_TOKEN` to link, and `PERSONAL_TOKEN` to unlink                                                                     |
| `[Cherry-pick requests]`    | `REPOREADING_TOKEN` as `git_token`                                                                                              |

### Dependency references

- Every external action is referenced by an exact version tag, and every ci-action reusable workflow or action by `main`; `[Workflow checks]` accepts these references with the `ref-pin` policy of zizmor
- Every local action and reusable workflow is referenced with `$/`, so that it comes from the commit of the calling workflow
- Every downloaded tool, service image and Terraform provider has an exact version
- Dependabot ([.github/dependabot.yml](../../../../.github/dependabot.yml)) opens weekly grouped updates for the actions of all workflows and composite actions and for the Terraform providers of `[ctool integration test]`, after a 7-day cooldown; it does not change the `main` references
- The Terraform CLI and Go versions are updated by hand, and ci-action updates the actionlint and zizmor versions of `[Workflow checks]`

### Repository scope

- `[Pull request validation]`, `[Main branch validation]`, and `[Daily validation]` invoke `[Shared CI workflows]` only in `voedger/voedger`
