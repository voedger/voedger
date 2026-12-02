---
change_id: 2612020747-descending-id-recovery-test
type: test
issue_url: https://untill.atlassian.net/jira/browse/AIR-5405
domains: [prod]
scope: [apps]
---

# Change request: Workspace recovery coverage for descending record IDs

Refs:

- [AIR-5405: voedger: fix TestDescendingSyncedRecordIDsDoNotBreakSequences](./issue-AIR-5405.md)

## Why

In CI, the first insert after restart returned WLog offset 9 where the integration test expected 7, both with a projector checkpoint and with a full WLog scan. The offset assertion stopped both cases before they could verify the allocated record ID or the contents of the original record.

## What

- In each recovery mode, the integration test verifies that the first insert after restart receives the offset immediately following the preceding event in that workspace’s WLog
- After a caller supplies ID 200002, the allocator issues 200003, and the caller supplies the lower ID 200001, the first insert after restart receives ID 200004 and record 200002 retains its original field value of 20
- The same checks pass with a projector checkpoint, a rebuilt checkpoint, a full WLog scan, and a checkpoint pointing to the lower-ID `c.sys.Init` event

## How

Decisions:

- Reuse the recovery test suite’s existing wait before restarting the VVM in each mode. It checks that the workspace creation and initialization projectors have persisted their positions through the events that triggered them. In the failing CI run, initialization replayed after restart and issued two workspace descriptor updates, advancing the WLog by two
- Keep the final caller-supplied insert as the reference for the next WLog offset. Making projector progress durable before restart preserves the exact sequence check across the restart

Assumptions:

- None

References:

- [Projector progress checks used by neighboring recovery tests](../../../../../pkg/sys/it/impl_recovery_test.go)
- [Workspace descriptor updates at the start and end of initialization](../../../../../pkg/sys/workspace/impl.go)
- [How asynchronous projectors resume from a stored position](../../../../../pkg/processors/actualizers/async.go)
- [Workspace initialization replay in the failing CI job](https://github.com/voedger/voedger/actions/runs/46768770127/job/143076523688)

## Construction

- [x] Update [sys/it/impl_recovery_test.go](../../../../../pkg/sys/it/impl_recovery_test.go)
  - In `TestDescendingSyncedRecordIDsDoNotBreakSequences`, call `waitForActualizerFlush(t, appStructs, partitionID)` after checking the pre-restart record ID history and before `RestartVVM`, in the setup shared by all four checkpoint modes
  - Keep the offset from the final `c.sys.Init` response as the baseline. Verify that the post-restart insert gets exactly the next WLog offset and record ID 200004, and that record 200002 still has `FldRoot` equal to 20
  - Run `go test ./pkg/sys/it -run '^TestDescendingSyncedRecordIDsDoNotBreakSequences$' -count=10` to exercise all four modes repeatedly
