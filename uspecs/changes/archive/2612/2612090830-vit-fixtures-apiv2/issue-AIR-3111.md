# VIT: use APIv2 everywhere (e.g. in PostApp())

- URL: https://untill.atlassian.net/jira/browse/AIR-3111
- ID: AIR-3111
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignee: Denis Gribanov

## Why

VIT still calls APIv1 when creating test workspaces, seeding documents, and looking up records. As a result, even tests targeting APIv2 depend on APIv1 for setup. Moving these calls to APIv2 lets the framework exercise the same API as those tests while preserving coverage for callers that explicitly test APIv1.

## What

* Migrate framework-owned command and query calls to APIv2, including workspace creation and polling, document and subject setup, SQL queries, and profile lookup
* Migrate the corresponding Voedger and AIR integration-test utilities to APIv2
* Preserve the APIv1 behavior of `PostWS`, `PostApp`, `PostProfile`, and `PostWSSys` so existing tests continue to run as written
* Add a regression test that rejects APIv1 requests during fixture setup and verifies that the resulting workspace and records can be read through APIv2
