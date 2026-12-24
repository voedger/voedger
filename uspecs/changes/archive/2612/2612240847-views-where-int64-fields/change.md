---
change_id: 2612240823-views-where-int64-fields
type: fix
issue_url: https://untill.atlassian.net/browse/AIR-5574
domains: [prod]
scope: [apps]
---

# Change request: Int64 fields in the where constraint of view queries

Refs:

- [AIR-5574: Voedger: Support int64 fields in where for GET /views](./issue-AIR-5574.md)

## Why

A ⚙️Client that reads a view through GET /views cannot narrow the result by an int64 field in `where`. For example, `view.air.AllSalesMetrics` returns rows for all resellers and locations, even when `where` specifies `ResellerID` and `LocationID`.

## What

Symptom: GET /views ignores int64 fields in the `where` constraint and returns rows that do not match their values.

```text
Client sends GET /views/{view} with where {"ResellerID": ..., "LocationID": ...}
      |
      v
query2: validateFields()           accepts int64 fields (they are view fields)
      |
      v
impl_view_handler.go: getKeys()    <-- fault: switch on DataKind handles only int32 and string,
      |                                 int64 key fields go to default and are not put into the read key
      v
ViewRecords().Read() reads with a key that does not contain the int64 values
      |
      v
types.go: newFilter()              <-- fault: switch on DataKind handles only int32 and string,
      |                                 int64 fields go to default and no int64 row filter is made
      v
rows for all ResellerID and LocationID values are sent to the client   (symptom)
```

Corrected behavior: GET /views uses int64 fields from the `where` constraint, as single values and as `$in` lists, both to build the read key and to filter the rows, so that only matching rows are returned.

## How

Decisions:

- Parse int64 `where` values and int32 values through one shared path, typed by the integer kind, instead of copying the int32 parser. The existing JSON number conversion checks the range
- Apply the int32 rule to int64 key fields when building the read key. A value present in `where` goes into the key. An absent value ends the key prefix, and the row filter applies the constraints on later key fields
- Add int64 support to the row filter that the view and query handlers share, so that `where` on int64 fields of query results (GET /queries) also takes effect
- Answer an int64 `where` value that is not a number or is out of range with the same error as an invalid int32 value. Before, such a value was silently ignored
- Treat an empty `$in` list as a constraint that matches no rows, not as an absent field, for int32, int64 and string fields. Before, it was ignored, so a request returned all the rows of the key prefix
- Run the row filter before the include and aggregation stages in the view and query pipelines, so that `skip` and `limit` apply to the matching rows only. Before, the filter ran after `skip` and `limit` for all data kinds, so a page could lose its matching rows
- Verify the read key and the row filter through GET /views integration tests on a new test-app view with int64 key fields. The existing `DailyIdx` projector fills it, in the same way as `DailyIdxSmall`
- Verify int64 value parsing with unit tests, including values above the int32 range, because the test-app key values are small

Assumptions:

- Clients send int64 `where` values as JSON numbers, not as strings, so the `AllSalesMetrics` dashboard needs no client change

Out of scope:

- `where` support for other data kinds that the read key and the row filter also skip, such as int8, int16, float, bool, ref and QName
- Read-key building when a string or unsupported-kind key field is skipped and a later key field is in `where`. This fault already exists, and int64 key fields do not trigger it
- The HTTP status of an invalid `where` value. It is 500, not 400, for int32 values now, and int64 values get the same status

References:

- [view read key building](../../../../../pkg/processors/query2/impl_view_handler.go)
- [shared row filter and where value parsing](../../../../../pkg/processors/query2/types.go)
- [query results use the same row filter](../../../../../pkg/processors/query2/impl_query_handler.go)
- [JSON number conversion with int64 range check](../../../../../pkg/coreutils/json.go)
- [test-app views, including the DailyIdxSmall precedent](../../../../../pkg/vit/schemaTestApp1.vsql)
- [test-app projector that fills DailyIdx and DailyIdxSmall](../../../../../pkg/vit/shared_cfgs.go)
- [GET /views integration tests](../../../../../pkg/sys/it/impl_qpv2_test.go)
- [query errors without an explicit status become 500](../../../../../pkg/processors/query2/impl.go)

## Construction

### Tests

- [x] update: [query2/impl_test.go](../../../../../pkg/processors/query2/impl_test.go)
  - add: unit test for the shared integer parser of `where` values, with `int32` and `int64` subtests
  - cover: single number, `$in` list, and absent field that gives no values
  - cover: `int64` value above the `int32` range, such as `140737488486399`, accepted for `int64` and rejected with `coreutils.ErrNumberOverflow` for `int32`
  - cover: value above the `int64` range rejected with `strconv.ErrRange`, which the cast error of `coreutils.ClarifyJSONNumber` wraps
  - cover: non-number value and non-number `$in` element, both rejected with `errUnsupportedType`
  - cover: empty `$in` list gives an empty, non-nil list for `int64` values and for string values, unlike an absent field
- [x] update: [it/impl_qpv2_test.go](../../../../../pkg/sys/it/impl_qpv2_test.go)
  - add to `TestQueryProcessor2_Views`: subtest where `DailyIdxInt64` with `where={"Year":2023,"Month":{"$in":[2,4]},"Day":{"$in":[3,5]}}` returns only the rows for 2023-02-03, 2023-02-05, 2023-04-03 and 2023-04-05
  - add to `TestQueryProcessor2_Views`: subtest where `DailyIdxInt64` with `where={"Year":2023,"Day":{"$in":[3,5]}}` (no `Month`) returns only the 8 rows for days 3 and 5 of January to April 2023, not all 16 rows of 2023
  - add to `TestQueryProcessor2_Views`: subtest where `DailyIdxInt64` with `where={"Year":2023,"Day":{"$in":[]}}` returns no rows
  - add to `TestQueryProcessor2_Views`: subtest where `DailyIdxInt64` with `where={"Year":2023,"Day":5}&skip=1&limit=2` returns the rows for 2023-02-05 and 2023-03-05
  - add to `TestQueryProcessor2_Queries`: subtest where `QryDailyIdx` with `args={"Year":2023}&where={"Day":5}&skip=1&limit=2` returns the results for 2023-02-05 and 2023-03-05

### Test application

- [x] update: [vit/schemaTestApp1.vsql](../../../../../pkg/vit/schemaTestApp1.vsql)
  - add: `VIEW DailyIdxInt64` with `int64` partition key `Year`, `int64` clustering columns `Month` and `Day`, `StringValue text` and `offs int64`
  - add: `sys.View(DailyIdxInt64)` to the intents of `ApplyDailyIdx`
  - add: `GRANT SELECT ON VIEW DailyIdxInt64 TO sys.WorkspaceOwner`
- [x] update: [vit/shared_cfgs.go](../../../../../pkg/vit/shared_cfgs.go)
  - add: `QNameApp1_ViewDailyIdxInt64` constant
  - extend: `ApplyDailyIdx` projector to also fill `DailyIdxInt64` with `int64` key values, through one local helper that all three `DailyIdx` views share and that differs only in the key-field writes

### Query processor

- [x] update: [query2/types.go](../../../../../pkg/processors/query2/types.go)
  - replace: `Where.getAsInt32` with one generic parser for `int32` and `int64` values, single and `$in`, based on `coreutils.ClarifyJSONNumber`
  - fix: return `errUnsupportedType` for a non-number `$in` element, instead of the panic from the unchecked `json.Number` type assertion
  - add: `Int64` value sets to `filter`, filled by `newFilter` for `DataKind_int64` fields and checked by `filter.DoAsync` through `AsInt64`
  - fix: return an empty, non-nil list for an empty `$in` from the integer and string parsers, and keep an empty allowed-value set for it in `filter`, so that the read key and the filter match no rows
- [x] update: [query2/impl_view_handler.go](../../../../../pkg/processors/query2/impl_view_handler.go)
  - add: `DataKind_int64` case to `getKeys` that reads values through the shared parser and, like `int32`, ends the key prefix when the field is absent from `where`
  - add: `int64` case to the loop that fills the key builders, through `PutInt64`
  - move: `Filter` before `Include` and `Aggregator` in `viewRowsProcessor`
- [x] update: [query2/impl_query_handler.go](../../../../../pkg/processors/query2/impl_query_handler.go)
  - move: `Filter` before `Include` and `Aggregator` in `queryRowsProcessor`
