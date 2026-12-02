# voedger: fix TestDescendingSyncedRecordIDsDoNotBreakSequences

- URL: https://untill.atlassian.net/jira/browse/AIR-5405
- ID: AIR-5405
- State: In Progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Parent: [AIR-4959](https://untill.atlassian.net/browse/AIR-4959)

## Description

https://github.com/voedger/voedger/actions/runs/46768770127/job/143076523688 

```
--- FAIL: TestDescendingSyncedRecordIDsDoNotBreakSequences (20.32s)
      --- FAIL: TestDescendingSyncedRecordIDsDoNotBreakSequences/projector_checkpoint (3.78s)
          impl_recovery_test.go:489: 
              	Error Trace:	/home/runner/work/voedger/voedger/pkg/sys/it/impl_recovery_test.go:489
              	Error:      	Not equal: 
              	            	expected: 0x7
              	            	actual  : 0x9
              	Test:       	TestDescendingSyncedRecordIDsDoNotBreakSequences/projector_checkpoint
          panic.go:694: goroutines num before cleanup: 1133
      --- FAIL: TestDescendingSyncedRecordIDsDoNotBreakSequences/full_WLog_scan (3.56s)
          impl_recovery_test.go:489: 
              	Error Trace:	/home/runner/work/voedger/voedger/pkg/sys/it/impl_recovery_test.go:489
              	Error:      	Not equal: 
              	            	expected: 0x7
              	            	actual  : 0x9
              	Test:       	TestDescendingSyncedRecordIDsDoNotBreakSequences/full_WLog_scan
          panic.go:694: goroutines num before cleanup: 1128
```
