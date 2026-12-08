---
change_id: 2612081208-log-workspace-creation
type: feat
issue_url: https://untill.atlassian.net/jira/browse/AIR-5442
domains: [prod]
---

# Change request: Workspace creation timing in Voedger logs

Refs:

- [AIR-5442: voedger: log workspace creation duration](./issue-AIR-5442.md)

## Why

Workspace provisioning continues asynchronously after Voedger accepts the creation command. During restaurant signup, the platform applies the template and restaurant defaults before updating the owner. Operators need to know how much of the signup delay this work accounts for.

## What

- Voedger emits `workspace.create.begin` when it saves the creation event for a login, an email login or a child workspace. For child workspaces, `ws_kind` lets operators select restaurant creations with `air.Restaurant`
- Voedger emits `workspace.create.end` after the final owner update succeeds. The record includes the resulting workspace ID and the provisioning outcome, `ready` or `error`. A failed owner write leaves the begin marker unmatched until the result is saved
- Both records carry `owner_app`, `owner_wsid` and `owner_id` so Loki can pair concurrent creations and calculate elapsed time from the two log timestamps
