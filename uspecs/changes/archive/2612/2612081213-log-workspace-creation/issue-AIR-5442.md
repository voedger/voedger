# voedger: log workspace creation duration

- URL: https://untill.atlassian.net/jira/browse/AIR-5442
- ID: AIR-5442
- State: In Progress⚒️
- Author: Denis Gribanov
- Assignee: Denis Gribanov
- Labels: none
- Parent: [AIR-5343](https://untill.atlassian.net/browse/AIR-5343)
- Blocks: [AIR-5431](https://untill.atlassian.net/browse/AIR-5431)

## Why

We need to know how much of the signup delay comes from preparing a workspace. Provisioning continues asynchronously after the creation command is accepted. For a restaurant, it includes applying the template and restaurant defaults before the owner receives the result.

## What

* Emit `workspace.create.begin` when `registry.CreateLogin`, `registry.CreateEmailLogin`, or `sys.InitChildWorkspace` saves the creation event. Include `ws_kind` for child workspaces so operators can filter for `air.Restaurant`
* Emit `workspace.create.end` after the final owner update succeeds. Include the resulting workspace ID and whether provisioning finished with `outcome=ready` or `outcome=error`
* Include `owner_app`, `owner_wsid`, and `owner_id` on both records so Loki can match concurrent creations and calculate elapsed time from the two log timestamps
