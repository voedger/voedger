# voedger: DynamoDB and bbolt storage drivers let only one of concurrent conditional writes succeed

- URL: https://untill.atlassian.net/jira/browse/AIR-5565
- ID: AIR-5565
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Parent: AIR-5539 (Mistakes found in reviews are prevented by design, tools, and rules)

## Why

By the `IAppStorage` contract in `pkg/istorage/interface.go`, `InsertIfNotExists`, `CompareAndSwap`, and `CompareAndDelete` are atomic, like Cassandra's lightweight transactions: of the callers that race for one record, only one succeeds. Leader election in `pkg/ielections` and every app that decides on an `IAppTTLStorage` write rely on this. Two drivers break it:

- DynamoDB (`pkg/istorage/amazondb/impl.go`): each operation reads the item with `GetItem` and then writes it with a `PutItem` or `DeleteItem` that has no condition. All callers that read before the first write see the same state, so all of them write and all get `ok=true`. The last write stays. `GetItem` does not set `ConsistentRead`, so a caller can also read a state that a write has already changed
- bbolt (`pkg/istorage/bbolt/impl.go`): each operation checks the record in a `db.View` transaction and writes it in a separate `db.Update` transaction, with the same result. Also, `CompareAndDelete` deletes the key `cCols` instead of `safeKey(cCols)`, so for empty clustering columns it returns `ok=true` and the record stays. Found by reading the code, not reproduced: if the first delete removes the last record of a partition, the other concurrent deletes get the error `bucket not found` instead of `ok=false`

With these drivers, two VVMs can both hold leadership of one key, and an app can accept two inserts of one key. The defect is latent: a VVM can use only the `mem`, `cas1`, and `cas3` storages (`cmd/voedger/voedgerimpl`). The DynamoDB driver runs only in tests that `DYNAMODB_TESTS_ENABLED` turns on, and bbolt runs only in tests and in one VIT test config. The storage TCK has no concurrent case, so both drivers pass it. "Atomicity guarantees" in `uspecs/specs/prod/storage/appttl--arch.md` lists both drivers as having a race window.

### Steps to reproduce

1. Check out voedger `c0b981e72`, the current `main`
2. For the DynamoDB test, start DynamoDB Local on port 8000, as `pkg/istorage/amazondb/README.md` shows: `docker run -p 8000:8000 -e AWS_REGION=eu-west-1 -e AWS_ACCESS_KEY_ID=local -e AWS_SECRET_ACCESS_KEY=local amazon/dynamodb-local`
3. Put the code below into the file `pkg/istorage/racerepro/race_test.go`
4. Run `go test -count=1 -v ./pkg/istorage/racerepro/`. If DynamoDB Local is not running, add `-run TestBbolt`
5. Compare the log lines of the test with the table below

Note: if `-count` is more than 1, the second run waits for the lock of the bbolt file until the test times out.

| 8 callers at the same moment            | Expected             | bbolt  | DynamoDB    |
| --------------------------------------- | -------------------- | ------ | ----------- |
| `InsertIfNotExists` of a missing record | 1 of 8 get `ok=true` | 8 of 8 | 8 of 8      |
| `CompareAndSwap` of the same old value  | 1 of 8 get `ok=true` | 8 of 8 | 8 of 8      |
| `CompareAndDelete` of the same value    | 1 of 8 get `ok=true` | 8 of 8 | 7 or 8 of 8 |

On bbolt, `CompareAndDelete` of a record with empty clustering columns returns `ok=true`, but `TTLGet` then still finds the record with `"value"`.

<details>
<summary>race test</summary>

```go
package racerepro

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/goutils/timeu"
	"github.com/voedger/voedger/pkg/istorage"
	"github.com/voedger/voedger/pkg/istorage/amazondb"
	"github.com/voedger/voedger/pkg/istorage/bbolt"
	"github.com/voedger/voedger/pkg/istorage/provider"
	"github.com/voedger/voedger/pkg/istructs"
)

const callers = 8

// startTogether starts the call of each caller at the same moment, and returns how many calls return ok and the errors
func startTogether(call func(caller int) (bool, error)) (okCount int, errs []error) {
	type result struct {
		ok  bool
		err error
	}
	results := make(chan result, callers)
	start := make(chan struct{})
	for caller := range callers {
		go func() {
			<-start
			ok, err := call(caller)
			results <- result{ok, err}
		}()
	}
	close(start)
	for range callers {
		r := <-results
		if r.ok {
			okCount++
		}
		if r.err != nil {
			errs = append(errs, r.err)
		}
	}
	return okCount, errs
}

// raceConditionalWrites: 8 callers write the same key at the same moment; the contract allows one of them to get ok=true
func raceConditionalWrites(t *testing.T, storage istorage.IAppStorage) {
	require := require.New(t)
	pKey := []byte(uuid.NewString())

	// 1. Each caller reads a missing key, so that a DynamoDB client opens a connection for each caller before the race
	startTogether(func(int) (bool, error) {
		data := []byte{}
		return storage.TTLGet(pKey, []byte("missing"), &data)
	})

	// 2. 8 callers insert the same missing key
	okCount, errs := startTogether(func(caller int) (bool, error) {
		return storage.InsertIfNotExists(pKey, []byte("insert"), []byte{byte(caller)}, 60)
	})
	t.Logf("InsertIfNotExists: %d of %d callers get ok=true, errors: %v", okCount, callers, errs)

	// 3. 8 callers swap the same old value
	ok, err := storage.InsertIfNotExists(pKey, []byte("swap"), []byte("old"), 60)
	require.NoError(err)
	require.True(ok)
	okCount, errs = startTogether(func(caller int) (bool, error) {
		return storage.CompareAndSwap(pKey, []byte("swap"), []byte("old"), []byte{byte(caller)}, 60)
	})
	t.Logf("CompareAndSwap: %d of %d callers get ok=true, errors: %v", okCount, callers, errs)

	// 4. 8 callers delete the same value
	ok, err = storage.InsertIfNotExists(pKey, []byte("delete"), []byte("old"), 60)
	require.NoError(err)
	require.True(ok)
	okCount, errs = startTogether(func(int) (bool, error) {
		return storage.CompareAndDelete(pKey, []byte("delete"), []byte("old"))
	})
	t.Logf("CompareAndDelete: %d of %d callers get ok=true, errors: %v", okCount, callers, errs)
}

func TestBbolt(t *testing.T) {
	factory := bbolt.Provide(bbolt.ParamsType{DBDir: os.TempDir()}, timeu.NewITime())
	storage, err := provider.Provide(factory).AppStorage(istructs.AppQName_test1_app1)
	require.NoError(t, err)

	raceConditionalWrites(t, storage)

	// 5. CompareAndDelete of a record with empty clustering columns
	require := require.New(t)
	pKey := []byte(uuid.NewString())
	ok, err := storage.InsertIfNotExists(pKey, nil, []byte("value"), 60)
	require.NoError(err)
	require.True(ok)
	ok, err = storage.CompareAndDelete(pKey, nil, []byte("value"))
	require.NoError(err)
	t.Logf("CompareAndDelete with empty clustering columns: ok=%v", ok)
	data := []byte{}
	ok, err = storage.TTLGet(pKey, nil, &data)
	require.NoError(err)
	t.Logf("TTLGet after it: ok=%v, value %q", ok, data)
}

func TestDynamoDB(t *testing.T) {
	factory := amazondb.Provide(amazondb.DefaultDynamoDBParams, timeu.NewITime())
	storage, err := provider.Provide(factory).AppStorage(istructs.AppQName_test1_app1)
	require.NoError(t, err)

	raceConditionalWrites(t, storage)
}
```

</details>

## What

- A concurrent case in the storage tests: 8 callers race for one record, and exactly one `InsertIfNotExists`, `CompareAndSwap`, or `CompareAndDelete` returns `ok=true`. It fails now on bbolt and DynamoDB and passes after the change
- Decided too: whether that case goes into the shared TCK, which also runs on Cassandra, or only into the bbolt and DynamoDB tests
- DynamoDB: each operation is one `PutItem` or `DeleteItem` with a `ConditionExpression`. `ConditionalCheckFailedException` gives `ok=false`, and an expired record still counts as missing, as the TCK expects
- DynamoDB: `TTLGet` and `QueryTTL` read with `ConsistentRead`, so a read after a successful write sees it. Decided too: whether `TTLRead` reads with `ConsistentRead`
- DynamoDB: a test checks that the `GetItem` requests of `TTLGet` and `QueryTTL` set `ConsistentRead`, as [the review of PR #4706](https://github.com/voedger/voedger/pull/4706#discussion_r5002634331) asks. A test that writes and then reads cannot show this, because DynamoDB Local reads appear consistent: the TCK passes also without `ConsistentRead`
- bbolt: each of the three operations checks and writes in one `db.Update` transaction
- bbolt: `CompareAndDelete` deletes `safeKey(cCols)`, and a test case covers empty clustering columns
- "Atomicity guarantees" and known limitation 3 in `uspecs/specs/prod/storage/appttl--arch.md` show DynamoDB and bbolt as atomic
