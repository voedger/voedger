/*
 * Copyright (c) 2026-present unTill Software Development Group B.V.
 */

package istructsmem

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/istructs"
)

const updatedDocID = istructs.FirstUserRecordID

// buildEventUpdatingDoc builds the raw event that updates the original document
func buildEventUpdatingDoc(test *testEnvironment, original istructs.IRecord, update func(istructs.IRowWriter)) (istructs.IRawEvent, error) {
	bld := test.AppStructs.Events().GetNewRawEventBuilder(istructs.NewRawEventBuilderParams{
		HandlingPartition: test.partition,
		PLogOffset:        test.plogOfs,
		Workspace:         test.workspace,
		WLogOffset:        test.wlogOfs,
		QName:             istructs.QNameCommandCUD,
		RegisteredAt:      test.registeredTime,
	})
	update(bld.CUDBuilder().Update(original))
	return bld.BuildRawEvent()
}

// putEventUpdatingDoc stores the original document to the storage and puts to the PLog the event that updates it
func putEventUpdatingDoc(t *testing.T, test *testEnvironment, original *recordType, update func(istructs.IRowWriter)) istructs.IPLogEvent {
	t.Helper()
	require := require.New(t)
	require.NoError(test.AppStructs.Records().(*appRecordsType).putRecord(test.workspace, original.ID(), original.storeToBytes()))

	rawEvent, err := buildEventUpdatingDoc(test, original, update)
	require.NoError(err)
	event, err := test.AppStructs.Events().PutPlog(rawEvent, nil, NewIDGenerator())
	require.NoError(err)
	return event
}

// updatedUserFields returns user fields values specified in the single CUD of the event
func updatedUserFields(event istructs.IPLogEvent) map[appdef.FieldName]any {
	values := make(map[appdef.FieldName]any)
	for rec := range event.CUDs {
		for field, value := range rec.SpecifiedValues {
			if !field.IsSys() {
				values[field.Name()] = value
			}
		}
	}
	return values
}

// readBaseRevisionBytes returns the bytes that revision 98a0c2851, the base of the record update with one dynobuffer,
// stores for the update of TestApplyRecordUpdate. The base revision builds the updated record from a copy of all fields
// of the original record with github.com/untillpro/dynobuffers, so the bytes show that the stored format does not change.
// Do not generate the bytes again with the current code
func readBaseRevisionBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "record-update", name+".hex"))
	require.NoError(t, err)
	bytes, err := hex.DecodeString(strings.Join(strings.Fields(string(data)), ""))
	require.NoError(t, err)
	return bytes
}

// storedBytesReader returns a function that reads the bytes that the storage of the test keeps by the specified key
func storedBytesReader(t *testing.T, test *testEnvironment) func(pKey, cCols []byte) []byte {
	return func(pKey, cCols []byte) []byte {
		t.Helper()
		data := []byte{}
		exists, err := test.Storage.Get(pKey, cCols, &data)
		require.NoError(t, err)
		require.True(t, exists)
		return data
	}
}

func TestApplyRecordUpdate(t *testing.T) {
	update := func(doc istructs.IRowWriter) {
		doc.PutString("string", "updated")
		doc.PutInt32("int32", 0)
		doc.PutBytes("bytes", nil)
		doc.PutBool(appdef.SystemField_IsActive, false)
	}
	changes := map[appdef.FieldName]any{"string": "updated", "int32": int32(0), "bytes": []byte{}}

	baseOriginalDoc := readBaseRevisionBytes(t, "original")
	baseEvent := readBaseRevisionBytes(t, "event") // the PLog and the WLog store the same bytes
	baseUpdatedDoc := readBaseRevisionBytes(t, "updated")

	requireDocUpdated := func(t *testing.T, test *testEnvironment) {
		t.Helper()
		storedBytes := storedBytesReader(t, test)
		require.Equal(t, baseUpdatedDoc, storedBytes(recordKey(test.workspace, updatedDocID)))
	}

	t.Run("event is just built", func(t *testing.T) {
		require := require.New(t)
		test := newTest()
		original := test.newTestCDoc(updatedDocID)
		require.Equal(baseOriginalDoc, original.storeToBytes())
		event := putEventUpdatingDoc(t, test, original, update)
		defer event.Release()
		require.NoError(test.AppStructs.Events().PutWlog(event))

		require.NoError(test.AppStructs.Records().Apply(event))

		storedBytes := storedBytesReader(t, test)
		require.Equal(baseEvent, storedBytes(PLogEventKey(test.partition, test.plogOfs)))
		require.Equal(baseEvent, storedBytes(WLogEventKey(test.workspace, test.wlogOfs)))
		requireDocUpdated(t, test)
		require.Equal(changes, updatedUserFields(event), "event must keep changes only")
	})

	t.Run("event is built while the original document has changes that are not built", func(t *testing.T) {
		require := require.New(t)
		test := newTest()
		original := test.newTestCDoc(updatedDocID)
		require.NoError(test.AppStructs.Records().(*appRecordsType).putRecord(test.workspace, updatedDocID, original.storeToBytes()))
		original.PutInt64("int64", 7) // not built, so neither the storage nor the event has it

		rawEvent, err := buildEventUpdatingDoc(test, original, update)
		require.NoError(err)
		event, err := test.AppStructs.Events().PutPlog(rawEvent, nil, NewIDGenerator())
		require.NoError(err)
		defer event.Release()

		require.NoError(test.AppStructs.Records().Apply(event))

		requireDocUpdated(t, test)
	})

	t.Run("event stored by the base revision is read from the storage on recovery", func(t *testing.T) {
		require := require.New(t)
		test := newTestWithPLogCacheSize(0)
		require.NoError(test.AppStructs.Records().(*appRecordsType).putRecord(test.workspace, updatedDocID, baseOriginalDoc))
		pKey, cCols := PLogEventKey(test.partition, test.plogOfs)
		require.NoError(test.Storage.Put(pKey, cCols, baseEvent))

		readCount := 0
		require.NoError(test.AppStructs.Events().ReadPLog(t.Context(), test.partition, test.plogOfs, 1,
			func(_ istructs.Offset, event istructs.IPLogEvent) error {
				defer event.Release()
				readCount++
				require.False(event.(*eventType).cud.updates[updatedDocID].hasOrigin, "original document must not be known before apply")
				require.Equal(changes, updatedUserFields(event))

				require.NoError(test.AppStructs.GetEventReapplier(event).ApplyRecords())

				requireDocUpdated(t, test)
				require.Equal(changes, updatedUserFields(event), "event must keep changes only")
				return nil
			}))
		require.Equal(1, readCount)
	})

	t.Run("event read on recovery fails while the stored record has another type, and is applied after the record is restored", func(t *testing.T) {
		require := require.New(t)
		test := newTestWithPLogCacheSize(0)
		recs := test.AppStructs.Records().(*appRecordsType)
		original := test.newTestCDoc(updatedDocID)
		putEventUpdatingDoc(t, test, original, update).Release()

		otherType := test.newEmptyTestCRecord()
		test.fillTestCRecord(otherType, updatedDocID)
		require.NoError(recs.putRecord(test.workspace, updatedDocID, otherType.storeToBytes()))

		readCount := 0
		require.NoError(test.AppStructs.Events().ReadPLog(t.Context(), test.partition, test.plogOfs, 1,
			func(_ istructs.Offset, event istructs.IPLogEvent) error {
				defer event.Release()
				readCount++
				reapplier := test.AppStructs.GetEventReapplier(event)

				require.ErrorIs(reapplier.ApplyRecords(), ErrWrongTypeError)
				actual := []byte{}
				_, err := recs.getRecord(test.workspace, updatedDocID, &actual)
				require.NoError(err)
				require.Equal(otherType.storeToBytes(), actual, "stored record of another type must not be changed")

				require.NoError(recs.putRecord(test.workspace, updatedDocID, original.storeToBytes()))
				require.NoError(reapplier.ApplyRecords())
				requireDocUpdated(t, test)
				return nil
			}))
		require.Equal(1, readCount)
	})
}

// ICUD.Update only reads the original record, so events that update the same record object can be built concurrently
func TestEventsUpdatingOneRecordAreBuiltConcurrently(t *testing.T) {
	require := require.New(t)
	test := newTest()
	original := test.newTestCDoc(updatedDocID)
	require.NoError(test.AppStructs.Records().(*appRecordsType).putRecord(test.workspace, updatedDocID, original.storeToBytes()))

	const (
		buildersCount = 4
		buildsCount   = 50
	)
	updateBy := func(builder int) func(istructs.IRowWriter) {
		return func(doc istructs.IRowWriter) { doc.PutString("string", strconv.Itoa(builder)) }
	}

	results := make([][][]byte, buildersCount)
	buildErrs := make([]error, buildersCount)
	builders := sync.WaitGroup{}
	for builder := range buildersCount {
		builders.Go(func() {
			for range buildsCount {
				rawEvent, err := buildEventUpdatingDoc(test, original, updateBy(builder))
				if err == nil {
					results[builder] = append(results[builder], rawEvent.(*eventType).cud.updates[updatedDocID].resultToBytes())
				}
				rawEvent.(*eventType).Free()
				if err != nil {
					buildErrs[builder] = err
					return
				}
			}
		})
	}
	builders.Wait()

	require.NoError(errors.Join(buildErrs...))
	for builder, actual := range results {
		expected := test.newTestCDoc(updatedDocID)
		updateBy(builder)(expected)
		require.NoError(expected.build())
		require.Len(actual, buildsCount)
		for _, result := range actual {
			require.Equal(expected.storeToBytes(), result)
		}
	}
}

// Async projectors can get the event from the PLog cache before records are applied
func TestApplyRecordUpdateWhileCachedEventIsRead(t *testing.T) {
	require := require.New(t)
	test := newTest()

	// Original document without user fields must not be taken for the one that is not read yet
	original := test.newEmptyTestCDoc()
	original.setID(updatedDocID)
	event := putEventUpdatingDoc(t, test, original, func(doc istructs.IRowWriter) { doc.PutString("string", "updated") })
	defer event.Release()

	pKey, cCols := recordKey(test.workspace, updatedDocID)
	test.Storage.ScheduleGetError(errors.New("unexpected read of the original document"), pKey, cCols)
	defer test.Storage.Reset()

	const (
		readersCount = 4
		appliesCount = 100
	)
	readCachedEvent := func() {
		assert.NoError(t, test.AppStructs.Events().ReadPLog(t.Context(), test.partition, test.plogOfs, 1,
			func(_ istructs.Offset, cached istructs.IPLogEvent) error {
				defer cached.Release()
				assert.Same(t, event, cached)
				assert.Equal(t, map[appdef.FieldName]any{"string": "updated"}, updatedUserFields(cached))
				return nil
			}))
	}

	applied := make(chan struct{})
	readers := sync.WaitGroup{}
	readersStarted := sync.WaitGroup{}
	readersStarted.Add(readersCount)
	for range readersCount {
		readers.Go(func() {
			readCachedEvent()
			readersStarted.Done()
			for {
				select {
				case <-applied:
					readCachedEvent() // once more after the last apply
					return
				default:
					readCachedEvent()
				}
			}
		})
	}
	// all readers read the event while it is applied
	readersStarted.Wait()

	var err error
	for i := 0; i < appliesCount && err == nil; i++ {
		err = test.AppStructs.Records().Apply(event)
	}
	close(applied)
	readers.Wait()
	require.NoError(err)
}
