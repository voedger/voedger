# Context subsystem architecture: Application TTL storage

## Overview

Application TTL Storage provides a per-application key-value storage mechanism with automatic expiration (TTL - Time-To-Live) capabilities. It is designed for storing temporary data that should automatically expire after a specified duration, such as device authorization codes, temporary tokens, and other transient application state.

Key characteristics:

- Workspace-agnostic storage (application-level isolation)
- Automatic expiration with TTL support
- Atomic operations (InsertIfNotExists, CompareAndSwap, CompareAndDelete)
- Accessible via `IAppStructs.AppTTLStorage()` method

## Architecture

### Component hierarchy

```text
Application Layer (air.ACDeviceAuthorizationRequest, etc.)
    |
    v
IAppStructs (pkg/istructs)
    |
    +-- IAppTTLStorage
    |
    v
implAppTTLStorage (pkg/vvm/storage)
    |
    v
ISysVvmStorage (pkg/vvm/storage)
    |
    v
cachedAppStorage (pkg/istoragecache) - LRU cache layer
    |
    v
IAppStorage (pkg/istorage) - sys/vvm application storage
    |
    v
Storage Backends
    +-- Cassandra/ScyllaDB (atomic LWT, server-side TTL)
    +-- BBolt (manual TTL check on read)
    +-- In-Memory (manual TTL check on read)
    +-- DynamoDB (server-side TTL)
```

Note: ISysVvmStorage is obtained from `iAppStorageProvider.AppStorage(istructs.AppQName_sys_vvm)` which returns a cached IAppStorage instance wrapping the underlying backend.

### Key components

Feature components:

- [IAppTTLStorage: interface](../../../../pkg/istructs/interface.go)
  - Application-level TTL storage interface with TTLGet, InsertIfNotExists, CompareAndSwap, CompareAndDelete methods
  - Method on IAppStructs: `AppTTLStorage() IAppTTLStorage`

- [implAppTTLStorage: struct](../../../../pkg/vvm/storage/impl_appttl.go)
  - Implements IAppTTLStorage by wrapping ISysVvmStorage
  - Prepends app-specific prefix to partition key: `[pKeyPrefix_AppTTL][ClusterAppID]`
  - Uses user key as clustering columns

External components:

- [ISysVvmStorage: interface](../../../../pkg/vvm/storage/interface.go)
  - Low-level VVM storage interface with TTL support
  - Used by: implAppTTLStorage, implIElectionsTTLStorage, implVVMSeqStorageAdapter

- [cachedAppStorage: struct](../../../../pkg/istoragecache/impl.go)
  - LRU cache layer wrapping IAppStorage
  - TTLGet reads the backend on every call, see [TTLGet and the cache](#ttlget-and-the-cache); the cache serves Get and GetBatch
  - Used by: ISysVvmStorage (as IAppStorage for sys/vvm)

- [IAppStorage: interface](../../../../pkg/istorage/interface.go)
  - Storage backend interface
  - Used by: cachedAppStorage (underlying storage)

### TTLGet and the cache

TTLGet reads the backend each time. This is also necessary when only one VVM uses the storage.

In one VVM, the value in the cache can be different from the value in the backend in the conditions that follow.

#### Two write operations on one key at almost the same time

Two CompareAndSwap operations change the same key at almost the same time. The first operation changes the value from a to b, and the second operation changes it from b to c. Each operation writes its value to the cache after the backend operation is complete. If the first operation stops for a short time before it writes to the cache, the cache receives c and then b. The backend contains c, but TTLGet from the cache gives b until the expiry time.

If each successful operation removes the key from the cache and does not write its value, the cache does not keep b. But then a condition similar to the next condition also occurs with successful operations. TTLGet does not find the key in the backend. Then InsertIfNotExists writes the key to the backend and removes the key from the cache. Then TTLGet writes "not found" to the cache, and this result has no expiry time. To prevent this, the cache layer writes the value of a successful operation to the cache, and TTLGet does not replace this value with "not found".

#### A read operation and a write operation with an error at the same time

TTLGet does not find the key in the backend. Before TTLGet writes "not found" to the cache, a write operation for the same key starts. The backend writes the key, but the write operation gives an error, for example a timeout. The cache layer does not change the cache after an error. Then TTLGet writes "not found" to the cache. The backend contains the key, but TTLGet from the cache gives "not found" and the cache keeps this result with no expiry time.

If the cache layer removes the key because of the error, it removes the key before TTLGet writes "not found" to the cache. A TTLGet that reads the backend before a write operation can write to the cache after all the steps of that write operation. Because of this, if the cache layer removes the key at a different time, this condition continues to occur.

#### Expiry time

The cache layer calculates the expiry time of a value from the VVM clock, after the backend operation is complete. The backend calculates the expiry time from the time of the write operation, with the backend clock. Because of this, the expiry time in the cache is different from the expiry time in the backend. The difference is the time of the backend operation and the difference between the two clocks. TTLGet from the cache can give a value after its expiry time in the backend. TTLGet from the cache can also give "not found" for a value that the backend contains.

#### More than one VVM

If more than one VVM uses the storage, the write operations of the other VVMs do not change the cache of this VVM. Because of this, each value in the cache can be incorrect.

#### A correct cache for TTLGet

To keep TTLGet from the cache correct in these conditions, the cache layer must have these items:

- A lock for each key during the backend operation, or a version for each key
- The expiry time from the backend

These items are not necessary when TTLGet reads the backend. Each TTLGet causes one read operation in the backend.

## Key data models

### IAppTTLStorage interface

```go
type IAppTTLStorage interface {
    // TTLGet retrieves value by key considering its TTL
    // Returns: value, exists, error
    // Errors: ErrKeyEmpty, ErrKeyTooLong
    TTLGet(key string) (value string, ok bool, err error)

    // InsertIfNotExists inserts only if key doesn't exist
    // Returns: true if inserted, false if key already exists
    // Errors: ErrKeyEmpty, ErrKeyTooLong, ErrValueTooLong, ErrInvalidTTL
    InsertIfNotExists(key, value string, ttlSeconds int) (ok bool, err error)

    // CompareAndSwap performs atomic update with TTL reset
    // Returns: true if swapped, false if current value != expectedValue
    // Errors: ErrKeyEmpty, ErrKeyTooLong, ErrValueTooLong, ErrInvalidTTL
    CompareAndSwap(key, expectedValue, newValue string, ttlSeconds int) (ok bool, err error)

    // CompareAndDelete performs atomic deletion with value verification
    // Returns: true if deleted, false if current value != expectedValue
    // Errors: ErrKeyEmpty, ErrKeyTooLong, ErrValueTooLong
    CompareAndDelete(key, expectedValue string) (ok bool, err error)
}
```

### Storage key structure

**Partition key (8 bytes):**

```text
[0-3]    uint32   pKeyPrefix_AppTTL (constant = 4)
[4-7]    uint32   ClusterAppID (application identifier)
```

**Clustering columns (variable length):**

```text
[0...]   string   User-provided key (UTF-8 bytes)
```

**Value (variable length):**

```text
[0...]   string   User-provided value (UTF-8 bytes)
```

### Key prefix constants

```go
// pkg/vvm/storage/consts.go
const (
    pKeyPrefix_null           pKeyPrefix = iota // 0
    pKeyPrefix_VVMLeader                        // 1 - Elections
    pKeyPrefix_SeqStorage_Part                  // 2 - Sequencer partition
    pKeyPrefix_SeqStorage_WS                    // 3 - Sequencer workspace
    pKeyPrefix_AppTTL                           // 4 - Application TTL storage
)
```

## Key flows

### InsertIfNotExists flow

```mermaid
sequenceDiagram
    actor App as Application
    participant 🎯TTL as IAppTTLStorage
    participant 📦Impl as implAppTTLStorage
    participant 📦Sys as ISysVvmStorage
    participant ⚙️Store as IAppStorage

    App->>🎯TTL: InsertIfNotExists(key, value, ttl)
    🎯TTL->>📦Impl: InsertIfNotExists(key, value, ttl)
    📦Impl->>📦Impl: buildKeys(key)
    Note over 📦Impl: pKey = [4][ClusterAppID]<br/>cCols = []byte(key)
    📦Impl->>📦Sys: InsertIfNotExists(pKey, cCols, value, ttl)
    📦Sys->>⚙️Store: InsertIfNotExists(pKey, cCols, value, ttl)
    ⚙️Store-->>📦Sys: ok, err
    📦Sys-->>📦Impl: ok, err
    📦Impl-->>🎯TTL: ok, err
    🎯TTL-->>App: ok, err
```

### TTLGet flow

```mermaid
sequenceDiagram
    actor App as Application
    participant 🎯TTL as IAppTTLStorage
    participant 📦Impl as implAppTTLStorage
    participant 📦Sys as ISysVvmStorage
    participant ⚙️Store as IAppStorage

    App->>🎯TTL: TTLGet(key)
    🎯TTL->>📦Impl: TTLGet(key)
    📦Impl->>📦Impl: buildKeys(key)
    📦Impl->>📦Sys: TTLGet(pKey, cCols, &data)
    📦Sys->>⚙️Store: TTLGet(pKey, cCols, &data)
    Note over ⚙️Store: Checks TTL expiration
    ⚙️Store-->>📦Sys: ok, err
    📦Sys-->>📦Impl: ok, err
    📦Impl-->>🎯TTL: value, ok, err
    🎯TTL-->>App: value, ok, err
```

## Backend-specific behavior

### Atomicity guarantees

| Operation         | Scylla/Cassandra | BBolt                          | In-Memory      | DynamoDB                   |
| ----------------- | ---------------- | ------------------------------ | -------------- | -------------------------- |
| InsertIfNotExists | Atomic (LWT)     | Atomic (one write transaction) | Atomic (mutex) | Atomic (conditional write) |
| CompareAndSwap    | Atomic (LWT)     | Atomic (one write transaction) | Atomic (mutex) | Atomic (conditional write) |
| CompareAndDelete  | Atomic (LWT)     | Atomic (one write transaction) | Atomic (mutex) | Atomic (conditional write) |

Of the callers that race for one record, only one succeeds. The storage TCK checks this for each backend: 8 callers start the same operation on one record at the same time, and exactly one call gives `ok=true`.

**Scylla/Cassandra**: Uses Lightweight Transactions (LWT) with `IF NOT EXISTS` and `IF value = ?` clauses.

**BBolt**: Each operation finds the record and writes it in one `db.Update` transaction. BBolt runs one write transaction at a time, so a second operation on the record finds the result of the first one.

**In-Memory**: Uses mutex for thread-safety. Full atomicity guaranteed.

**DynamoDB**: Each operation is one `PutItem` or `DeleteItem` with a `ConditionExpression`, so DynamoDB checks the record and writes it in one step. If the condition is false, DynamoDB gives `ConditionalCheckFailedException`, and the operation gives `ok=false`. The condition compares `expire_at` with the VVM clock, as a read does: a record that has expired, but that DynamoDB has not deleted yet, counts as missing.

### DynamoDB read consistency

TTLGet reads the backend each time, see [TTLGet and the cache](#ttlget-and-the-cache). Because of this, TTLGet must find the value of each successful write, also a write that the same VVM did a short time before.

DynamoDB keeps each item in more than one replica. A write can be complete before each replica has it. A `GetItem` without `ConsistentRead` can read a replica that does not have the write yet. Then TTLGet gives the old value or "not found". A `GetItem` with `ConsistentRead` gives the result of each complete write, see [Read consistency](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/HowItWorks.ReadConsistency.html).

QueryTTL reads with the same `GetItem` as TTLGet. TTLRead reads with a `Query` that also sets `ConsistentRead`, so it also finds each successful write.

```mermaid
sequenceDiagram
    participant VVM
    participant Leader as DynamoDB leader replica
    participant Other as DynamoDB other replica

    VVM->>Leader: CompareAndSwap(key, "A", "B")<br/>write key = "B"
    Leader-->>VVM: done
    Note over VVM: ok=true
    Note over Other: Does not have "B" yet
    alt GetItem without ConsistentRead
        VVM->>Other: TTLGet(key)<br/>GetItem
        Other-->>VVM: "A"
        Note over VVM: TTLGet gives the old value
    else GetItem with ConsistentRead
        VVM->>Leader: TTLGet(key)<br/>GetItem, ConsistentRead
        Leader-->>VVM: "B"
        Note over VVM: TTLGet gives the value of the last write
    end
```

### TTL handling

| Backend          | TTL Mechanism                     | Cleanup                            |
| ---------------- | --------------------------------- | ---------------------------------- |
| Scylla/Cassandra | Server-side TTL                   | Automatic compaction               |
| BBolt            | Checked on read                   | Background goroutine cleanup       |
| In-Memory        | Checked on read                   | Not cleaned (memory leak in tests) |
| DynamoDB         | Server-side TTL + checked on read | Automatic (up to 48h delay)        |

## Wiring and integration

### Dependency injection

Application TTL storage is wired through the VVM dependency injection:

```text
provideIVVMAppTTLStorage (pkg/vvm/provide.go)
    |
    v
ISysVvmStorage (from sys/vvm IAppStorage)
    |
    +-- cachedAppStorage (pkg/istoragecache) - LRU cache layer
    |       |
    |       v
    |   IAppStorage (storage backend)
    |
    v
provideIAppStructsProvider (pkg/vvm/provide.go)
    |
    v
istructsmem.Provide (pkg/istructsmem/provide.go)
    |
    v
appStructsProviderType.sysVvmStorage field
    |
    v
newAppStructs creates implAppTTLStorage with ClusterAppID
    |
    v
appStructsType.AppTTLStorage() returns IAppTTLStorage
```

### Usage example

```go
// In a command processor or projector
appStructs := appParts.AppStructs()
ttlStorage := appStructs.AppTTLStorage()

// Store alpha code -> device code mapping (expires in 15 minutes)
ok, err := ttlStorage.InsertIfNotExists("alpha:ABC123", "device:XYZ789", 900)
if err != nil {
    return err
}
if !ok {
    // Key already exists
}

// Retrieve mapping
value, exists, err := ttlStorage.TTLGet("alpha:ABC123")
if err != nil {
    return err
}
if exists {
    // Use value
}

// Atomic update with new TTL
ok, err = ttlStorage.CompareAndSwap("alpha:ABC123", "device:XYZ789", "device:NEW123", 900)

// Atomic delete
ok, err = ttlStorage.CompareAndDelete("alpha:ABC123", "device:NEW123")
```

## Validation rules

### Key validation

- Key must not be empty
- Key maximum length: 1024 bytes (UTF-8 encoded)
- Key must contain only valid UTF-8 characters

### Value validation

- Value maximum length: 65536 bytes (64 KB, UTF-8 encoded)

### TTL validation

- TTL must be greater than 0 seconds
- TTL maximum: 31536000 seconds (365 days)

### Error handling

Validation errors are returned immediately without accessing storage. The following errors can be returned:

- `ErrKeyEmpty` - key is empty string
- `ErrKeyTooLong` - key exceeds 1024 bytes
- `ErrValueTooLong` - value exceeds 65536 bytes
- `ErrInvalidTTL` - ttlSeconds <= 0 or > 31536000

### Why explicit validation is necessary

The normal `IAppStorage` interface has no explicit validation for key/value sizes. Storage backends enforce their own limits at write time:

- Cassandra/Scylla enforces 65535 bytes (64 KB) limit for keys due to 2-byte length field in serialization format
- BBolt and In-Memory backends have no inherent size limits

`IAppTTLStorage` uses explicit validation for several reasons:

1. **Early error detection** - fail fast before network round-trip to storage
2. **Consistent behavior** - same limits across all backends regardless of their inherent capabilities
3. **Clear error messages** - application-level errors (`ErrKeyTooLong`) vs cryptic storage errors
4. **Conservative limits** - 1024 bytes for keys is practical for typical use cases (device codes, tokens) while staying well under Cassandra's 64 KB limit

## Limitations

1. **Partition overflow risk**: Each `[pKeyPrefix_AppTTL][ClusterAppID]` combination is a single partition. If too many keys are stored (>100K), consider bucket spreading.

2. **Memory leak in in-memory backend**: In-memory backend does not clean up expired records. Acceptable for tests, not for long-running processes.

3. **No range queries**: The interface only supports point lookups by exact key. No prefix scans or range queries.
