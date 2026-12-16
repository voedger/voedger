# fix TestRecoveryFromCheckpoints

- URL: https://untill.atlassian.net/jira/browse/AIR-5529
- ID: AIR-5529
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Linked issues: [AIR-1640](https://untill.atlassian.net/browse/AIR-1640) (parent)

## Description

https://github.com/voedger/voedger/actions/runs/49687228475/job/153051729143 

```
  --- FAIL: TestRecoveryFromCheckpoints (130.90s)
      --- FAIL: TestRecoveryFromCheckpoints/recovery:_scn:_At_least_the_first_two_command_requests_to_a_partition_and_workspace_return_503_after_initial_recovery (4.43s)
          impl_recovery_test.go:633: 
              	Error Trace:	/home/runner/work/voedger/voedger/pkg/vit/impl.go:545
              	            				/home/runner/work/voedger/voedger/pkg/vit/impl.go:653
              	            				/home/runner/work/voedger/voedger/pkg/vit/impl.go:471
              	            				/home/runner/work/voedger/voedger/pkg/sys/it/impl_recovery_test.go:633
              	Error:      	Received unexpected error:
              	            	status 200, expected [503]
```
