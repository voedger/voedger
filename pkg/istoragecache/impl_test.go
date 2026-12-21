/*
 * Copyright (c) 2022-present unTill Pro, Ltd.
 */

package istoragecache

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/goutils/testingu"
	"github.com/voedger/voedger/pkg/goutils/timeu"
	"github.com/voedger/voedger/pkg/istorage"
	"github.com/voedger/voedger/pkg/istorage/mem"
	istorageimpl "github.com/voedger/voedger/pkg/istorage/provider"
	"github.com/voedger/voedger/pkg/istructs"
	imetrics "github.com/voedger/voedger/pkg/metrics"
)

const (
	testCacheSize = 1000
)

func TestBasicUsage(t *testing.T) {
	t.Run("Should put record to storage and cache after that use cache for read", func(t *testing.T) {
		require := require.New(t)
		times := 0
		ts := &testStorage{
			put: func(pKey []byte, cCols []byte, value []byte) (err error) {
				require.Equal([]byte("UK"), pKey)
				require.Equal([]byte("Article"), cCols)
				require.Equal([]byte("Cola"), value)
				return err
			},
			get: func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
				times++
				return ok, err
			},
		}
		tsp := &testStorageProvider{storage: ts}
		cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
		storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
		require.NoError(err)

		require.NoError(storage.Put([]byte("UK"), []byte("Article"), []byte("Cola")))

		_, err = storage.Get([]byte("UK"), []byte("Article"), &[]byte{})
		require.NoError(err)
		_, err = storage.Get([]byte("UK"), []byte("Article"), &[]byte{})
		require.NoError(err)

		require.Equal(0, times)
	})
	t.Run("Should put records to storage and cache after that use cache for read", func(t *testing.T) {
		require := require.New(t)
		times := 0
		ts := &testStorage{
			putBatch: func(items []istorage.BatchItem) (err error) {
				require.Len(items, 1)
				return err
			},
			get: func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
				times++
				return ok, err
			},
		}
		tsp := &testStorageProvider{storage: ts}
		cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
		storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
		require.NoError(err)

		require.NoError(storage.PutBatch([]istorage.BatchItem{{
			PKey:  []byte("UK"),
			CCols: []byte("Article"),
			Value: []byte("Cola"),
		}}))

		_, err = storage.Get([]byte("UK"), []byte("Article"), &[]byte{})
		require.NoError(err)
		_, err = storage.Get([]byte("UK"), []byte("Article"), &[]byte{})
		require.NoError(err)

		require.Equal(0, times)
	})
	t.Run("Should get record from storage after that put it to cache and use cache for read", func(t *testing.T) {
		require := require.New(t)
		times := 0
		ts := &testStorage{get: func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
			times++
			*data = append(*data, []byte("Cola")...)
			return true, nil
		}}
		data := make([]byte, 0, 100)
		tsp := &testStorageProvider{storage: ts}
		cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
		storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
		require.NoError(err)

		_, err = storage.Get([]byte("UK"), []byte("Article"), &data)
		require.NoError(err)
		require.Equal([]byte("Cola"), data)

		data = make([]byte, 0, 100)
		_, err = storage.Get([]byte("UK"), []byte("Article"), &data)
		require.NoError(err)
		require.Equal([]byte("Cola"), data)

		require.Equal(1, times)
	})
	t.Run("Should get batch from cache when at least one item from batch is not in the cache then complete batch re-read from underlying storage after that put batch to cache and use cache for read", func(t *testing.T) {
		require := require.New(t)
		ts := &testStorage{
			put: func(pKey []byte, cCols []byte, value []byte) (err error) { return err },
			getBatch: func(pKey []byte, items []istorage.GetBatchItem) (err error) {
				*items[0].Data = append((*items[0].Data)[0:0], []byte("Cola")...)
				items[0].Ok = true
				items[1].Ok = false
				*items[2].Data = append((*items[2].Data)[0:0], []byte("Napkin")...)
				items[2].Ok = true
				return err
			},
		}
		data := make([]byte, 0, 100)
		tsp := &testStorageProvider{storage: ts}
		cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
		storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
		require.NoError(err)
		require.NoError(storage.Put([]byte("NL"), []byte("Beverage"), []byte("Cola")))
		items := []istorage.GetBatchItem{
			{
				CCols: []byte("Beverage"),
				Data:  &[]byte{},
			},
			{
				CCols: []byte("Food"),
				Data:  &[]byte{},
			},
			{
				CCols: []byte("Misc"),
				Data:  &[]byte{},
			},
		}

		require.NoError(storage.GetBatch([]byte("NL"), items))

		require.Equal([]byte("Cola"), *items[0].Data)
		require.Empty(items[1].Data)
		require.Equal([]byte("Napkin"), *items[2].Data)

		_, err = storage.Get([]byte("NL"), items[0].CCols, &data)
		require.NoError(err)
		require.Equal([]byte("Cola"), data)
		_, err = storage.Get([]byte("NL"), items[2].CCols, &data)
		require.NoError(err)
		require.Equal([]byte("Napkin"), data)
	})

	t.Run("error on app storage get error", func(t *testing.T) {
		testErr := errors.New("test error")
		tsp := &testStorageProvider{appStorageGetError: testErr}
		cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
		storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
		require.ErrorIs(t, err, testErr)
		require.Nil(t, storage)
	})
}

func TestAppStorage_Put(t *testing.T) {
	require := require.New(t)
	testErr := errors.New("test error")
	ts := &testStorage{
		put: func(pKey []byte, cCols []byte, value []byte) (err error) {
			return testErr
		},
		get: func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
			return false, err
		},
	}
	tsp := &testStorageProvider{storage: ts}
	cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
	storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
	require.NoError(err)

	err = storage.Put([]byte("UK"), []byte("Article"), []byte("Cola"))

	require.ErrorIs(err, testErr)

	ok, err := storage.Get([]byte("UK"), []byte("Article"), &[]byte{})

	require.False(ok)
	require.NoError(err)
}

func TestAppStorage_PutBatch(t *testing.T) {
	require := require.New(t)
	testErr := errors.New("test error")
	ts := &testStorage{
		putBatch: func(items []istorage.BatchItem) (err error) {
			return testErr
		},
		get: func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
			return false, err
		},
	}
	tsp := &testStorageProvider{storage: ts}
	cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
	storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
	require.NoError(err)

	err = storage.PutBatch([]istorage.BatchItem{{
		PKey:  []byte("UK"),
		CCols: []byte("Article"),
		Value: []byte("Cola"),
	}})

	require.ErrorIs(err, testErr)

	ok, err := storage.Get([]byte("UK"), []byte("Article"), &[]byte{})

	require.False(ok)
	require.NoError(err)
}

func TestAppStorage_Get(t *testing.T) {
	require := require.New(t)
	testErr := errors.New("test error")
	ts := &testStorage{get: func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
		return false, testErr
	}}
	tsp := &testStorageProvider{storage: ts}
	cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
	storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
	require.NoError(err)

	ok, err := storage.Get([]byte("UK"), []byte("Article"), &[]byte{})

	require.False(ok)
	require.ErrorIs(err, testErr)
}

func TestAppStorage_GetBatch(t *testing.T) {
	t.Run("Should handle error", func(t *testing.T) {
		require := require.New(t)
		testErr := errors.New("test error")
		ts := &testStorage{getBatch: func(pKey []byte, items []istorage.GetBatchItem) (err error) {
			return testErr
		}}
		tsp := &testStorageProvider{storage: ts}
		cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
		storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
		require.NoError(err)

		err = storage.GetBatch([]byte("UK"), []istorage.GetBatchItem{{
			CCols: []byte("Article"),
			Data:  &[]byte{},
		}})

		require.ErrorIs(err, testErr)
	})

}

func TestTechnologyCompatibilityKit(t *testing.T) {
	asf := mem.Provide(testingu.MockTime)
	asp := istorageimpl.Provide(asf)
	cachingStorageProvider := Provide(testCacheSize, asp, imetrics.Provide(), "vvm", asf.Time())
	storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
	require.NoError(t, err)
	istorage.TechnologyCompatibilityKit_Storage(t, storage, asf.Time())
}

func TestCacheNils(t *testing.T) {
	require := require.New(t)
	dbQueriedTimes := 0
	ts := &testStorage{
		get: func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
			dbQueriedTimes++
			return false, err
		},
		getBatch: func(pKey []byte, items []istorage.GetBatchItem) (err error) {
			items[0].Ok = true
			*items[0].Data = []byte{1}
			items[1].Ok = false
			dbQueriedTimes++
			return nil
		},
	}
	tsp := &testStorageProvider{storage: ts}
	cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
	storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
	require.NoError(err)

	t.Run("Get()", func(t *testing.T) {
		dbQueriedTimes = 0
		// first Get() call -> no data for the key -> missing key state is cached
		data := make([]byte, 0, 100)
		require.Equal(0, dbQueriedTimes)
		ok, err := storage.Get([]byte("missing"), []byte("missing"), &data)
		require.NoError(err)
		require.False(ok)
		require.Equal(1, dbQueriedTimes)

		// second Get() call by missing key -> missing key state should be taken from the cache, db should not be queried
		ok, err = storage.Get([]byte("missing"), []byte("missing"), &data)
		require.NoError(err)
		require.False(ok)
		require.Equal(1, dbQueriedTimes)
	})

	t.Run("GetBatch()", func(t *testing.T) {
		dbQueriedTimes = 0
		batch := []istorage.GetBatchItem{
			{
				CCols: []byte("Beverage"),
				Data:  &[]byte{},
			},
			{
				CCols: []byte("missing"),
				Data:  &[]byte{},
			},
		}
		// 1st call -> no data in the cache, db should be queried, missing key state should be cached
		require.NoError(storage.GetBatch([]byte("UK"), batch))
		require.True(batch[0].Ok)
		require.False(batch[1].Ok)
		require.Equal(1, dbQueriedTimes)

		// 2st call -> no data in the cache, db should be queried, missing key state should be cached
		require.NoError(storage.GetBatch([]byte("UK"), batch))
		require.True(batch[0].Ok)
		require.False(batch[1].Ok)
		require.Equal(1, dbQueriedTimes)
	})
}

func TestCacheMissingKeyVsEmptyValue(t *testing.T) {
	t.Run("Get returns ok=false for missing key, ok=true for empty value", func(t *testing.T) {
		require := require.New(t)
		getCalls := 0
		ts := &testStorage{
			get: func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
				getCalls++
				if string(cCols) == "missing" {
					return false, nil
				}
				if string(cCols) == "empty" {
					*data = []byte{}
					return true, nil
				}
				*data = []byte{1, 2, 3}
				return true, nil
			},
		}
		tsp := &testStorageProvider{storage: ts}
		cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
		storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
		require.NoError(err)

		data := make([]byte, 0, 100)

		t.Run("missing key", func(t *testing.T) {
			getCalls = 0
			data = data[:0]

			ok, err := storage.Get([]byte("pk"), []byte("missing"), &data)
			require.NoError(err)
			require.False(ok)
			require.Equal(1, getCalls)

			ok, err = storage.Get([]byte("pk"), []byte("missing"), &data)
			require.NoError(err)
			require.False(ok)
			require.Equal(1, getCalls, "should be taken from cache")
		})

		t.Run("empty value", func(t *testing.T) {
			getCalls = 0
			data = data[:0]

			ok, err := storage.Get([]byte("pk"), []byte("empty"), &data)
			require.NoError(err)
			require.True(ok)
			require.Empty(data)
			require.Equal(1, getCalls)

			ok, err = storage.Get([]byte("pk"), []byte("empty"), &data)
			require.NoError(err)
			require.True(ok)
			require.Empty(data)
			require.Equal(1, getCalls, "should be taken from cache")
		})

		t.Run("with data", func(t *testing.T) {
			getCalls = 0
			data = data[:0]

			ok, err := storage.Get([]byte("pk"), []byte("data"), &data)
			require.NoError(err)
			require.True(ok)
			require.Equal([]byte{1, 2, 3}, data)
			require.Equal(1, getCalls)

			ok, err = storage.Get([]byte("pk"), []byte("data"), &data)
			require.NoError(err)
			require.True(ok)
			require.Equal([]byte{1, 2, 3}, data)
			require.Equal(1, getCalls, "should be taken from cache")
		})
	})

	t.Run("GetBatch handles missing key vs empty value", func(t *testing.T) {
		require := require.New(t)
		ts := &testStorage{
			getBatch: func(pKey []byte, items []istorage.GetBatchItem) (err error) {
				for i := range items {
					if string(items[i].CCols) == "missing" {
						items[i].Ok = false
					} else if string(items[i].CCols) == "empty" {
						*items[i].Data = []byte{}
						items[i].Ok = true
					} else {
						*items[i].Data = []byte{1, 2, 3}
						items[i].Ok = true
					}
				}
				return nil
			},
		}
		tsp := &testStorageProvider{storage: ts}
		cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
		storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
		require.NoError(err)

		batch := []istorage.GetBatchItem{
			{CCols: []byte("missing"), Data: &[]byte{}},
			{CCols: []byte("empty"), Data: &[]byte{}},
			{CCols: []byte("data"), Data: &[]byte{}},
		}
		require.NoError(storage.GetBatch([]byte("pk"), batch))
		require.False(batch[0].Ok)
		require.True(batch[1].Ok)
		require.Empty(*batch[1].Data)
		require.True(batch[2].Ok)
		require.Equal([]byte{1, 2, 3}, *batch[2].Data)
	})

	t.Run("TTLGet returns ok=false for missing key, ok=true for empty value", func(t *testing.T) {
		require := require.New(t)
		ttlGetCalls := 0
		ts := &testStorage{
			ttlGet: func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
				ttlGetCalls++
				key := string(cCols)
				if key == "missing" {
					return false, nil
				}
				if key == "empty" || key == "empty-no-put" || key == "empty-with-put" {
					*data = []byte{}
					return true, nil
				}
				*data = []byte{1, 2, 3}
				return true, nil
			},
			put: func(pKey []byte, cCols []byte, value []byte) (err error) { return nil },
		}
		tsp := &testStorageProvider{storage: ts}
		cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
		storage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
		require.NoError(err)

		data := make([]byte, 0, 100)

		t.Run("missing key is read from the storage each time", func(t *testing.T) {
			ttlGetCalls = 0
			data = data[:0]

			ok, err := storage.TTLGet([]byte("pk"), []byte("missing"), &data)
			require.NoError(err)
			require.False(ok)
			require.Equal(1, ttlGetCalls)

			ok, err = storage.TTLGet([]byte("pk"), []byte("missing"), &data)
			require.NoError(err)
			require.False(ok)
			require.Equal(2, ttlGetCalls, "a missing key must not be cached")
		})

		t.Run("no Put() before - values read from the storage each time", func(t *testing.T) {
			t.Run("empty value", func(t *testing.T) {
				ttlGetCalls = 0
				data = data[:0]

				ok, err := storage.TTLGet([]byte("pk"), []byte("empty-no-put"), &data)
				require.NoError(err)
				require.True(ok)
				require.Empty(data)
				require.Equal(1, ttlGetCalls)

				ok, err = storage.TTLGet([]byte("pk"), []byte("empty-no-put"), &data)
				require.NoError(err)
				require.True(ok)
				require.Empty(data)
				require.Equal(2, ttlGetCalls, "a found value must not be cached")
			})

			t.Run("with data", func(t *testing.T) {
				ttlGetCalls = 0
				data = data[:0]

				ok, err := storage.TTLGet([]byte("pk"), []byte("data-no-put"), &data)
				require.NoError(err)
				require.True(ok)
				require.Equal([]byte{1, 2, 3}, data)
				require.Equal(1, ttlGetCalls)

				ok, err = storage.TTLGet([]byte("pk"), []byte("data-no-put"), &data)
				require.NoError(err)
				require.True(ok)
				require.Equal([]byte{1, 2, 3}, data)
				require.Equal(2, ttlGetCalls, "a found value must not be cached")
			})
		})

		t.Run("Put() before - values read from the storage", func(t *testing.T) {
			require.NoError(storage.Put([]byte("pk"), []byte("empty-with-put"), []byte{}))
			require.NoError(storage.Put([]byte("pk"), []byte("data-with-put"), []byte{1, 2, 3}))

			t.Run("empty value", func(t *testing.T) {
				ttlGetCalls = 0
				data = data[:0]

				ok, err := storage.TTLGet([]byte("pk"), []byte("empty-with-put"), &data)
				require.NoError(err)
				require.True(ok)
				require.Empty(data)
				require.Equal(1, ttlGetCalls, "the value cached by Put() must not be used")
			})

			t.Run("with data", func(t *testing.T) {
				ttlGetCalls = 0
				data = data[:0]

				ok, err := storage.TTLGet([]byte("pk"), []byte("data-with-put"), &data)
				require.NoError(err)
				require.True(ok)
				require.Equal([]byte{1, 2, 3}, data)
				require.Equal(1, ttlGetCalls, "the value cached by Put() must not be used")
			})
		})
	})
}

// Simulates a race where mockTS.get() blocks inside storage.Get()
// while cachedStorage.InsertIfNotExists writes valid data to the cache, then resumes and reports "not found".
// Verifies that the cache still contains and returns the valid data (not a stale nil) on subsequent Get() calls.
func TestRaceCondition_GetVsInsertIfNotExists(t *testing.T) {
	require := require.New(t)

	getStarted := make(chan struct{})
	insertDone := make(chan struct{})

	pKey := []byte("pk")
	cCols := []byte("cc")
	value := []byte("valid-data")

	mockTS := &testStorage{
		get: func(_ []byte, _ []byte, _ *[]byte) (ok bool, err error) {
			close(getStarted)
			<-insertDone
			return false, nil
		},
		insertIfNotExists: func(_ []byte, _ []byte, _ []byte, _ int) (ok bool, err error) {
			return true, nil
		},
	}

	tsp := &testStorageProvider{storage: mockTS}
	cachingStorageProvider := Provide(testCacheSize, tsp, imetrics.Provide(), "vvm", timeu.NewITime())
	cachedStorage, err := cachingStorageProvider.AppStorage(istructs.AppQName_test1_app1)
	require.NoError(err)

	getDone := make(chan struct{})
	go func() {
		defer close(getDone)
		data := make([]byte, 0)
		_, _ = cachedStorage.Get(pKey, cCols, &data)
	}()

	<-getStarted

	ok, err := cachedStorage.InsertIfNotExists(pKey, cCols, value, 0)
	require.NoError(err)
	require.True(ok)

	close(insertDone)
	<-getDone

	data := make([]byte, 0)
	ok, err = cachedStorage.Get(pKey, cCols, &data)
	require.NoError(err)
	require.True(ok, "stale nil in cache: Get() after InsertIfNotExists() returned false")
	require.Equal(value, data)
}

// The storage under the cache can hold a key that the cache does not know: another VVM writes it,
// or a write through the cache is applied by the storage but returns an error
func TestTTLGetReturnsWhatStorageHolds(t *testing.T) {
	require := require.New(t)

	t.Run("key written past the cache after a miss is found, also after refused writes through the cache", func(t *testing.T) {
		memStorage := newMemStorage(require)
		cached := newCacheOver(require, memStorage)
		requireRead(require, cached.TTLGet, nil)

		ok, err := memStorage.InsertIfNotExists(testPKey, testCCols, []byte("job-a"), testTTLSeconds)
		require.NoError(err)
		require.True(ok)
		requireRead(require, cached.TTLGet, []byte("job-a"))

		ok, err = cached.InsertIfNotExists(testPKey, testCCols, []byte("job-b"), testTTLSeconds)
		require.NoError(err)
		require.False(ok)
		requireRead(require, cached.TTLGet, []byte("job-a"))

		ok, err = cached.CompareAndSwap(testPKey, testCCols, []byte("job-b"), []byte("job-c"), testTTLSeconds)
		require.NoError(err)
		require.False(ok)
		requireRead(require, cached.TTLGet, []byte("job-a"))
	})

	t.Run("key written by a write through the cache that returns an error is found", func(t *testing.T) {
		cached := newCacheOver(require, writeThenFailStorage{newMemStorage(require)})
		requireRead(require, cached.TTLGet, nil)

		_, err := cached.InsertIfNotExists(testPKey, testCCols, []byte("job-a"), testTTLSeconds)
		require.ErrorIs(err, errWriteThenFail)
		requireRead(require, cached.TTLGet, []byte("job-a"))
	})

	t.Run("value written past the cache after a successful CompareAndSwap through the cache is found", func(t *testing.T) {
		memStorage := newMemStorage(require)
		cached := newCacheOver(require, memStorage)
		ok, err := cached.InsertIfNotExists(testPKey, testCCols, []byte("job-a"), testTTLSeconds)
		require.NoError(err)
		require.True(ok)
		ok, err = cached.CompareAndSwap(testPKey, testCCols, []byte("job-a"), []byte("job-b"), testTTLSeconds)
		require.NoError(err)
		require.True(ok)

		// as by a concurrent write in this VVM whose cache update comes first, or by another VVM
		ok, err = memStorage.CompareAndSwap(testPKey, testCCols, []byte("job-b"), []byte("job-c"), testTTLSeconds)
		require.NoError(err)
		require.True(ok)
		requireRead(require, cached.TTLGet, []byte("job-c"))
	})
}

func TestGetAfterFailedOrRefusedWrite(t *testing.T) {
	require := require.New(t)

	// The storage applies the write and then returns an error, so the state before the write, cached by Get, is stale
	t.Run("write that returns an error", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			before []byte // nil: no key
			write  func(storage istorage.IAppStorage) error
			after  []byte // nil: no key
		}{
			{
				name:   "Put",
				before: []byte("old"),
				write: func(storage istorage.IAppStorage) error {
					return storage.Put(testPKey, testCCols, []byte("new"))
				},
				after: []byte("new"),
			},
			{
				name:   "PutBatch",
				before: []byte("old"),
				write: func(storage istorage.IAppStorage) error {
					return storage.PutBatch([]istorage.BatchItem{{PKey: testPKey, CCols: testCCols, Value: []byte("new")}})
				},
				after: []byte("new"),
			},
			{
				name: "InsertIfNotExists",
				write: func(storage istorage.IAppStorage) error {
					_, err := storage.InsertIfNotExists(testPKey, testCCols, []byte("new"), 0)
					return err
				},
				after: []byte("new"),
			},
			{
				name:   "CompareAndSwap",
				before: []byte("old"),
				write: func(storage istorage.IAppStorage) error {
					_, err := storage.CompareAndSwap(testPKey, testCCols, []byte("old"), []byte("new"), 0)
					return err
				},
				after: []byte("new"),
			},
			{
				name:   "CompareAndDelete",
				before: []byte("old"),
				write: func(storage istorage.IAppStorage) error {
					_, err := storage.CompareAndDelete(testPKey, testCCols, []byte("old"))
					return err
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				memStorage := newMemStorage(require)
				if tc.before != nil {
					require.NoError(memStorage.Put(testPKey, testCCols, tc.before))
				}
				cached := newCacheOver(require, writeThenFailStorage{memStorage})
				requireRead(require, cached.Get, tc.before)

				require.ErrorIs(tc.write(cached), errWriteThenFail)
				requireRead(require, cached.Get, tc.after)
			})
		}
	})

	// The key is written past the cache after Get caches "not found", so the conditional write through the cache is refused
	t.Run("refused conditional write", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			write func(storage istorage.IAppStorage) (ok bool, err error)
		}{
			{
				name: "InsertIfNotExists",
				write: func(storage istorage.IAppStorage) (bool, error) {
					return storage.InsertIfNotExists(testPKey, testCCols, []byte("new"), 0)
				},
			},
			{
				name: "CompareAndSwap",
				write: func(storage istorage.IAppStorage) (bool, error) {
					return storage.CompareAndSwap(testPKey, testCCols, []byte("other"), []byte("new"), 0)
				},
			},
			{
				name: "CompareAndDelete",
				write: func(storage istorage.IAppStorage) (bool, error) {
					return storage.CompareAndDelete(testPKey, testCCols, []byte("other"))
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				memStorage := newMemStorage(require)
				cached := newCacheOver(require, memStorage)
				requireRead(require, cached.Get, nil)
				require.NoError(memStorage.Put(testPKey, testCCols, []byte("stored")))

				ok, err := tc.write(cached)
				require.NoError(err)
				require.False(ok)
				requireRead(require, cached.Get, []byte("stored"))
			})
		}
	})
}

func TestMakeKeys(t *testing.T) {
	require := require.New(t)
	require.Equal([]byte{1, 2, 3, 4, 5, 6}, makeKey([]byte{1, 2, 3}, []byte{4, 5, 6}))
}

var (
	testPKey  = []byte("pk")
	testCCols = []byte("cc")

	errWriteThenFail = errors.New("write applied by the storage, then failed")
)

const testTTLSeconds = 3600

func newMemStorage(require *require.Assertions) istorage.IAppStorage {
	storage, err := istorageimpl.Provide(mem.Provide(testingu.MockTime)).AppStorage(istructs.AppQName_test1_app1)
	require.NoError(err)
	return storage
}

func newCacheOver(require *require.Assertions, storage istorage.IAppStorage) istorage.IAppStorage {
	cached, err := Provide(testCacheSize, &testStorageProvider{storage: storage}, imetrics.Provide(), "vvm", testingu.MockTime).
		AppStorage(istructs.AppQName_test1_app1)
	require.NoError(err)
	return cached
}

// requireRead checks that read finds the test key with the expected value, or does not find it if expected is nil
func requireRead(require *require.Assertions, read func(pKey []byte, cCols []byte, data *[]byte) (bool, error), expected []byte) {
	data := []byte{}
	ok, err := read(testPKey, testCCols, &data)
	require.NoError(err)
	if expected == nil {
		require.False(ok, "the key must not be found")
		return
	}
	require.True(ok, "the key must be found")
	require.Equal(expected, data)
}

// writeThenFailStorage applies each write to the wrapped storage and then returns errWriteThenFail,
// as a storage whose answer to an applied write is lost, e.g. by a timeout
type writeThenFailStorage struct {
	istorage.IAppStorage
}

func (s writeThenFailStorage) Put(pKey []byte, cCols []byte, value []byte) error {
	if err := s.IAppStorage.Put(pKey, cCols, value); err != nil {
		return err
	}
	return errWriteThenFail
}

func (s writeThenFailStorage) PutBatch(items []istorage.BatchItem) error {
	if err := s.IAppStorage.PutBatch(items); err != nil {
		return err
	}
	return errWriteThenFail
}

func (s writeThenFailStorage) InsertIfNotExists(pKey []byte, cCols []byte, value []byte, ttlSeconds int) (bool, error) {
	if _, err := s.IAppStorage.InsertIfNotExists(pKey, cCols, value, ttlSeconds); err != nil {
		return false, err
	}
	return false, errWriteThenFail
}

func (s writeThenFailStorage) CompareAndSwap(pKey []byte, cCols []byte, oldValue, newValue []byte, ttlSeconds int) (bool, error) {
	if _, err := s.IAppStorage.CompareAndSwap(pKey, cCols, oldValue, newValue, ttlSeconds); err != nil {
		return false, err
	}
	return false, errWriteThenFail
}

func (s writeThenFailStorage) CompareAndDelete(pKey []byte, cCols []byte, expectedValue []byte) (bool, error) {
	if _, err := s.IAppStorage.CompareAndDelete(pKey, cCols, expectedValue); err != nil {
		return false, err
	}
	return false, errWriteThenFail
}

type testStorageProvider struct {
	storage            istorage.IAppStorage
	appStorageGetError error
}

func (sp *testStorageProvider) Prepare(_ any) error { return nil }

func (sp *testStorageProvider) Run(_ context.Context) {}

func (sp *testStorageProvider) Stop() {}

func (sp *testStorageProvider) AppStorage(appdef.AppQName) (istorage.IAppStorage, error) {
	if sp.appStorageGetError != nil {
		return nil, sp.appStorageGetError
	}
	return sp.storage, nil
}

func (sp *testStorageProvider) Init(appQName appdef.AppQName) error {
	return nil
}

type testStorage struct {
	insertIfNotExists func(pKey []byte, cCols []byte, value []byte, ttlSeconds int) (ok bool, err error)
	compareAndSwap    func(pKey []byte, cCols []byte, oldValue, newValue []byte, ttlSeconds int) (ok bool, err error)
	compareAndDelete  func(pKey []byte, cCols []byte, expectedValue []byte) (ok bool, err error)
	ttlGet            func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error)
	ttlRead           func(ctx context.Context, pKey []byte, startCCols, finishCCols []byte, cb istorage.ReadCallback) (err error)
	queryTTL          func(pKey []byte, cCols []byte) (ttlInSeconds int, ok bool, err error)
	put               func(pKey []byte, cCols []byte, value []byte) (err error)
	putBatch          func(items []istorage.BatchItem) (err error)
	get               func(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error)
	getBatch          func(pKey []byte, items []istorage.GetBatchItem) (err error)
}

func (s *testStorage) InsertIfNotExists(pKey []byte, cCols []byte, value []byte, ttlSeconds int) (ok bool, err error) {
	return s.insertIfNotExists(pKey, cCols, value, ttlSeconds)
}

func (s *testStorage) CompareAndSwap(pKey []byte, cCols []byte, oldValue, newValue []byte, ttlSeconds int) (ok bool, err error) {
	return s.compareAndSwap(pKey, cCols, oldValue, newValue, ttlSeconds)
}

func (s *testStorage) CompareAndDelete(pKey []byte, cCols []byte, expectedValue []byte) (ok bool, err error) {
	return s.compareAndDelete(pKey, cCols, expectedValue)
}

func (s *testStorage) TTLGet(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
	return s.ttlGet(pKey, cCols, data)
}

func (s *testStorage) TTLRead(ctx context.Context, pKey []byte, startCCols, finishCCols []byte, cb istorage.ReadCallback) (err error) {
	return s.ttlRead(ctx, pKey, startCCols, finishCCols, cb)
}

func (s *testStorage) QueryTTL(pKey []byte, cCols []byte) (ttlInSeconds int, ok bool, err error) {
	return s.queryTTL(pKey, cCols)
}

func (s *testStorage) Put(pKey []byte, cCols []byte, value []byte) (err error) {
	return s.put(pKey, cCols, value)
}

func (s *testStorage) PutBatch(items []istorage.BatchItem) (err error) {
	return s.putBatch(items)
}

func (s *testStorage) Get(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
	return s.get(pKey, cCols, data)
}

func (s *testStorage) GetBatch(pKey []byte, items []istorage.GetBatchItem) (err error) {
	return s.getBatch(pKey, items)
}

func (s *testStorage) Read(context.Context, []byte, []byte, []byte, istorage.ReadCallback) (err error) {
	return err
}
