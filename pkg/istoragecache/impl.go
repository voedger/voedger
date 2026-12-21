/*
 * Copyright (c) 2022-present unTill Pro, Ltd.
 */

package istoragecache

import (
	"context"
	"sync"
	"time"

	"github.com/VictoriaMetrics/fastcache"

	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/coreutils/utils"
	"github.com/voedger/voedger/pkg/goutils/timeu"
	"github.com/voedger/voedger/pkg/istorage"
	imetrics "github.com/voedger/voedger/pkg/metrics"
)

type cachedAppStorage struct {
	cache    *fastcache.Cache
	storage  istorage.IAppStorage
	cacheMu  sync.Mutex
	vvm      string
	appQName appdef.AppQName
	iTime    timeu.ITime

	/* metrics */
	mGetSeconds                 *imetrics.MetricValue
	mGetTotal                   *imetrics.MetricValue
	mGetCachedTotal             *imetrics.MetricValue
	mGetBatchSeconds            *imetrics.MetricValue
	mGetBatchTotal              *imetrics.MetricValue
	mGetBatchCachedTotal        *imetrics.MetricValue
	mPutTotal                   *imetrics.MetricValue
	mPutSeconds                 *imetrics.MetricValue
	mPutBatchTotal              *imetrics.MetricValue
	mPutBatchSeconds            *imetrics.MetricValue
	mPutBatchItemsTotal         *imetrics.MetricValue
	mReadTotal                  *imetrics.MetricValue
	mReadSeconds                *imetrics.MetricValue
	mIncreaseIfNotExistsSeconds *imetrics.MetricValue
	mCompareAndSwapSeconds      *imetrics.MetricValue
	mCompareAndDeleteSeconds    *imetrics.MetricValue
	mTTLGetSeconds              *imetrics.MetricValue
	mTTLReadSeconds             *imetrics.MetricValue
	mQueryTTLSeconds            *imetrics.MetricValue
	mQueryTTLTotal              *imetrics.MetricValue
}

type implCachingAppStorageProvider struct {
	storageProvider istorage.IAppStorageProvider
	maxBytes        int
	metrics         imetrics.IMetrics
	vvmName         string
	iTime           timeu.ITime
}

func (asp *implCachingAppStorageProvider) Prepare(work any) error {
	return asp.storageProvider.Prepare(work)
}

func (asp *implCachingAppStorageProvider) Run(ctx context.Context) {
	asp.storageProvider.Run(ctx)
}

func (asp *implCachingAppStorageProvider) Stop() {
	asp.storageProvider.Stop()
}

// normally must be called once per app
// Currently is called once in appStructsProviderType.Builtin() on VVMAppsBuilder.BuildAppsArtefacts() stage
func (asp *implCachingAppStorageProvider) AppStorage(appQName appdef.AppQName) (istorage.IAppStorage, error) {
	nonCachingAppStorage, err := asp.storageProvider.AppStorage(appQName)
	if err != nil {
		return nil, err
	}

	return newCachingAppStorage(
		asp.maxBytes,
		nonCachingAppStorage,
		asp.metrics,
		asp.vvmName,
		appQName,
		asp.iTime,
	), nil
}

func newCachingAppStorage(
	maxBytes int,
	nonCachingAppStorage istorage.IAppStorage,
	metrics imetrics.IMetrics,
	vvm string,
	appQName appdef.AppQName,
	iTime timeu.ITime,
) istorage.IAppStorage {
	return &cachedAppStorage{
		cache:                       fastcache.New(maxBytes),
		storage:                     nonCachingAppStorage,
		mGetTotal:                   metrics.AppMetricAddr(getTotal, vvm, appQName),
		mGetCachedTotal:             metrics.AppMetricAddr(getCachedTotal, vvm, appQName),
		mGetSeconds:                 metrics.AppMetricAddr(getSeconds, vvm, appQName),
		mGetBatchSeconds:            metrics.AppMetricAddr(getBatchSeconds, vvm, appQName),
		mGetBatchTotal:              metrics.AppMetricAddr(getBatchTotal, vvm, appQName),
		mGetBatchCachedTotal:        metrics.AppMetricAddr(getBatchCachedTotal, vvm, appQName),
		mPutTotal:                   metrics.AppMetricAddr(putTotal, vvm, appQName),
		mPutSeconds:                 metrics.AppMetricAddr(putSeconds, vvm, appQName),
		mPutBatchTotal:              metrics.AppMetricAddr(putBatchTotal, vvm, appQName),
		mPutBatchSeconds:            metrics.AppMetricAddr(putBatchSeconds, vvm, appQName),
		mPutBatchItemsTotal:         metrics.AppMetricAddr(putBatchItemsTotal, vvm, appQName),
		mReadTotal:                  metrics.AppMetricAddr(readTotal, vvm, appQName),
		mReadSeconds:                metrics.AppMetricAddr(readSeconds, vvm, appQName),
		mIncreaseIfNotExistsSeconds: metrics.AppMetricAddr(insertIfNotExistsSeconds, vvm, appQName),
		mCompareAndSwapSeconds:      metrics.AppMetricAddr(compareAndSwapSeconds, vvm, appQName),
		mCompareAndDeleteSeconds:    metrics.AppMetricAddr(compareAndDeleteSeconds, vvm, appQName),
		mTTLGetSeconds:              metrics.AppMetricAddr(ttlGetSeconds, vvm, appQName),
		mTTLReadSeconds:             metrics.AppMetricAddr(ttlReadSeconds, vvm, appQName),
		mQueryTTLSeconds:            metrics.AppMetricAddr(queryTTLSeconds, vvm, appQName),
		mQueryTTLTotal:              metrics.AppMetricAddr(queryTTLTotal, vvm, appQName),
		vvm:                         vvm,
		appQName:                    appQName,
		iTime:                       iTime,
	}
}

//nolint:revive
func (s *cachedAppStorage) InsertIfNotExists(pKey []byte, cCols []byte, value []byte, ttlSeconds int) (ok bool, err error) {
	start := time.Now()
	defer func() {
		s.mIncreaseIfNotExistsSeconds.Increase(time.Since(start).Seconds())
	}()

	ok, err = s.storage.InsertIfNotExists(pKey, cCols, value, ttlSeconds)
	key := makeKey(pKey, cCols)
	if err != nil || !ok {
		s.deleteFromCache(key)
		return false, err
	}

	s.setInCache(key, value, ttlSeconds)
	return true, nil
}

//nolint:revive
func (s *cachedAppStorage) CompareAndSwap(pKey []byte, cCols []byte, oldValue, newValue []byte, ttlSeconds int) (ok bool, err error) {
	start := time.Now()
	defer func() {
		s.mCompareAndSwapSeconds.Increase(time.Since(start).Seconds())
	}()

	ok, err = s.storage.CompareAndSwap(pKey, cCols, oldValue, newValue, ttlSeconds)
	key := makeKey(pKey, cCols)
	if err != nil || !ok {
		s.deleteFromCache(key)
		return false, err
	}

	s.setInCache(key, newValue, ttlSeconds)
	return true, nil
}

//nolint:revive
func (s *cachedAppStorage) CompareAndDelete(pKey []byte, cCols []byte, expectedValue []byte) (ok bool, err error) {
	start := time.Now()
	defer func() {
		s.mCompareAndDeleteSeconds.Increase(time.Since(start).Seconds())
	}()

	ok, err = s.storage.CompareAndDelete(pKey, cCols, expectedValue)
	// deleted, refused, or failed: in each case the key must be read from the storage next time
	s.deleteFromCache(makeKey(pKey, cCols))
	if err != nil {
		return false, err
	}

	return ok, nil
}

// TTLGet reads the storage on each call and does not use the cache: a cached TTL value cannot stay correct
// under concurrent writes of one key in this VVM or writes of other VVMs,
// see "TTLGet and the cache" in uspecs/specs/prod/storage/appttl--arch.md
//
//nolint:revive
func (s *cachedAppStorage) TTLGet(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
	start := time.Now()
	defer func() {
		s.mTTLGetSeconds.Increase(time.Since(start).Seconds())
	}()

	*data = (*data)[0:0]
	return s.storage.TTLGet(pKey, cCols, data)
}

//nolint:revive
func (s *cachedAppStorage) TTLRead(ctx context.Context, pKey []byte, startCCols, finishCCols []byte, cb istorage.ReadCallback) (err error) {
	start := time.Now()
	defer func() {
		s.mTTLReadSeconds.Increase(time.Since(start).Seconds())
	}()

	return s.storage.TTLRead(ctx, pKey, startCCols, finishCCols, cb)
}

//nolint:revive
func (s *cachedAppStorage) QueryTTL(pKey []byte, cCols []byte) (ttlInSeconds int, ok bool, err error) {
	start := time.Now()
	defer func() {
		s.mQueryTTLSeconds.Increase(time.Since(start).Seconds())
	}()
	s.mQueryTTLTotal.Increase(1.0)

	return s.storage.QueryTTL(pKey, cCols)
}

func (s *cachedAppStorage) Put(pKey []byte, cCols []byte, value []byte) (err error) {
	start := time.Now()
	defer func() {
		s.mPutSeconds.Increase(time.Since(start).Seconds())
	}()
	s.mPutTotal.Increase(1.0)
	err = s.storage.Put(pKey, cCols, value)
	key := makeKey(pKey, cCols)
	if err != nil {
		s.deleteFromCache(key)
		return err
	}

	s.setInCache(key, value, 0)
	return nil
}

func (s *cachedAppStorage) PutBatch(items []istorage.BatchItem) (err error) {
	start := time.Now()
	defer func() {
		s.mPutBatchSeconds.Increase(time.Since(start).Seconds())
	}()
	s.mPutBatchTotal.Increase(1.0)
	s.mPutBatchItemsTotal.Increase(float64(len(items)))

	err = s.storage.PutBatch(items)
	if err != nil {
		for _, i := range items {
			s.deleteFromCache(makeKey(i.PKey, i.CCols))
		}
		return err
	}

	for _, i := range items {
		s.setInCache(makeKey(i.PKey, i.CCols), i.Value, 0)
	}
	return nil
}

// setInCache caches a value that a write stored; ttlSeconds == 0 means that the value does not expire
func (s *cachedAppStorage) setInCache(key []byte, value []byte, ttlSeconds int) {
	expireAt := int64(0)
	if ttlSeconds > 0 {
		expireAt = s.iTime.Now().Add(time.Duration(ttlSeconds) * time.Second).UnixMilli()
	}

	d := istorage.DataWithExpiration{Data: value, ExpireAt: expireAt}
	s.cacheMu.Lock()
	s.cache.Set(key, d.ToBytes())
	s.cacheMu.Unlock()
}

// deleteFromCache makes the next read of the key go to the storage. Write methods call it when the cache
// cannot know what the storage holds: a write that returned an error may still be applied, e.g. on a timeout,
// and a refused write means that the storage holds a value that the cache does not know
func (s *cachedAppStorage) deleteFromCache(key []byte) {
	s.cacheMu.Lock()
	s.cache.Del(key)
	s.cacheMu.Unlock()
}

func (s *cachedAppStorage) Get(pKey []byte, cCols []byte, data *[]byte) (ok bool, err error) {
	start := time.Now()
	defer func() {
		s.mGetSeconds.Increase(time.Since(start).Seconds())
	}()
	s.mGetTotal.Increase(1.0)

	key := makeKey(pKey, cCols)
	*data = (*data)[0:0]
	cachedData := make([]byte, 0)
	cachedData, isCached := s.cache.HasGet(cachedData, key)

	if isCached {
		s.mGetCachedTotal.Increase(1.0)
		if len(cachedData) == 0 {
			return false, nil
		}
		*data = cachedData[utils.Uint64Size:]
		return true, nil
	}

	ok, err = s.storage.Get(pKey, cCols, data)
	if err != nil {
		return false, err
	}

	if ok {
		d := istorage.DataWithExpiration{Data: *data}
		s.cacheMu.Lock()
		s.cache.Set(key, d.ToBytes())
		s.cacheMu.Unlock()
	} else {
		s.cacheMu.Lock()
		_, alreadyCached := s.cache.HasGet(nil, key)
		if !alreadyCached {
			s.cache.Set(key, nil)
		}
		s.cacheMu.Unlock()
	}

	return ok, nil
}

func (s *cachedAppStorage) GetBatch(pKey []byte, items []istorage.GetBatchItem) (err error) {
	start := time.Now()
	defer func() {
		s.mGetBatchSeconds.Increase(time.Since(start).Seconds())
	}()
	s.mGetBatchTotal.Increase(1.0)
	if !s.getBatchFromCache(pKey, items) {
		return s.getBatchFromStorage(pKey, items)
	}
	return nil
}

func (s *cachedAppStorage) getBatchFromCache(pKey []byte, items []istorage.GetBatchItem) (ok bool) {
	for i := range items {
		cachedData, isCached := s.cache.HasGet((*items[i].Data)[0:0], makeKey(pKey, items[i].CCols))
		if !isCached {
			return false
		}

		if len(cachedData) == 0 {
			items[i].Ok = false
		} else {
			*items[i].Data = cachedData[utils.Uint64Size:]
			items[i].Ok = true
		}
	}
	s.mGetBatchCachedTotal.Increase(1.0)
	return true
}

func (s *cachedAppStorage) getBatchFromStorage(pKey []byte, items []istorage.GetBatchItem) (err error) {
	err = s.storage.GetBatch(pKey, items)
	if err != nil {
		return err
	}

	s.cacheMu.Lock()
	for _, item := range items {
		if item.Ok {
			d := istorage.DataWithExpiration{Data: *item.Data}
			s.cache.Set(makeKey(pKey, item.CCols), d.ToBytes())
		} else {
			key := makeKey(pKey, item.CCols)
			_, alreadyCached := s.cache.HasGet(nil, key)
			if !alreadyCached {
				s.cache.Set(key, nil)
			}
		}
	}
	s.cacheMu.Unlock()

	return err
}

func (s *cachedAppStorage) Read(ctx context.Context, pKey []byte, startCCols, finishCCols []byte, cb istorage.ReadCallback) (err error) {
	start := time.Now()
	defer func() {
		s.mReadSeconds.Increase(time.Since(start).Seconds())
	}()
	s.mReadTotal.Increase(1.0)

	return s.storage.Read(ctx, pKey, startCCols, finishCCols, cb)
}

func (s *cachedAppStorage) SetTestDelayGet(delay time.Duration) {
	s.storage.(istorage.IStorageDelaySetter).SetTestDelayGet(delay)
}

func (s *cachedAppStorage) SetTestDelayPut(delay time.Duration) {
	s.storage.(istorage.IStorageDelaySetter).SetTestDelayPut(delay)
}

func makeKey(pKey []byte, cCols []byte) (res []byte) {
	res = make([]byte, 0, stackKeySize)
	// res = make([]byte, 0, len(pKey)+len(cCols)) // escapes to heap
	res = append(res, pKey...)
	res = append(res, cCols...)
	return res
}
