# voedger: fix TestInvites

- URL: https://untill.atlassian.net/jira/browse/AIR-5577
- ID: AIR-5577
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Linked issues: [AIR-1640](https://untill.atlassian.net/browse/AIR-1640) (parent)

## Description

https://github.com/voedger/voedger/actions/runs/51326069191/job/158561313849

```text
  --- FAIL: TestInvites (10.76s)
      --- FAIL: TestInvites/legacy_controller_fallback:_InviteEmail_references_the_pending_invitation (0.36s)
          impl_invites_feature_test.go:473: 
              	Error Trace:	/home/runner/work/voedger/voedger/pkg/sys/it/impl_invites_feature_test.go:473
              	Error:      	Not equal: 
              	            	expected: "app1pkg.SpecialAPITokenRole"
              	            	actual  : "app1pkg.LimitedAccessRole"
              	            	
              	            	Diff:
              	            	--- Expected
              	            	+++ Actual
              	            	@@ -1 +1 @@
              	            	-app1pkg.SpecialAPITokenRole
              	            	+app1pkg.LimitedAccessRole
              	Test:       	TestInvites/legacy_controller_fallback:_InviteEmail_references_the_pending_invitation
```
