---
change_id: 2612220858-atomic-conditional-writes
type: fix
issue_url: https://untill.atlassian.net/jira/browse/AIR-5565
domains: [prod]
scope: [storage]
---

# Change request: Atomic conditional writes in the DynamoDB and bbolt storage drivers

Refs:

- [AIR-5565: voedger: DynamoDB and bbolt storage drivers let only one of concurrent conditional writes succeed](./issue-AIR-5565.md)

## Why

By the `IAppStorage` contract, `InsertIfNotExists`, `CompareAndSwap`, and `CompareAndDelete` are atomic: of the callers that race for one record, only one succeeds, and leader election and the apps that decide on an `IAppTTLStorage` write rely on this. The DynamoDB and bbolt drivers check the record and write it in two separate steps, so two VVMs can both hold leadership of one key and an app can accept two inserts of one key. The defect is latent, because a VVM cannot use these drivers yet and the storage TCK has no concurrent case that detects it.

## What

Symptom: when several callers race for one record on the DynamoDB or bbolt storage, more than one `InsertIfNotExists`, `CompareAndSwap`, or `CompareAndDelete` returns `ok=true`, and on bbolt `CompareAndDelete` of a record with empty clustering columns returns `ok=true` but the record stays.

```text
Race of concurrent conditional writes
-------------------------------------

8 callers call InsertIfNotExists, CompareAndSwap, or CompareAndDelete
for one record at the same moment
      |
      v
driver reads the record
  amazondb/impl.go: getItem (GetItem without ConsistentRead)
  bbolt/impl.go:    db.View transaction (findValue for CompareAndSwap
                    and CompareAndDelete)
      |
      v
each caller sees the state from before the first write, so each check passes
      |
      v
driver writes the record                <-- fault: the write does not repeat the check
  amazondb/impl.go: put (PutItem) or DeleteItem without ConditionExpression
  bbolt/impl.go:    separate db.Update transaction
      |
      v
all callers get ok=true, the last write stays            (symptom)
(bbolt CompareAndDelete: callers after the first one can get "bucket not found")


Delete with empty clustering columns on bbolt
---------------------------------------------

CompareAndDelete(pKey, cCols = nil, expectedValue)
      |
      v
bbolt/impl.go: findValue finds the record by safeKey(cCols)
      |
      v
bbolt/impl.go: bucket.Delete(cCols)      <-- fault: deletes cCols, not safeKey(cCols)
      |
      v
CompareAndDelete returns ok=true, TTLGet still finds the record   (symptom)
```

Corrected behavior: of the callers that race for one record on the DynamoDB or bbolt storage, exactly one `InsertIfNotExists`, `CompareAndSwap`, or `CompareAndDelete` returns `ok=true`, and bbolt `CompareAndDelete` removes a record with empty clustering columns.

## How

Decisions:

- Base the change on the voedger `main` that contains PR #4706: it already sets `ConsistentRead` on the TTL `GetItem` reads and adds "DynamoDB read consistency" to the storage architecture, and the local `main` does not contain it yet
- Put the concurrent case into the shared storage TCK, because one winner is part of the `IAppStorage` contract: the case then runs on mem, the storage cache over mem, and bbolt in every CI run, and on ScyllaDB and DynamoDB Local in the storage CI workflow
- Put the case with empty clustering columns into the shared storage TCK too, because `IAppStorage` allows empty clustering columns in each method: the Cassandra driver then converts them in compare-and-swap and compare-and-delete, as in its other methods, because now it sends them there as null. This was found by reading the code, and only CI checks it
- In the DynamoDB conditions, compare `expire_at` with the VVM clock that the driver sends as an expression value, not with the DynamoDB server time: the read path uses the same clock to find expired records, and the TCK controls it with mock time
- Read with `ConsistentRead` also in `TTLRead`, so that each TTL read of the DynamoDB driver finds each successful write, and add `TTLRead` to "DynamoDB read consistency"
- Check the `ConsistentRead` flag of the `TTLGet`, `QueryTTL`, and `TTLRead` requests with an AWS SDK initialize middleware that records the request and returns an empty result: the test needs no DynamoDB Local, runs in every CI run, and the driver keeps its DynamoDB client type
- In bbolt `CompareAndDelete`, remove an empty partition with the cursor check of the background cleaner, because the key count of a bucket does not change in the transaction that deletes the key

Assumptions:

- DynamoDB Local checks a `ConditionExpression` and writes the item in one atomic step, as DynamoDB does, so the concurrent case shows the fix in CI
- ScyllaDB 5.1 in CI completes 8 concurrent lightweight transactions on one key without a timeout error, so the concurrent case is stable there

Out of scope:

- Consistent reads in `Get`, `GetBatch`, and `Read` of the DynamoDB driver
- Stale TTL index entries of bbolt: a write that renews or creates again a TTL record keeps the previous index entry, so the background cleaner deletes the record at the previous expiry time, for example after a leadership renewal

References (internal):

- [storage TCK that all drivers run](../../../../../pkg/istorage/tck.go)
- [storage CI workflow with ScyllaDB and DynamoDB Local](../../../../../.github/workflows/ci-pkg-storage.yml)
- [expiry check of the DynamoDB read path](../../../../../pkg/istorage/amazondb/impl.go)
- [bbolt background cleaner and TTL index](../../../../../pkg/istorage/bbolt/impl.go)
- [leadership renewal with CompareAndSwap](../../../../../pkg/ielections/impl.go)

References (external):

- [PR #4706: consistent TTL reads of the DynamoDB driver](https://github.com/voedger/voedger/pull/4706)
- [DynamoDB condition expressions](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Expressions.ConditionExpressions.html)
- [DynamoDB read consistency](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/HowItWorks.ReadConsistency.html)
- [AWS SDK for Go v2 middleware](https://docs.aws.amazon.com/sdk-for-go/v2/developer-guide/middleware.html)

## Provisioning and configuration

Dependencies: no item here. The test of the DynamoDB requests imports `github.com/aws/smithy-go/middleware`, so `go mod tidy` makes `smithy-go` a direct dependency only after that test exists. Construction lists this `go.mod` update with that test. It keeps v1.28.9, the version that `aws-sdk-go-v2` v1.48.0 and `aws-sdk-go-v2/service/dynamodb` v1.74.0 require.

DynamoDB Local on this computer, to run the DynamoDB tests before push. [ci-pkg-storage.yml](../../../../../.github/workflows/ci-pkg-storage.yml) runs them again in CI. The ScyllaDB tests run only in CI, because this computer has no container runtime:

- [x] install: Eclipse Temurin JRE 25.0.5.1 (latest LTS), because DynamoDB Local 2.6.0 and later needs Java 17 or later, and only Java 8 is installed
  - `winget install --id EclipseAdoptium.Temurin.25.JRE --exact`

- [x] install: DynamoDB Local 3.3.2 (latest) into `%LOCALAPPDATA%\DynamoDBLocal`

  ```powershell
  $zip = "$env:TEMP\dynamodb_local_latest.zip"
  Invoke-WebRequest https://d1ni2b6xgvw0s0.cloudfront.net/v2.x/dynamodb_local_latest.zip -OutFile $zip
  Invoke-WebRequest https://d1ni2b6xgvw0s0.cloudfront.net/v2.x/dynamodb_local_latest.zip.sha256 -OutFile "$zip.sha256"
  (Get-Content "$zip.sha256" -Raw) -match (Get-FileHash $zip -Algorithm SHA256).Hash   # must be True
  Expand-Archive $zip -DestinationPath "$env:LOCALAPPDATA\DynamoDBLocal"
  ```

  - Start it on port 8000 with the Java 25 `java.exe`, because `java` in `PATH` is Java 8 now:

    ```powershell
    $java = Get-ChildItem "$env:ProgramFiles\Eclipse Adoptium\jre-25*\bin\java.exe" | Select-Object -First 1 -ExpandProperty FullName
    Set-Location "$env:LOCALAPPDATA\DynamoDBLocal"
    & $java "-Djava.library.path=./DynamoDBLocal_lib" -jar DynamoDBLocal.jar -inMemory -port 8000
    ```

## Construction

The items expect a branch that contains PR #4706, see How.

### Tests

- [x] update: [istorage/tck.go](../../../../../pkg/istorage/tck.go)
  - add: a concurrent case to `TechnologyCompatibilityKit_Storage`, with one subtest for each operation: `InsertIfNotExists` of a missing record, `CompareAndSwap` of the same old value, and `CompareAndDelete` of the same value
  - In each subtest, 8 callers start at the same moment on one record, and each caller writes its own value
  - Check that exactly one call returns `ok=true` and no call returns an error
  - After the insert and the swap, check that `TTLGet` returns the value of the caller that got `ok=true`. After the delete, check that `TTLGet` finds no record
  - The goroutines send their results to the test goroutine, and only the test goroutine makes assertions
  - Each subtest uses its own partition key, so that it does not depend on other TCK cases
  - add: a case with `nil` clustering columns: `InsertIfNotExists`, `CompareAndSwap`, and `CompareAndDelete` return `ok=true`, and then `TTLGet` finds no record
  - Before the driver changes, run `go test -race ./pkg/istorage/...`: the concurrent case and the `nil` clustering columns case must fail on bbolt and pass on mem
  - Before the driver changes, with DynamoDB Local started and `DYNAMODB_TESTS_ENABLED` set, run `go test -race ./pkg/istorage/amazondb/`: the concurrent case must fail

- [x] update: [amazondb/impl_test.go](../../../../../pkg/istorage/amazondb/impl_test.go)
  - add: a test that `TTLGet`, `QueryTTL`, and `TTLRead` send their read with `ConsistentRead` set to true, with one subtest for each method
  - Make the storage with a DynamoDB client whose initialize middleware records the request input and returns an empty `GetItemOutput` or `QueryOutput`. Then the test needs no DynamoDB Local and runs without `DYNAMODB_TESTS_ENABLED`
  - Before the driver changes, the `TTLRead` subtest must fail
  - Then run `go mod tidy`: [go.mod](../../../../../go.mod) gets `github.com/aws/smithy-go` v1.28.9 as a direct dependency, see Provisioning and configuration

- [x] update: [bbolt/impl_test.go](../../../../../pkg/istorage/bbolt/impl_test.go)
  - add: a test that `CompareAndDelete` of the last record of a partition removes the partition bucket from the data bucket of the driver's database
  - Before the driver changes, this test must fail

### Storage drivers

- [x] update: [amazondb/impl.go](../../../../../pkg/istorage/amazondb/impl.go)
  - update: `InsertIfNotExists`: one `PutItem` with the condition `attribute_not_exists(p_key) OR expire_at <= :now`
  - update: `CompareAndSwap`: one `PutItem` with the condition `value = :old AND (attribute_not_exists(expire_at) OR expire_at > :now)`
  - update: `CompareAndDelete`: one `DeleteItem` with the same condition as `CompareAndSwap`
  - Set `:now` to `iTime.Now().Unix()`. Then a condition finds an expired record by the same rule as `isExpired`: `expire_at <= now`
  - Use expression attribute names in the conditions, because `value` is a DynamoDB reserved word
  - Return `ok=false` and no error for a `ConditionalCheckFailedException`, and return each other error
  - update: `put`: make the `PutItemInput` in one function that `Put` and the two conditional writes use
  - update: `read`: set `ConsistentRead` when it reads TTL records, as `getItem` does since PR #4706
  - With DynamoDB Local started, see Provisioning and configuration, set `DYNAMODB_TESTS_ENABLED` and run `go test -race ./pkg/istorage/amazondb/ ./pkg/vvm/storage/...`

- [x] update: [bbolt/impl.go](../../../../../pkg/istorage/bbolt/impl.go)
  - update: `InsertIfNotExists`, `CompareAndSwap`, and `CompareAndDelete`: find the record and write it in one `db.Update` transaction
  - add: a function that finds the record that is not expired in a given transaction. Use it in the three conditional writes and in `TTLGet` and `QueryTTL`, which have the same lookup now. Remove `findValue`
  - update: `CompareAndDelete`: delete `safeKey(cCols)`, and return `ok=false` when the partition is missing
  - add: a function that removes a partition bucket that has no keys, with the cursor check of `removeKey`. Use it in `CompareAndDelete` and `removeKey`

- [x] update: [cas/impl.go](../../../../../pkg/istorage/cas/impl.go)
  - update: `CompareAndSwap` and `CompareAndDelete`: send `safeCcols(cCols)`, as `InsertIfNotExists` does
  - Only the Cassandra job of [ci-pkg-storage.yml](../../../../../.github/workflows/ci-pkg-storage.yml) runs this code with the TCK

### Documentation

- [x] update: [storage/appttl--arch.md](../../../../../uspecs/specs/prod/storage/appttl--arch.md)
  - update: "Atomicity guarantees": show BBolt as atomic with one write transaction and DynamoDB as atomic with conditional writes, and change the BBolt and DynamoDB notes below the table to match
  - update: "Limitations": remove item 3 about BBolt and DynamoDB atomicity, and renumber the items after it
  - update: "DynamoDB read consistency": add that `TTLRead` reads with a `Query` that sets `ConsistentRead`

### Checks

- [x] verify: all the changed packages
  - Run `go test -race ./pkg/istorage/... ./pkg/istoragecache/... ./pkg/vvm/storage/... ./pkg/ielections/...`
  - Run `golangci-lint run ./pkg/istorage/...`
