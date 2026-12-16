---
change_id: 2612160849-recovery-command-503
type: fix
issue_url: https://untill.atlassian.net/jira/browse/AIR-5529
domains: [prod]
scope: [apps]
---

# Change request: Command responses after initial recovery

Refs:

- [AIR-5529: fix TestRecoveryFromCheckpoints](./issue-AIR-5529.md)

## Why

Initial recovery rebuilds persistent checkpoints. Once the server is ready, the first commands trigger partition and workspace recovery. Clients rely on `503 Service Unavailable` to know when to retry.

## What

Symptom: In CI, `TestRecoveryFromCheckpoints` received `200 OK` instead of `503 Service Unavailable` on one of the first two commands after restart.

```text
The test creates a workspace and inserts a record
      |
      v
RestartVVM runs before workspace projector positions are saved  <-- fault: missing wait
      |
      v
Initial recovery rebuilds the deleted partition and workspace checkpoints
      |
      v
sys.InitializeWorkspace replays the descriptor and sends c.sys.CUD
to update InitStartedAtMs, triggering recovery of partition 1
      |
      v
The first test command triggers workspace recovery and receives HTTP 503
      |
      v
The second test command arrives after recovery and receives HTTP 200
```

Corrected behavior: After initial recovery, the first two commands sent in sequence to the same workspace in partition 1 without retries each return `503 Service Unavailable`, and the third command, retried on 503, returns `200 OK` once both recoveries complete.

## How

Decisions:

- Reuse the recovery suite's existing wait for persisted workspace creation and initialization projector offsets before restarting the VVM
- Check every partition of the test application because a creation event in one partition can trigger a command in another
- Verify the fix with repeated runs of the existing scenario, keeping checkpoint deletion, retry policies and HTTP assertions unchanged

Assumptions:

- None

Out of scope:

- Changes to production recovery, projector replay or VIT restart behavior

References:

- [Reproduction and request sequence](./fault.md)
- [Projector offset checks in neighboring recovery scenarios](../../../../../pkg/sys/it/impl_recovery_test.go)
- [Commands issued by workspace projectors](../../../../../pkg/sys/workspace/impl.go)

## Construction

- [x] update: [sys/it/impl_recovery_test.go](../../../../../pkg/sys/it/impl_recovery_test.go)
  - In `TestRecoveryFromCheckpoints`, update the setup for the [first two command requests after initial recovery](../../../../specs/prod/apps/recovery.feature#L225) scenario
  - After the setup insert and before `RestartVVM`, obtain the application structures for `test1/app1` and call `waitForActualizerFlush` for partitions 0 through 2 as in the neighboring query scenario
  - Run `go test ./pkg/sys/it -run '^TestRecoveryFromCheckpoints$/^recovery:_scn:_At_least_the_first_two_command_requests' -count=10 -v` and confirm that the selected subtest passes all ten times
