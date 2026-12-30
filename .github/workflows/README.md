# Voedger GitHub Workflows

## Workflows Overview

| Workflow                     | Trigger                                     | Purpose                                    |
| ---------------------------- | ------------------------------------------- | ------------------------------------------ |
| `ci.yml`                     | Push to main (excl. pkg/istorage)           | Run CI tests                               |
| `ci_pr.yml`                  | PR (excl. pkg/istorage)                     | Run CI tests                               |
| `ci-full.yml`                | Daily 5 AM UTC / manual                     | Full test suite with race detector         |
| `ci-pkg-storage.yml`         | Push/PR to pkg/istorage paths               | Run storage backend tests                  |
| `ci_cas.yml`                 | Called by ci-pkg-storage                    | Cassandra/ScyllaDB tests                   |
| `ci_amazon.yml`              | Called by ci-pkg-storage                    | Amazon DynamoDB tests                      |
| `check-workflows.yml`        | Every PR and push to main                   | Check workflows with actionlint and zizmor |
| `cp.yml`                     | Issue opened with a cprc or cprelease title | Cherry pick commits                        |
| `linkIssue.yml`              | Issue closed                                | Link issue to milestone                    |
| `unlinkIssue.yml`            | Issue reopened                              | Unlink issue from milestone                |
| `ctool-integration-test.yml` | Manual                                      | Integration tests for ctool                |

---

## CI-Action Workflows Used

Voedger calls these reusable workflows from [untillpro/ci-action](https://github.com/untillpro/ci-action):

### ci.yml

Main CI workflow for Go projects.

```yaml
uses: untillpro/ci-action/.github/workflows/ci.yml@main
with:
  short_test: "true" # Run short tests only
  go_race: "false" # Enable race detector
  install_tinygo: "true" # Install TinyGo
secrets:
  reporeading_token: ${{ secrets.REPOREADING_TOKEN }}
```

**What it does:**

1. Detects Go language
2. Checks hidden folders
3. Checks bash script headers
4. Checks copyright notices
5. Validates go.mod (no local replaces)
6. Runs tests
7. Runs linters (golangci-lint)
8. Runs vulnerability check (govulncheck)

### ci_pr.yml

PR-specific CI workflow with additional checks.

```yaml
uses: untillpro/ci-action/.github/workflows/ci_pr.yml@main
with:
  short_test: "true"
  running_workflow: "CI pkg-cmd PR" # Cancel duplicates
  go_race: "false"
  install_tinygo: "true"
secrets:
  reporeading_token: ${{ secrets.GITHUB_TOKEN }}
```

**Additional checks:**

- Cancel duplicate running workflows
- Check PR file size limits

### create_issue.yml

Create issues on test failure.

```yaml
uses: untillpro/ci-action/.github/workflows/create_issue.yml@main
with:
  repo: "voedger/voedger"
  assignee: "host6"
  name: "Daily Test failed on"
  body: ${{ needs.notify_failure.outputs.failure_url }}
  label: "prty/blocker"
secrets:
  personaltoken: ${{ secrets.PERSONAL_TOKEN }}
```

### checkout-and-setup-go (Composite Action)

Used by storage tests.

```yaml
uses: untillpro/ci-action/checkout-and-setup-go@main
```

Auto-detects Go version from go.work/go.mod.

---

## CI-Action Scripts Used

The milestone workflows take their scripts from the `untillpro/ci-action/bundled-scripts@main` action, which exports the folder of the scripts as `CI_ACTION_SCRIPTS`:

| Script               | Used By         | Purpose                     |
| -------------------- | --------------- | --------------------------- |
| `linkmilestone.sh`   | linkIssue.yml   | Link issue to milestone     |
| `unlinkmilestone.sh` | unlinkIssue.yml | Remove milestone from issue |

The cherry-pick scripts `add-issue-commit.sh`, `cp.sh` and `close-issue.sh` run inside the ci-action `cp.yml`, which takes them from the same bundled scripts.

---

## Workflow Details

### Push to main (ci.yml)

1. Calls `untillpro/ci-action/.github/workflows/ci.yml@main`
   - short_test: true, go_race: false, install_tinygo: true

### PR (ci_pr.yml)

1. Calls `untillpro/ci-action/.github/workflows/ci_pr.yml@main`

### Daily Tests (ci-full.yml)

1. Calls `untillpro/ci-action/.github/workflows/ci.yml@main`
   - go_race: true, short_test: false (full tests)
2. On failure: Creates issue via `create_issue.yml`

### Storage Tests (ci-pkg-storage.yml)

1. Determines which files changed (CAS, Amazon, TTL, Elections)
2. Triggers `ci_cas.yml` or `ci_amazon.yml` based on changes

---

## Cassandra Tests (ci_cas.yml)

- Triggered by: `ci-pkg-storage.yml` when Cassandra/TTL Storage/Elections files change
- Service: ScyllaDB (Cassandra-compatible) on port 9042
- Runs tests in `pkg/istorage/cas` and `pkg/vvm/storage`
- On failure: Creates issue via `create_issue.yml`

## Amazon DynamoDB Tests (ci_amazon.yml)

- Triggered by: `ci-pkg-storage.yml` when Amazon/TTL Storage/Elections files change
- Service: Amazon DynamoDB Local on port 8000
- Runs tests in `pkg/istorage/amazondb` and `pkg/vvm/storage`
- On failure: Creates issue via `create_issue.yml`

## Issue Milestone Workflows

### linkIssue.yml (Issue closed)

Links closed issue to milestone using `linkmilestone.sh`.

### unlinkIssue.yml (Issue reopened)

Unlinks issue from milestone using `unlinkmilestone.sh`.

## Workflow checks

`check-workflows.yml`:

- Triggered by: every pull request and push to `main`, without path filters
- Calls the ci-action reusable workflow [check_workflows.yml](https://github.com/untillpro/ci-action/blob/main/.github/workflows/check_workflows.yml) at `main`, which runs actionlint, with ShellCheck on the `run` scripts, and zizmor on all workflows and composite actions of voedger
- The check steps, the runner and the tool versions come from ci-action
- Configuration, kept in voedger: [actionlint.yaml](../actionlint.yaml) and [zizmor.yml](../zizmor.yml)
- A finding fails the check
- Check names for a required check: `Workflows / actionlint` and `Workflows / zizmor`

## ctool integration test

`ctool-integration-test.yml`:

- Triggered by: manual start with the cluster type `n1` (CE) or `n5` (SE)
- `deploy` job: creates a cluster with the current ctool and runs the cluster tests
- `upgrade` job: after `deploy`, creates a cluster with an earlier ctool commit, upgrades it to the current ctool and runs the cluster tests
- Main steps of each job:
  1. Generate an SSH client key and an SSH host key of the run
  2. Create the infrastructure in AWS with Terraform, through [infrastructure-create-action](../actions/infrastructure-create-action/action.yml); cloud-init installs both keys on every node
  3. Initialize the cluster and run the tests over SSH, with host key verification
  4. Destroy the infrastructure, and delete the Terraform files and the keys, also after a failure

## Credentials and dependencies

- Permissions and the Repository Secrets of each workflow: [Permissions](../../uspecs/specs/devops/dev/arch.md#permissions)
- Action references, tool versions and Dependabot updates: [Dependency references](../../uspecs/specs/devops/dev/arch.md#dependency-references)

---

# Workflow Diagrams

## 1. Overall Workflow Execution and Data Flow

Shows all GitHub events and how they trigger different workflows with color-coded categories.

```mermaid
graph TD
    subgraph "GitHub Events"
        E1["📌 Push to main<br/>pkg-cmd changes"]
        E2["🔀 PR to pkg-cmd<br/>excluding pkg/istorage"]
        E4["⏰ Daily Schedule<br/>5 AM UTC"]
        E5["📋 Issue opened<br/>cprc/cprelease"]
        E6["🔀 PR to pkg/istorage<br/>storage paths"]
        E7["✅ Issue closed"]
        E8["🔄 Issue reopened"]
        E9["▶️ Manual trigger<br/>ctool-integration-test"]
        E10["🔍 PR or push to main<br/>all paths"]
    end

    subgraph "Voedger Workflows"
        W1["ci.yml"]
        W2["ci_pr.yml"]
        W4["ci-full.yml"]
        W5["cp.yml"]
        W6["ci-pkg-storage.yml"]
        W7["linkIssue.yml"]
        W8["unlinkIssue.yml"]
        W9["ctool-integration-test.yml"]
        W10["check-workflows.yml"]
    end

    subgraph "CI-Action Reusable Workflows"
        CW1["ci.yml"]
        CW2["ci_pr.yml"]
        CW3["cp.yml"]
        CW9["create_issue.yml"]
        CW10["check_workflows.yml"]
    end

    subgraph "Voedger Workflows - Storage Tests"
        ST1["ci_cas.yml"]
        ST2["ci_amazon.yml"]
    end

    subgraph "Data Flow & Outputs"
        D1["✓ Tests Pass"]
        D2["✗ Tests Fail"]
        D3["📊 Coverage Report"]
        D6["📝 Issue Comment"]
        D7["🏷️ Milestone Link"]
    end

    E1 --> W1
    E2 --> W2
    E4 --> W4
    E5 --> W5
    E6 --> W6
    E7 --> W7
    E8 --> W8
    E9 --> W9
    E10 --> W10

    W1 --> CW1
    W2 --> CW2
    W4 --> CW1
    W5 --> CW3
    W6 --> ST1
    W6 --> ST2
    W7 --> D7
    W8 --> D7
    W10 --> CW10

    CW1 --> D1
    CW1 --> D2
    CW1 --> D3
    CW2 --> D1
    CW2 --> D2
    CW3 --> D6
    CW10 --> D1
    CW10 --> D2
    ST1 --> D1
    ST1 --> D2
    ST2 --> D1
    ST2 --> D2

    D2 --> CW9

    style E1 fill:#e1f5ff
    style E2 fill:#e1f5ff
    style E4 fill:#fff3e0
    style E5 fill:#f3e5f5
    style E6 fill:#e8f5e9
    style E7 fill:#fce4ec
    style E8 fill:#fce4ec
    style E9 fill:#f1f8e9
    style E10 fill:#e1f5ff

    style W1 fill:#b3e5fc
    style W2 fill:#b3e5fc
    style W4 fill:#ffe0b2
    style W5 fill:#e1bee7
    style W6 fill:#c8e6c9
    style W7 fill:#f8bbd0
    style W8 fill:#f8bbd0
    style W9 fill:#dcedc8
    style W10 fill:#b3e5fc

    style CW1 fill:#81d4fa
    style CW2 fill:#81d4fa
    style CW3 fill:#ce93d8
    style CW9 fill:#ce93d8
    style CW10 fill:#81d4fa

    style D1 fill:#4caf50
    style D2 fill:#f44336
    style D3 fill:#2196f3
    style D6 fill:#00bcd4
    style D7 fill:#673ab7
```

---

## 2. PR to pkg-cmd: Execution and Data Flow

Detailed step-by-step flow showing PR validation and testing.

```mermaid
sequenceDiagram
    participant GitHub as GitHub Event
    participant WF as ci_pr.yml
    participant CI as ci_pr.yml
    participant Tests as Test Execution

    GitHub->>WF: PR opened (pkg-cmd changes)
    activate WF

    WF->>CI: Call ci_pr.yml<br/>short_test: true
    activate CI

    CI->>Tests: Checkout code
    CI->>Tests: Set up Go 1.24
    CI->>Tests: Install TinyGo
    CI->>Tests: Cache Go modules
    CI->>Tests: Run tests<br/>go test ./...
    activate Tests
    Tests-->>CI: ✓ Tests Pass
    deactivate Tests

    CI->>Tests: Check copyright
    CI->>Tests: Run linters

    CI-->>WF: ✓ CI Success
    deactivate CI

    WF-->>GitHub: ✓ Workflow Success
    deactivate WF
```

---

## 3. PR to pkg/istorage: Storage Tests Execution Flow

Shows conditional logic for storage backend tests (Cassandra and Amazon DynamoDB).

```mermaid
sequenceDiagram
    participant GitHub as GitHub Event
    participant WF as ci-pkg-storage.yml
    participant Detect as Determine Changes
    participant CAS as ci_cas.yml
    participant Amazon as ci_amazon.yml
    participant Tests as Test Results

    GitHub->>WF: PR to pkg/istorage
    activate WF

    WF->>Detect: Analyze changed files
    activate Detect
    Detect->>Detect: Check CAS files
    Detect->>Detect: Check Amazon files
    Detect->>Detect: Check TTL Storage files
    Detect->>Detect: Check Elections files
    Detect-->>WF: Output: cas_changed,<br/>amazon_changed, etc.
    deactivate Detect

    alt CAS or TTL/Elections changed
        WF->>CAS: Trigger Cassandra Tests
        activate CAS
        CAS->>CAS: Start ScyllaDB service
        CAS->>Tests: Run Cassandra tests
        Tests-->>CAS: ✓ Pass or ✗ Fail
        CAS-->>WF: Test Results
        deactivate CAS
    end

    alt Amazon or TTL/Elections changed
        WF->>Amazon: Trigger Amazon Tests
        activate Amazon
        Amazon->>Amazon: Start DynamoDB Local
        Amazon->>Tests: Run Amazon tests
        Tests-->>Amazon: ✓ Pass or ✗ Fail
        Amazon-->>WF: Test Results
        deactivate Amazon
    end

    alt Tests failed
        WF->>WF: Create failure issue
    end

    WF-->>GitHub: ✓ Workflow Complete
    deactivate WF
```

---

## 4. Daily Test Suite: Execution and Data Flow

Shows the daily test suite, vulnerability checks, and failure reporting.

```mermaid
sequenceDiagram
    participant Schedule as GitHub Schedule
    participant WF as ci-full.yml
    participant CI as ci.yml
    participant Issue as create_issue.yml
    participant Tests as Test Results

    Schedule->>WF: Daily 5 AM UTC or Manual
    activate WF

    WF->>CI: Call ci.yml<br/>go_race: true<br/>short_test: false
    activate CI
    CI->>Tests: Run full test suite<br/>go test ./...<br/>with coverage
    Tests-->>CI: ✓ Pass or ✗ Fail
    CI->>Tests: Check copyright
    CI->>Tests: Run linters
    CI-->>WF: Test Results
    deactivate CI

    alt Tests Failed
        WF->>WF: Set failure_url output
        WF->>Issue: Create failure issue
        activate Issue
        Issue->>Issue: Title: "Daily Test failed on"
        Issue->>Issue: Label: prty/blocker
        Issue-->>WF: Issue Created
        deactivate Issue
    end

    WF-->>Schedule: ✓ Daily Suite Complete
    deactivate WF
```
