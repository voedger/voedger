---
change_id: 2612301427-single-dynobuffer-for-record-update
type: perf
issue_url: https://untill.atlassian.net/browse/AIR-5556
domains: [prod]
scope: [storage]
---

# Change request: One dynobuffer for each record update

Refs:

- [AIR-5556: voedger,  istructsmem: use one dynobuffer instead of three for record updates](./issue-AIR-5556.md)

## Why

When an event updates a record, it keeps three dynobuffers (the original record, the changes and the result) for as long as the event stays in the PLog cache, and it builds the result by copying every field of the original. So the cost of an update grows with the number of record fields, not with the number of changed fields: an update of a record with 110 fields takes 385 allocations. Also, a record without user fields looks as if it is not loaded, so the update reads it from storage and builds the update again.

## What

Record updates use less memory and fewer allocations, with no behavior change:

- An updated record keeps one dynobuffer, and the number of allocations to build the update grows with the number of changed fields, not with the number of record fields
- The update reads the original record from storage at most once, also when the record has no user fields
- The PLog and WLog event bytes, the stored record bytes and the CUD views stay byte-for-byte the same
- Events from the PLog cache still show only the changed fields, also when async actualizers read them at the same time
- The `Apply2` callback gets records with the same field values as the records written to storage, for creates and updates

## How

Decisions:

- Keep the type and system fields of the original record in a header record without a dynobuffer: the update checks the type and the system fields of the changes against it, applies the `sys.IsActive` change to it, and stores it with the result bytes
- Take the snapshot of the original record from the encoded user fields that a row keeps after it is loaded or built, so the update only reads the original record and does not encode its fields again; changes of the original record that are not built are not taken, the same as when the original record is read from the storage on recovery
- Validate the updated record with a temporary record that borrows the dynobuffer of the changes, loaded with the result bytes, only for the time of the validation; validation runs while the event is built, before another reader can get the event
- Let `Apply` change the dynobuffer of an event only when the event is loaded from the log and has no original yet: such an event belongs to its reader and is never in the PLog cache
- Store created records and update results with one writer of the stored row format, which takes encoded user fields instead of a dynobuffer, so the stored record bytes do not change
- Get faster dynobuffers from the `generic-array-codecs` branch of `host6/dynobuffers` with a `replace` directive in `go.mod`, and merge the change with this directive, allowed by the `gomoddirectives` linter: `Reset` of a buffer with no modified fields costs almost nothing, an update calls `Reset` several times, and the public API and the binary format of dynobuffers do not change
- Verify the unchanged data against the bytes that the base revision `98a0c2851` stores, and replay the event that the base revision stores; verify the concurrency claim with concurrent readers of the cached event under the race detector
- Use the load test results of the issue as the performance evidence, without a new benchmark

Assumptions:

- None

Out of scope:

- Merging the `generic-array-codecs` changes into `untillpro/dynobuffers`
- The dynobuffers speedups in applications that import voedger, such as airs-bp3: Go ignores the `replace` directive of a dependency, so they keep the `untillpro/dynobuffers` version that voedger requires
- Created records, which keep their own dynobuffers

References:

- [update plan of a record](../../../../../pkg/istructsmem/event-types.go)
- [validation of the updated record](../../../../../pkg/istructsmem/validation.go)
- [PLog cache and events loaded from the log](../../../../../pkg/istructsmem/impl.go)
- [stored row format](../../../../../pkg/istructsmem/types-dynobuf.go)
- [record update tests](../../../../../pkg/istructsmem/record-update_test.go)
- [dynobuffers speedup commit](https://github.com/host6/dynobuffers/commit/74ba22df271fdb995703893b802aae25e2b77ce5)

## Provisioning and configuration

- [x] update: [go.mod](../../../../../go.mod): point `github.com/untillpro/dynobuffers` to commit `74ba22df271f`, the head of the `generic-array-codecs` branch of `host6/dynobuffers`
  - `go mod edit -replace github.com/untillpro/dynobuffers=github.com/host6/dynobuffers@v0.0.0-20261228123341-74ba22df271f`
  - `go mod tidy`: updates `go.sum` and moves the indirect `github.com/google/flatbuffers` to v26.12.11, which the fork requires

## Construction

- [x] create: [istructsmem/record-update_test.go](../../../../../pkg/istructsmem/record-update_test.go)
  - `TestApplyRecordUpdate`: the stored bytes of the original document, of the event in the PLog and the WLog, and of the updated document equal the bytes that the base revision `98a0c2851` stores, and the event keeps only the changes, for an event that is just built and for the event of the base revision read from the storage on recovery, without a PLog cache; changes of the original document that are not built are not stored; on recovery, the apply fails while the stored record has another type, and the repeated apply updates the restored record
  - `TestApplyRecordUpdateWhileCachedEventIsRead`: readers of the cached event, which all start before the first apply, see only the changes while `Apply` runs again and again; the original document has no user fields, and a scheduled storage error fails the test if `Apply` reads the original from storage
  - `TestEventsUpdatingOneRecordAreBuiltConcurrently`: events that update the same record object are built concurrently, and each gets its own result
  - helpers: `buildEventUpdatingDoc` builds the updating event, `putEventUpdatingDoc` stores the original document and puts the updating event to the PLog, `updatedUserFields` returns the user fields of the event CUD, `readBaseRevisionBytes` reads the bytes of the base revision, `storedBytesReader` reads the bytes that the storage keeps by a key

- [x] create: [istructsmem/testdata/record-update](../../../../../pkg/istructsmem/testdata/record-update)
  - `original.hex`, `event.hex`, `updated.hex`: the bytes that the base revision `98a0c2851` stores for the update of `TestApplyRecordUpdate`

- [x] update: [istructsmem/test_test.go](../../../../../pkg/istructsmem/test_test.go)
  - add: `rowType.empty()`, moved from the production code for the existing row tests

- [x] update: [istructsmem/event-types.go](../../../../../pkg/istructsmem/event-types.go)
  - update: `updateRecType` keeps `changes` with the only dynobuffer, a `header` record without a dynobuffer, the `hasOrigin` flag, and the encoded user fields `originFields`, `changedFields` and `resultFields`
  - add: `newUpdateRecFrom` for `ICUD.Update`; `newUpdateRec` returns an update without an original for events loaded from the log
  - add: `setOrigin` takes the header and a copy of the built user fields of the original record, and does not change the original record
  - update: `build` builds the changes, which encodes them only if they are not built yet, checks the type and the system fields against `header` and applies `sys.IsActive`; new `buildResult` loads the original fields with `Reset`, sets the changes, encodes the result and loads the changes back
  - add: `withResult` lends the dynobuffer, loaded with the result, to a temporary record; `resultToBytes` writes the result in the storage format without a dynobuffer
  - update: `applyRecs` takes `loadRecordFunc` and `storeRecordFunc`, reads the original only when `hasOrigin` is false, reads it again on the next apply if the build fails, and stores bytes

- [x] update: [istructsmem/event-dynobuf.go](../../../../../pkg/istructsmem/event-dynobuf.go)
  - update: `loadEventCUDs` loads only the changes of each update

- [x] update: [istructsmem/impl.go](../../../../../pkg/istructsmem/impl.go)
  - update: `validEvent` checks the updated records by `header`
  - update: `apply2` collects the storage batch from bytes and calls the callback with records loaded from the stored bytes

- [x] update: [istructsmem/validation.go](../../../../../pkg/istructsmem/validation.go)
  - update: `validateEventCUDs` validates the updated records through `withResult`

- [x] update: [istructsmem/types-dynobuf.go](../../../../../pkg/istructsmem/types-dynobuf.go)
  - add: `encodeUserFields` returns a copy of the encoded user fields and does not change the dynobuffer
  - add: `storeRowFields` writes the type, the system fields and the given encoded user fields; `storeRow` calls it
  - update: `loadRow` loads the user fields with `resetUserFields`

- [x] update: [istructsmem/viewrecords-dynobuf.go](../../../../../pkg/istructsmem/viewrecords-dynobuf.go)
  - update: `loadViewValue` loads the user fields with `resetUserFields`

- [x] update: [istructsmem/types.go](../../../../../pkg/istructsmem/types.go)
  - add: `rowType.userFields` keeps the encoded user fields that the dynobuffer is reset with; `resetUserFields` changes both, and `release` clears them
  - add: `copyBuiltUserFields` returns a copy of the encoded user fields that the row is loaded or built with
  - update: `rowType.build` uses `encodeUserFields`; `rowType.build` and `maskValues` load the built user fields with `resetUserFields`
  - add: `copyHeaderFrom` copies the type and the system fields without a dynobuffer; `copyFrom` calls it
  - remove: `rowType.empty`, replaced by the `hasOrigin` flag
