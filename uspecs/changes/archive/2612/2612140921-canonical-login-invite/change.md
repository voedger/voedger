---
change_id: 2612140837-canonical-login-invite
type: fix
issue_url: https://untill.atlassian.net/jira/browse/AIR-5496
domains: [prod]
scope: [auth]
---

# Change request: Workspace membership after canonical login invitation acceptance

Refs:

- [AIR-5496: fix TestInvites](./issue-AIR-5496.md)

## Why

A User with an active Login Alias can accept a Workspace invitation addressed to their canonical User Login. The invite integration test failed in CI while checking that the resulting membership identifies that login.

## What

Symptom: After the invitation reaches `Joined`, the membership query returns zero `sys.Subject` rows for the canonical User Login.

```text
User submits the verification code for an invitation addressed to their canonical User Login
    |
    v
WaitForInviteState reads the invitation document until it observes Joined
    |
    v
requireInvitesFeatureMembership reads once before ProjectorCollection publishes the Subject  <-- fault
    |
    v
getInvitesFeatureSubjects queries q.sys.Collection for sys.Subject by canonical User Login
    |
    v
requireInvitesFeatureMembership expects one row and receives zero
```

Corrected behavior: After acceptance, the test reliably observes exactly one active Workspace membership for the canonical User Login with the roles granted by the invitation.

## How

Decisions:

- In the shared assertion for an expected membership, retry an empty collection result up to the integration test deadline
- Check cardinality, active status, and scenario-specific membership fields on the first nonempty result so an incorrect membership fails immediately
- Keep absence checks as single reads so the rejection scenarios can detect an unexpected membership

Assumptions:

- None

References:

- [Reproduction with a delayed collection projector](./fault.md)
- [Membership queries and assertions in the invite scenarios](../../../../../pkg/sys/it/impl_invites_feature_test.go)
- [Integration test deadline](../../../../../pkg/vit/utils.go)

## Construction

- [x] Update [impl_invites_feature_test.go](../../../../../pkg/sys/it/impl_invites_feature_test.go)
  - In `requireInvitesFeatureMembership`, compute `it.TestDeadline()` once and call `getInvitesFeatureSubjects` immediately. Retry empty results on the test goroutine at the existing `awaitTime` interval
  - On the first nonempty result, assert exactly one Subject with the expected active status and return it for the caller's field checks. If the result stays empty until the deadline, fail with the expected login
  - Verify the canonical-login scenario with the delayed projector described in [fault.md](./fault.md), then run all invite scenarios with `go test ./pkg/sys/it -run '^TestInvites$' -count=1`
