# fix TestInvites

- URL: https://untill.atlassian.net/jira/browse/AIR-5496
- ID: AIR-5496
- State: In Progress⚒️
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov

## Description

https://github.com/voedger/voedger/actions/runs/49154466052/job/151208706162

```
  --- FAIL: TestInvites (8.99s)
      --- FAIL: TestInvites/invites:_scn:_User_accepts_an_invitation_addressed_to_an_authenticated_identifier:_canonical_login (0.29s)
          impl_invites_feature_test.go:181:
              	Error Trace:	/home/runner/work/voedger/voedger/pkg/sys/it/impl_invites_feature_test.go:950
              	            				/home/runner/work/voedger/voedger/pkg/sys/it/impl_invites_feature_test.go:181
              	Error:      	"[]" should have 1 item(s), but has 0
              	Test:       	TestInvites/invites:_scn:_User_accepts_an_invitation_addressed_to_an_authenticated_identifier:_canonical_login
```
