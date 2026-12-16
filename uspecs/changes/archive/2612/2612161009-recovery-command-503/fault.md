# Recovery test failure

The focused `TestRecoveryFromCheckpoints` scenario failed once in 10 runs before the fix. The failing run reproduced `status 200, expected [503]` at `pkg/sys/it/impl_recovery_test.go:633`.

## Evidence

1. The test restarted the VVM after creating the workspace without waiting for the workspace projectors to persist their positions
2. After restart, `initializeWorkspaceProjector` in `pkg/sys/workspace/impl.go` replayed the new workspace descriptor and sent `c.sys.CUD` to update `InitStartedAtMs`
3. Request `12161155-368` carried that descriptor update and started recovery of partition 1 for workspace `140737488486400`
4. The test's first insert, request `12161155-370`, started workspace recovery and received 503. Recovery completed before the second insert, which received 200

## Scope

The test needs to be the first caller after restart. `waitForActualizerFlush` already waits for the persisted positions of `sys.InvokeCreateWorkspace` and `sys.InitializeWorkspace`. The two projectors can issue commands to the same workspace from different partitions. Their positions are independent of the recovery checkpoints that this scenario deletes.
