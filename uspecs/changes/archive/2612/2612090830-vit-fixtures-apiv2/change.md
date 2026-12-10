---
change_id: 2612090825-vit-fixtures-apiv2
type: refactor
issue_url: https://untill.atlassian.net/jira/browse/AIR-3111
domains: [devops]
---

# Change request: APIv2 for VIT fixtures

Refs:

- [AIR-3111: VIT: use APIv2 everywhere (e.g. in PostApp())](./issue-AIR-3111.md)

## Why

An APIv2 integration test can fail before it reaches its first assertion because VIT uses APIv1 to prepare its workspace and records. Running fixture setup and lookup through APIv2 removes that dependency and exercises the API used by the test.

## What

- VIT uses APIv2 to create workspaces, poll for readiness, seed documents and subjects, run SQL queries, and look up profiles
- Shared Voedger and AIR integration-test utilities send their own command and query requests through APIv2
- Existing VIT tests run as written with no change in caller-visible behavior. Explicit calls through `PostWS`, `PostApp`, `PostProfile`, and `PostWSSys` continue to exercise APIv1 and return its response format
- A regression test rejects APIv1 requests during fixture setup and verifies that the resulting workspace and records are readable through APIv2
