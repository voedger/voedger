# voedger: the storage cache answers what the storage holds after a write that failed or was refused

- URL: https://untill.atlassian.net/jira/browse/AIR-5561
- ID: AIR-5561
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Linked issues: [AIR-5539](https://untill.atlassian.net/browse/AIR-5539) (parent)

## Why

[untillpro/airs-bp3#2829](https://github.com/untillpro/airs-bp3/pull/2829): the printing queue of a location read keys of `IAppTTLStorage` as missing while the storage held them, as the review found ([a write that timed out](https://github.com/untillpro/airs-bp3/pull/2829#discussion_r4926260234), [a refused write](https://github.com/untillpro/airs-bp3/pull/2829#discussion_r4926559129)). A job number whose write timed out, though it was applied, stayed free, and each next insert of it was refused; a job of another request stayed missing, so that a POS could pass it; and the last number of a location could go back. Its tests did not see it at first, as they ran on a storage in memory with no cache.

The cause is in `pkg/istoragecache/impl.go`. `TTLGet` caches a key that it does not find, with no expiry: only the size of the cache evicts it. `InsertIfNotExists`, `CompareAndSwap`, and `CompareAndDelete` change the cache only when they succeed, so a write that returns an error though the storage applied it, or a write that is refused, leaves the entry stale. The cache is set after the storage, apart from its write, so that of two writes of one key at once it can keep the older value; this one is found by reading the code, not reproduced.

airs-bp3 works around it by `CompareAndSwap` of a value with itself, which the cache takes when it succeeds, and by one raise of the last number at a time per location; every next app that decides on such a read needs the same, which the code rule voedger-apps/CR-1 of air-design tells.

### Steps to reproduce

On voedger `fe6dc17bff2d`, the version of airs-bp3, in a test of Go, the code below:

1. Build an app storage behind the cache: `raw` from `provider.Provide(mem.Provide(iTime)).AppStorage(istructs.AppQName_test1_app1)`, and `cached` from `istoragecache.Provide(1<<20, p, imetrics.Provide(), "vvm", iTime)`, where `p` returns `raw`
2. `cached.TTLGet(pk, cc, &data)`: false, as there is no key yet
3. `raw.InsertIfNotExists(pk, cc, "job-a", 3600)`: true, as a write past this cache, by another VVM or one whose answer was lost
4. `raw.TTLGet`: true, but `cached.TTLGet`: false
5. `cached.InsertIfNotExists(pk, cc, "job-b", 3600)`: false, refused; `cached.TTLGet`: still false
6. `cached.CompareAndSwap(pk, cc, "job-b", "job-c", 3600)`: false; `cached.TTLGet`: still false
7. `cached.CompareAndSwap(pk, cc, "job-a", "job-a", 3600)`: true; only now `cached.TTLGet`: true, `job-a`

The same with a storage under the cache that applies `InsertIfNotExists` and then returns a timeout: after step 2, `cached.InsertIfNotExists` returns the error, `raw.TTLGet` is true, and `cached.TTLGet` is false.

```go
package cacherepro

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/goutils/timeu"
	"github.com/voedger/voedger/pkg/istorage"
	"github.com/voedger/voedger/pkg/istorage/mem"
	"github.com/voedger/voedger/pkg/istorage/provider"
	"github.com/voedger/voedger/pkg/istoragecache"
	"github.com/voedger/voedger/pkg/istructs"
	imetrics "github.com/voedger/voedger/pkg/metrics"
)

type oneStorage struct{ storage istorage.IAppStorage }

func (p oneStorage) AppStorage(appdef.AppQName) (istorage.IAppStorage, error) { return p.storage, nil }
func (p oneStorage) Prepare(any) error                                        { return nil }
func (p oneStorage) Run(context.Context)                                      {}
func (p oneStorage) Stop()                                                    {}

// TestCacheKeepsKeyMissing: the storage holds the key, written past the cache, as by a write applied though it
// failed, or by another process; the cache keeps answering missing
func TestCacheKeepsKeyMissing(t *testing.T) {
	require := require.New(t)
	iTime := timeu.NewITime()
	raw, err := provider.Provide(mem.Provide(iTime)).AppStorage(istructs.AppQName_test1_app1)
	require.NoError(err)
	cached, err := istoragecache.Provide(1<<20, oneStorage{raw}, imetrics.Provide(), "vvm", iTime).AppStorage(istructs.AppQName_test1_app1)
	require.NoError(err)
	pKey, cCols := []byte("pk"), []byte("PrintJob:1:1")
	data := []byte{}

	// 1. A read through the cache finds no key, and the cache keeps it as missing
	ok, err := cached.TTLGet(pKey, cCols, &data)
	require.NoError(err)
	require.False(ok)

	// 2. The key written to the storage, not through the cache
	ok, err = raw.InsertIfNotExists(pKey, cCols, []byte("job-a"), 3600)
	require.NoError(err)
	require.True(ok)

	// 3. The storage has it, the cache says missing
	ok, err = raw.TTLGet(pKey, cCols, &data)
	require.NoError(err)
	require.True(ok, "the storage holds the key")
	ok, err = cached.TTLGet(pKey, cCols, &data)
	require.NoError(err)
	t.Logf("TTLGet through the cache after the write: %v", ok)

	// 4. An insert through the cache is refused, and changes nothing in it
	ok, err = cached.InsertIfNotExists(pKey, cCols, []byte("job-b"), 3600)
	require.NoError(err)
	t.Logf("InsertIfNotExists through the cache: %v", ok)
	ok, err = cached.TTLGet(pKey, cCols, &data)
	require.NoError(err)
	t.Logf("TTLGet through the cache after the refused insert: %v", ok)

	// 5. A refused CompareAndSwap changes nothing either
	ok, err = cached.CompareAndSwap(pKey, cCols, []byte("job-b"), []byte("job-c"), 3600)
	require.NoError(err)
	t.Logf("CompareAndSwap with a wrong old value: %v", ok)
	ok, err = cached.TTLGet(pKey, cCols, &data)
	require.NoError(err)
	t.Logf("TTLGet through the cache after the refused swap: %v", ok)

	// 6. A CompareAndSwap of the value with itself succeeds, and only then the cache has the key
	ok, err = cached.CompareAndSwap(pKey, cCols, []byte("job-a"), []byte("job-a"), 3600)
	require.NoError(err)
	t.Logf("CompareAndSwap of the value with itself: %v", ok)
	ok, err = cached.TTLGet(pKey, cCols, &data)
	require.NoError(err)
	t.Logf("TTLGet through the cache after it: %v, %q", ok, data)
}
```

## What

- A case in the tests of `pkg/istoragecache`: after a write through the cache that is refused, or that returns an error though the storage applied it, `TTLGet` through the cache answers what the storage holds; it fails now, and passes after the change
- `pkg/istoragecache/impl.go` changed so that it passes; one way to try: a write of a key that fails or is refused deletes the key from the cache, so that the next `TTLGet` reads the storage
- Two writes of one key at once leave no older value in the cache, e.g. a write that succeeds deletes the key rather than sets it
- Decided too: whether a key not found stays in the cache with no expiry, as a key written by another VVM then stays missing in this one
- The version of voedger in airs-bp3 updated; then the workarounds of its printing queue, `isWritten`, `isLast`, `refreshLast`, and `lastLocks` of `packages/air/printqueue/`, can go, and the code rule voedger-apps/CR-1 and the issue voedger:I-1 of air-design with them
