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
- Write methods, `Get`, and `GetBatch` stay unchanged: once `TTLGet` reads the storage, what a write leaves in the cache no longer reaches `TTLGet`
- Deleting keys from the cache after failed or refused writes, to protect `Get` too, is dropped: it let a pending `Get` miss cache "not found" after a successful insert and its refused retry (review finding), and the per-key write counters that close this race are more than this issue needs
- Verify with the real in-memory storage under the cache, and with a wrapper that applies an insert and then returns an error; existing tests that expect `TTLGet` cache hits change to expect storage reads
- Update the cache layer description in the Application TTL storage architecture to match

Assumptions:

- No `TTLGet` caller is on a path where one storage read per call is a material cost: application TTL reads happen per request, and temporary BLOB state is read once per BLOB read

Out of scope:

- `Get` and `GetBatch` after a write that the storage applied but reported as failed: as before this change, they can keep the state from before the write
- Updating voedger in airs-bp3 and removing its printing queue workarounds, the air-design code rule voedger-apps/CR-1, and the issue voedger:I-1

References:

- [cache layer](../../../../../pkg/istoragecache/impl.go)
- [existing TTLGet tests that expect cache hits](../../../../../pkg/istoragecache/impl_test.go)
- [AIR-2909 rule: writes set the cache so that a concurrent miss cannot cache "not found"](../../../archive/2602/2602111726-stale-cache-missing-wlog-record/how.md)
- [application TTL storage over the shared sys/vvm storage](../../../../../pkg/vvm/storage/impl_appttl.go)
- [temporary BLOB state read with TTLGet](../../../../../pkg/iblobstoragestg/impl.go)
- [cache layer description in the Application TTL storage architecture](../../../../specs/prod/storage/appttl--arch.md)

## Technical design

- [x] update: [storage/appttl--arch.md](../../../../specs/prod/storage/appttl--arch.md)
  - update: `cachedAppStorage` component: replace "Caches TTLGet results, invalidates on Put/CompareAndSwap" with the new contract: `TTLGet` reads the backend on every call, and the cache serves `Get` and `GetBatch`
  - add: section "TTLGet and the cache" with the cases in which a cached TTL value differs from the backend within one VVM, and a link to it from the `cachedAppStorage` component

## Construction

- [x] update: [istoragecache/impl_test.go](../../../../../pkg/istoragecache/impl_test.go)
  - update: type of `testStorageProvider.storage` to `istorage.IAppStorage`, so that a test can put the in-memory storage under the cache
  - add: a local storage wrapper that applies `InsertIfNotExists` to the in-memory storage and then returns a test error
  - add: `TestTTLGetReturnsWhatStorageHolds`, with the in-memory storage under the cache as in `TestTechnologyCompatibilityKit`, and these subtests:
    - a key written past the cache after a `TTLGet` miss is found, also after a refused `InsertIfNotExists` and a refused `CompareAndSwap` through the cache (the steps of the issue)
    - after a `TTLGet` miss, an insert through the cache that the storage applies and then returns an error is found
    - after a successful `CompareAndSwap` through the cache, a value written past the cache is returned instead of the value from that `CompareAndSwap`
  - update: in `TestCacheMissingKeyVsEmptyValue`, the `TTLGet` subtests:
    - "missing key is always cached" becomes "missing key is read from the storage each time" and expects two storage reads
    - "no Put() before - values not cached because no TTL info" becomes "no Put() before - values read from the storage each time", with the same expectations
    - "Put() before - values cached" becomes "Put() before - values read from the storage", and its subtests expect one storage read each, because `TTLGet` no longer returns values that `Put` cached
  - Keep `TestRaceCondition_GetVsInsertIfNotExists` unchanged: it guards that a successful insert keeps its value in the cache for `Get`
  - Run `go test ./pkg/istoragecache/... -count=1` and confirm that the new tests fail before the change of `impl.go`

- [x] update: [istoragecache/impl.go](../../../../../pkg/istoragecache/impl.go)
  - update: `TTLGet` returns the result of the storage without a cache lookup and without caching "not found"; a comment states that a cached TTL value cannot stay correct under concurrent writes of one key in this VVM or writes of other VVMs
  - Run `go test ./pkg/istoragecache/... -race -count=1` and `golangci-lint run ./pkg/istoragecache/...`
