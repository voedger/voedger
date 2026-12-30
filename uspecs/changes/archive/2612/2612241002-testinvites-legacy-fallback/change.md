---
change_id: 2612240926-testinvites-legacy-fallback
type: fix
issue_url: https://untill.atlassian.net/jira/browse/AIR-5577
domains: [prod]
scope: [auth]
---

# Change request: Stale Subject read in the invitation legacy fallback test

Refs:

- [AIR-5577: voedger: fix TestInvites](./issue-AIR-5577.md)

## Why

The scheduled daily test suite on `main` failed at commit `0c23ebc74` in `TestInvites`, in the legacy controller fallback case where `InviteEmail` references the pending invitation, while the same test passes in other runs. A test that fails at random hides real regressions in the daily runs, so the test must check the membership only after the join is visible.

## What

Symptom: After the replacement invitation reaches the `Joined` state, the test reads the Subject `Roles` as `app1pkg.LimitedAccessRole` instead of `app1pkg.SpecialAPITokenRole`.

```text
the test sets Subject.InviteEmail to the alias of the pending replacement invitation
      |
      v
c.sys.InitiateJoinWorkspace for the replacement invitation
      |
      v
ap.sys.ApplyInviteEvents: resolveControllingInvite falls back to the canonical login,
one CUD sets the invitation to Joined and Subject.Roles to the new roles
      |
      v
WaitForInviteState (pkg/sys/it/test_utils.go) reads sys.Invite through /docs
and returns when it sees Joined
      |
      v
requireInvitesFeatureMembership             <-- fault: returns the first Subject that
(pkg/sys/it/impl_invites_feature_test.go)       q.sys.Collection shows, and the collection
                                                can still show the Subject before the CUD
      |
      v
Subject.InviteEmail already equals the alias, so the InviteEmail assertion passes
and the Roles assertion at line 473 fails   (symptom)
```

Corrected behavior: The test checks the Subject only after the collection shows the roles and the `InviteEmail` that the join of the replacement invitation sets.

## How

Decisions:

- Fix the wait in the test and keep the platform unchanged: the command processor writes the records of an event before its sync projectors update the collection view, so a read through `/docs` can see `Joined` while `q.sys.Collection` still shows the previous Subject state, and a later read shows the new state
- Make the membership check of the invitation feature tests poll `q.sys.Collection` until the Subject shows the expected state (the active flag, and the roles and `InviteEmail` that the scenario expects) within the shared test deadline, and then report the last Subject state it read; this extends the existing wait for a Subject that does not exist yet
- Use this wait for every membership check after a join, cancel, or leave, not only for the failing legacy fallback case, because all of them wait for the invitation state through `/docs` and then read the Subject through `q.sys.Collection`
- Keep the shared invitation state wait unchanged: tests in other files use it, and the race is between the two read paths, not in that wait
- Verify with repeated runs of `TestInvites` before and after the change, and add no hook to production code to make the window wider

Assumptions:

- The daily failure comes from this read window: the run passed the wait for `Joined`, so the join CUD was applied, and the CUD that sets `Joined` also sets the new `Roles`
- When the collection shows the Subject state that a CUD sets, it also shows the invitation states that the same CUD sets, because the collection projector writes the view entries of one event in one storage batch, so the invitation reads after the wait need no wait of their own

Out of scope:

- Consistency between reads through `/docs` and reads through `q.sys.Collection` in the platform
- Checks that a Subject stays unchanged after a rejected or skipped join: a poll for the unchanged state passes at once and cannot detect a later change

References:

- [records written before sync projectors in the command processor](../../../../../pkg/processors/command/provide.go)
- [collection view updated by a sync projector](../../../../../pkg/sys/sys.vsql)
- [invitation state wait that reads through /docs](../../../../../pkg/sys/it/test_utils.go)
- [membership checks of the invitation feature tests](../../../../../pkg/sys/it/impl_invites_feature_test.go)
- [poll-until-expected wait for a Login Alias](../../../../../pkg/sys/it/authn_test_helpers_test.go)
- [view entries of one projector run written in one batch](../../../../../pkg/sys/storages/impl_view_records_storage.go)
- [join CUD that sets the invitation state and the Subject roles together](../../../../../pkg/sys/invite/impl_applyinviteevents.go)

## Construction

- [x] update: [sys/it/impl_invites_feature_test.go](../../../../../pkg/sys/it/impl_invites_feature_test.go)
  - update: `requireInvitesFeatureMembership` to take the expected membership (the active flag, and optionally the roles and `InviteEmail`) and to poll `q.sys.Collection` until the only Subject of the login shows it or `it.TestDeadline()` passes
  - keep: in the helper, the assertions of one Subject and of the active flag, and return the last Subject read, so that the roles and `InviteEmail` steps keep their own assertions and report the difference when the wait ends without a match
  - update: the helper comment to explain that the invitation can reach `Joined` through `/docs` before the collection shows the Subject that the same CUD creates or changes
  - update: each membership check to pass the roles and `InviteEmail` that its scenario asserts
  - keep: step comments, Examples row comments, and scenario assertions unchanged, so that `TestInvitesConformance` still passes
  - verify: run `TestInvites` repeatedly with `-count` before and after the change, and run `TestInvitesConformance`
