/*
 * Copyright (c) 2026-present unTill Software Development Group B.V.
 */

package istructsmem

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/istructs"
)

const updatedDocID = istructs.FirstUserRecordID

// putEventUpdatingDoc stores the original document to the storage and puts to the PLog the event that updates it
func putEventUpdatingDoc(t *testing.T, test *testEnvironment, original *recordType, update func(istructs.IRowWriter)) istructs.IPLogEvent {
	t.Helper()
	require := require.New(t)
	require.NoError(test.AppStructs.Records().(*appRecordsType).putRecord(test.workspace, original.ID(), original.storeToBytes()))

	bld := test.AppStructs.Events().GetNewRawEventBuilder(istructs.NewRawEventBuilderParams{
		HandlingPartition: test.partition,
		PLogOffset:        test.plogOfs,
		Workspace:         test.workspace,
		WLogOffset:        test.wlogOfs,
		QName:             istructs.QNameCommandCUD,
		RegisteredAt:      test.registeredTime,
	})
	update(bld.CUDBuilder().Update(original))

	rawEvent, err := bld.BuildRawEvent()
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

func TestApplyRecordUpdate(t *testing.T) {
	update := func(doc istructs.IRowWriter) {
		doc.PutString("string", "updated")
		doc.PutInt32("int32", 0)
		doc.PutBytes("bytes", nil)
		doc.PutBool(appdef.SystemField_IsActive, false)
	}
	changes := map[appdef.FieldName]any{"string": "updated", "int32": int32(0), "bytes": []byte{}}

	requireDocUpdated := func(t *testing.T, test *testEnvironment) {
		t.Helper()
		require := require.New(t)
		expected := test.newTestCDoc(updatedDocID)
		update(expected)
		require.NoError(expected.build())

		actual := []byte{}
		exists, err := test.AppStructs.Records().(*appRecordsType).getRecord(test.workspace, updatedDocID, &actual)
		require.NoError(err)
		require.True(exists)
		require.Equal(expected.storeToBytes(), actual)
	}

	t.Run("event is just built", func(t *testing.T) {
		test := newTest()
		event := putEventUpdatingDoc(t, test, test.newTestCDoc(updatedDocID), update)
		defer event.Release()

		require.NoError(t, test.AppStructs.Records().Apply(event))

		requireDocUpdated(t, test)
		require.Equal(t, changes, updatedUserFields(event), "event must keep changes only")
	})

	t.Run("event is read from the storage on recovery", func(t *testing.T) {
		require := require.New(t)
		test := newTestWithPLogCacheSize(0)
		putEventUpdatingDoc(t, test, test.newTestCDoc(updatedDocID), update).Release()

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
	applied := make(chan struct{})
	readers := sync.WaitGroup{}
	for range readersCount {
		readers.Go(func() {
			for isApplied := false; !isApplied; {
				select {
				case <-applied:
					isApplied = true // read once more after the last apply
				default:
				}
				assert.NoError(t, test.AppStructs.Events().ReadPLog(t.Context(), test.partition, test.plogOfs, 1,
					func(_ istructs.Offset, cached istructs.IPLogEvent) error {
						defer cached.Release()
						assert.Same(t, event, cached)
						assert.Equal(t, map[appdef.FieldName]any{"string": "updated"}, updatedUserFields(cached))
						return nil
					}))
			}
		})
	}

	var err error
	for i := 0; i < appliesCount && err == nil; i++ {
		err = test.AppStructs.Records().Apply(event)
	}
	close(applied)
	readers.Wait()
	require.NoError(err)
}
