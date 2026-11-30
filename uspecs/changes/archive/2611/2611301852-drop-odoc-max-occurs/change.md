---
change_id: 2611301241-drop-odoc-max-occurs
type: fix
issue_url: https://untill.atlassian.net/jira/browse/AIR-5387
domains: [prod]
scope: [storage]
---

# Change request: Removal of the runtime occurrence limit for ODoc and ORecord containers

Refs:

- [AIR-5387: voedger: drop `max occurs` limitation for ODoc\ORecord](./issue-AIR-5387.md)

## Why

The platform has lifted the limit on CUDs per request, but a separate container check still prevents clients from submitting large bills. In the reported case, `untill.pbill` contained 167 `pbill_item` records and 165 `sold_articles` records, each in a container with a schema maximum of 100.

## What

Symptom: A command fails with validation error code 10 when an ODoc or ORecord container holds more children than its schema maximum.

```text
Client submits a bill with 167 children in the pbill_item container
    |
    v
validateEventArgs passes the bill to validateObject
    |
    v
validateObject counts 167 children and reads cont.MaxOccurs() as 100
    |
    v
occurs > maxO adds ECode_InvalidOccursMax  <-- fault: enforces the schema maximum at runtime
    |
    v
The command fails with "maximum occurs violated" (validation error code 10)
```

Corrected behavior: Runtime validation accepts otherwise valid ODoc and ORecord containers with child counts above their declared or default maximum, while continuing to enforce minimum occurrences and preserving `occurs` declarations and defaults in VSQL schemas.

## How

Decisions:

- In the recursive object validator, use the kind of the document or record that owns each container to decide whether to enforce its maximum. This applies the same rule to event arguments and standalone object builds, including nested ORecords, and preserves maximum checks for other kinds
- Continue to publish the schema maximum as `maxItems` in generated OpenAPI descriptions so clients can still read the declared bound

Assumptions:

- None

Out of scope:

- Widening the binary event format’s 16-bit count of direct children per object, which limits the total across that object’s containers to 65,535

References:

- [Event argument and recursive container validation](../../../../../pkg/istructsmem/validation.go)
- [Standalone object validation and child-count guard](../../../../../pkg/istructsmem/event-types.go)
- [OpenAPI generation for container arrays](../../../../../pkg/processors/query2/impl_openapi_schema.go)
- [Binary encoding of an object’s child count](../../../../../pkg/istructsmem/event-dynobuf.go)

## Construction

- [x] Update [pkg/istructsmem/validation_test.go](../../../../../pkg/istructsmem/validation_test.go)
  - Preserve the name and implementation of the existing `error if max occurs exceeded` subtest in `Test_ValidEventArgs`, adding `t.Skip("AIR-5387: runtime maximum-occurrence validation is disabled for ODoc containers; retained to document the previous behavior")` at its start
  - Preserve any other existing tests invalidated by this change with an explanatory `t.Skip` in the affected subtest. Replace an existing test only when it cannot be skipped independently, documenting the reason
  - Add a separate success case that builds a valid event with two children in a container whose declared maximum is one and verifies both returned children. Keep all new regression coverage below active
  - Cover ODoc containers with 167 and 165 children against maxima of 100, and a nested ORecord container above its own maximum while its parent ODoc remains within its maximum. Assert successful `BuildRawEvent` results and the returned child counts and values
  - Extend `Test_IObjectBuilderBuild` to verify the same exemption through `IObjectBuilder.Build`, including a nested ORecord. Keep each case independently initialized with valid, unique IDs and required fields
  - Verify missing required children still produce `ECode_InvalidOccursMin` for both ODoc and nested ORecord containers, and an invalid child above the maximum still fails required-field validation
  - Verify `Object` and representative non-ODoc document containers still reject excessive children with `ECode_InvalidOccursMax`, using the public object builder so the tests exercise the shared validator

- [x] Update [pkg/istructsmem/validation.go](../../../../../pkg/istructsmem/validation.go)
  - In `validateObject`, skip only the maximum-occurrence check when the current container owner's kind is `appdef.TypeKind_ODoc` or `appdef.TypeKind_ORecord`. Apply the decision at each recursive call, preserving maximum checks for other kinds
  - Retain minimum-occurrence, required-field, container-name, child-type, parent-ID, and recursive child validation. Update the function comment to describe the scoped maximum check
  - Preserve schema occurrence declarations and defaults, generated OpenAPI `maxItems`, validation error codes, and the existing binary-format child-count guard
  - Format the changed Go files and run `go test ./pkg/istructsmem`. Run `go test ./pkg/parser -run '^(Test_OdocCmdArgs|Test_TypeContainers)$'` and `go test ./pkg/appdef/internal/containers` to verify schema occurrence metadata remains intact
