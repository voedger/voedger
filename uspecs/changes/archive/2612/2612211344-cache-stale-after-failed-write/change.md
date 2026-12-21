---
change_id: 2612211308-cache-stale-after-failed-write
type: fix
issue_url: https://untill.atlassian.net/jira/browse/AIR-5561
domains: [prod]
scope: [storage]
---

# Change request: Stale storage cache entries after failed or refused writes

Refs:

- [AIR-5561: voedger: the storage cache answers what the storage holds after a write that failed or was refused](./issue-AIR-5561.md)

## Why

The airs-bp3 printing queue read keys of the application TTL storage as missing while the storage held them, so a job number stayed free, a job of another request stayed missing, and the last number of a location could go back. Until the cache answers what the storage holds, every application that decides on a TTL read through the cache needs the same workarounds as airs-bp3.

## What

Symptom: After a write through the cache that is refused, or that returns an error although the storage applied it, `TTLGet` through the cache reports the key as missing while the storage holds it.

```text
TTLGet through the cache does not find the key in the storage
      |
      v
cachedAppStorage.TTLGet (pkg/istoragecache/impl.go)   <-- fault: caches the miss with no expiry,
stores a miss entry for the key                            only LRU eviction removes it
      |
      v
the storage gets the key while the miss entry stays:
a write through the cache returns an error although the storage applied it,
or another VVM writes the key past this cache
      |
      v
InsertIfNotExists or CompareAndSwap through the cache is refused
      |
      v
InsertIfNotExists, CompareAndSwap, CompareAndDelete   <-- fault: change the cache only on success,
leave the miss entry unchanged                             after and apart from the storage write
      |
      v
TTLGet through the cache returns "not found" while the storage holds the key   (symptom)
```

Corrected behavior: After a write of a key through the cache succeeds, fails, or is refused, and after two concurrent writes of the key, `TTLGet` through the cache returns what the storage holds.

## How

Decisions:

- `TTLGet` reads the storage on every call and neither reads nor writes the cache, because a cached TTL value cannot stay correct: concurrent writes of one key in this VVM can update the cache in the reverse order of the storage, and writes of other VVMs to the shared sys/vvm storage never reach this cache
- This also settles the open question of the issue: a key that `TTLGet` does not find is not cached, so a key that another VVM writes is visible at once
- Write methods keep setting the cache when they succeed; the issue's option to delete the key instead is rejected, because a concurrent `Get` miss would then cache "not found" over a new event or record, the race that AIR-2909 closed
- Every write method deletes its keys from the cache when it returns an error, and a conditional write also does so when it is refused, so the next `Get` reads the storage
- `Get` and `GetBatch` keep caching "not found" with no expiry, and the cache adds no per-key ordering of concurrent writes
- Verify with the real in-memory storage under the cache, and with a wrapper that applies a write and then returns an error; existing tests that expect `TTLGet` cache hits change to expect storage reads
- Update the cache layer description in the Application TTL storage architecture to match

Assumptions:

- No `TTLGet` caller is on a path where one storage read per call is a material cost: application TTL reads happen per request, and temporary BLOB state is read once per BLOB read
- Each key read with `Get` has one writer at a time, the command processor of the partition that owns the workspace, so concurrent writes of such a key do not occur

Out of scope:

- A `Get` miss that runs at the same time as a failed write of the same key, and caches "not found" after the write deletes the key
- Updating voedger in airs-bp3 and removing its printing queue workarounds, the air-design code rule voedger-apps/CR-1, and the issue voedger:I-1

References:

- [cache layer and its write methods](../../../../../pkg/istoragecache/impl.go)
- [existing TTLGet tests that expect cache hits](../../../../../pkg/istoragecache/impl_test.go)
- [AIR-2909 rule: writes set the cache so that a concurrent miss cannot cache "not found"](../../../archive/2602/2602111726-stale-cache-missing-wlog-record/how.md)
- [events and records written with InsertIfNotExists and read with Get](../../../../../pkg/istructsmem/impl.go)
- [application TTL storage over the shared sys/vvm storage](../../../../../pkg/vvm/storage/impl_appttl.go)
- [temporary BLOB state read with TTLGet](../../../../../pkg/iblobstoragestg/impl.go)
- [cache layer description in the Application TTL storage architecture](../../../../specs/prod/storage/appttl--arch.md)

## Technical design

- [x] update: [storage/appttl--arch.md](../../../../specs/prod/storage/appttl--arch.md)
  - update: `cachedAppStorage` component: replace "Caches TTLGet results, invalidates on Put/CompareAndSwap" with the new contract: `TTLGet` reads the backend on every call, the cache serves `Get` and `GetBatch`, and a write that fails or is refused removes its keys from the cache
  - add: section "TTLGet and the cache" with the cases in which a cached TTL value differs from the backend within one VVM, and a link to it from the `cachedAppStorage` component

## Construction

- [x] update: [istoragecache/impl_test.go](../../../../../pkg/istoragecache/impl_test.go)
  - update: type of `testStorageProvider.storage` to `istorage.IAppStorage`, so that a test can put the in-memory storage under the cache
  - add: a local storage wrapper that applies each write (`Put`, `PutBatch`, `InsertIfNotExists`, `CompareAndSwap`, `CompareAndDelete`) to the in-memory storage and then returns a test error
  - add: `TestTTLGetReturnsWhatStorageHolds`, with the in-memory storage under the cache as in `TestTechnologyCompatibilityKit`, and these subtests:
    - a key written past the cache after a `TTLGet` miss is found, also after a refused `InsertIfNotExists` and a refused `CompareAndSwap` through the cache (the steps of the issue)
    - after a `TTLGet` miss, a write through the cache that the storage applies and then returns an error is found
    - after a successful `CompareAndSwap` through the cache, a value written past the cache is returned instead of the value from that `CompareAndSwap`
  - add: `TestGetAfterFailedOrRefusedWrite`, table driven, with a row for each write method that returns an error and a row for each conditional write that is refused:
    - write that returns an error: `Get` caches the state before the write, the wrapper applies the write and returns an error, and `Get` then returns the state after the write
    - refused conditional write: `Get` caches "not found", a write past the cache stores the key, the conditional write through the cache is refused, and `Get` then returns the stored value
  - update: in `TestCacheMissingKeyVsEmptyValue`, the `TTLGet` subtests:
    - "missing key is always cached" becomes "missing key is read from the storage each time" and expects two storage reads
    - "no Put() before - values not cached because no TTL info" becomes "no Put() before - values read from the storage each time", with the same expectations
    - "Put() before - values cached" becomes "Put() before - values read from the storage", and its subtests expect one storage read each, because `TTLGet` no longer returns values that `Put` cached
  - Keep `TestRaceCondition_GetVsInsertIfNotExists` unchanged: it guards the decision that a successful write keeps setting the cache
  - Run `go test ./pkg/istoragecache/... -count=1` and confirm that the new tests fail before the change of `impl.go`

- [x] update: [istoragecache/impl.go](../../../../../pkg/istoragecache/impl.go)
  - update: `TTLGet` returns the result of the storage without a cache lookup and without caching "not found"; a comment states that a cached TTL value cannot stay correct under concurrent writes of one key in this VVM or writes of other VVMs
  - add: a helper that deletes keys from the cache under `cacheMu`
  - update: `InsertIfNotExists`, `CompareAndSwap`, and `CompareAndDelete` delete the key from the cache when the storage returns an error or `ok == false`, and keep the cache update on success
  - update: `Put` deletes the key from the cache on error, and `PutBatch` deletes the key of every item on error
  - Run `go test ./pkg/istoragecache/... -race -count=1` and `golangci-lint run ./pkg/istoragecache/...`
