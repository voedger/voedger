/*
 * Copyright (c) 2021-present Sigma-Soft, Ltd.
 * @author: Nikolay Nikitin
 */

package istructsmem

import (
	"strings"
	"testing"
	"time"

	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/appdef/builder"
	"github.com/voedger/voedger/pkg/appdef/constraints"
	"github.com/voedger/voedger/pkg/goutils/testingu/require"
	"github.com/voedger/voedger/pkg/istructs"
	"github.com/voedger/voedger/pkg/itokens"
	payloads "github.com/voedger/voedger/pkg/itokens-payloads"
)

func Test_ValidEventArgs(t *testing.T) {
	require := require.New(t)

	appName := istructs.AppQName_test1_app1

	adb := builder.New()
	adb.AddPackage("test", "test.com/test")

	wsb := adb.AddWorkspace(appdef.NewQName("test", "workspace"))
	wsb.AddCDoc(appdef.NewQName("test", "WSDesc"))
	wsb.SetDescriptor(appdef.NewQName("test", "WSDesc"))

	docName := appdef.NewQName("test", "document")
	rec1Name := appdef.NewQName("test", "record1")
	rec2Name := appdef.NewQName("test", "record2")

	objName := appdef.NewQName("test", "object")

	t.Run("should be ok to build test application", func(t *testing.T) {
		doc := wsb.AddODoc(docName)
		doc.
			AddField("RequiredField", appdef.DataKind_int32, true).
			AddRefField("RefField", false, rec1Name)
		doc.
			AddContainer("child", rec1Name, 1, 1).
			AddContainer("child2", rec2Name, 0, appdef.Occurs_Unbounded)

		_ = wsb.AddORecord(rec1Name)

		rec2 := wsb.AddORecord(rec2Name)
		rec2.AddRefField("RequiredRefField", true, rec2Name)

		obj := wsb.AddObject(objName)
		obj.AddContainer("objChild", objName, 0, appdef.Occurs_Unbounded)
	})

	cfgs := make(AppConfigsType, 1)
	cfg := cfgs.AddBuiltInAppConfig(appName, adb)
	cfg.SetNumAppWorkspaces(istructs.DefaultNumAppWorkspaces)

	provider := Provide(cfgs, testTokensFactory(), simpleStorageProvider(), istructs.SequencesTrustLevel_0, nil)

	app, err := provider.BuiltIn(appName)
	require.NoError(err)

	t.Run("error if event name is not a command or odoc", func(t *testing.T) {
		b := app.Events().GetNewRawEventBuilder(
			istructs.NewRawEventBuilderParams{
				HandlingPartition: 25,
				PLogOffset:        100500,
				Workspace:         1,
				WLogOffset:        1050,
				QName:             objName, // <- error here
				RegisteredAt:      123456789})

		_, err := b.BuildRawEvent()
		require.Error(err, require.Is(ErrNameNotFoundError), require.Has(objName))
	})

	oDocEvent := func(sync bool) istructs.IRawEventBuilder {
		var b istructs.IRawEventBuilder
		if sync {
			b = app.Events().GetSyncRawEventBuilder(
				istructs.SyncRawEventBuilderParams{
					HandlingPartition: 25,
					PLogOffset:        100500,
					Workspace:         1,
					WLogOffset:        1050,
					QName:             docName,
					RegisteredAt:      123456789,
					Device:            1,
					SyncedAt:          123456789,
				})
		} else {
			b = app.Events().GetNewRawEventBuilder(
				istructs.NewRawEventBuilderParams{
					HandlingPartition: 25,
					PLogOffset:        100500,
					Workspace:         1,
					WLogOffset:        1050,
					QName:             docName,
					RegisteredAt:      123456789,
				})
		}
		return b
	}

	t.Run("accepts ODoc children above the declared maximum", func(t *testing.T) {
		e := oDocEvent(false)
		doc := e.ArgumentObjectBuilder()
		doc.PutRecordID(appdef.SystemField_ID, 1)
		doc.PutInt32("RequiredField", 7)
		expected := []istructs.RecordID{2, 3}
		for _, id := range expected {
			doc.ChildBuilder("child").PutRecordID(appdef.SystemField_ID, id)
		}

		event, err := e.BuildRawEvent()
		require.NoError(err)
		actual := make([]istructs.RecordID, 0)
		for child := range event.ArgumentObject().Children("child") {
			actual = append(actual, child.AsRecord().ID())
		}
		require.Equal(expected, actual)
	})

	t.Run("error if empty doc", func(t *testing.T) {
		e := oDocEvent(false)
		_, err := e.BuildRawEvent()
		require.Error(err, require.Is(ErrFieldIsEmptyError),
			require.HasAll(docName, appdef.SystemField_ID))
	})

	t.Run("errors in argument IDs and refs", func(t *testing.T) {

		t.Run("error if not raw ID in new event", func(t *testing.T) {
			const badID = istructs.RecordID(123456789012345)
			e := oDocEvent(false)
			doc := e.ArgumentObjectBuilder()
			doc.PutRecordID(appdef.SystemField_ID, badID) // <- error here
			doc.PutInt32("RequiredField", 7)
			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrRawRecordIDRequiredError),
				require.HasAll(doc, appdef.SystemField_ID, badID))
		})

		t.Run("error if repeatedly uses record ID", func(t *testing.T) {
			e := oDocEvent(false)
			doc := e.ArgumentObjectBuilder()
			doc.PutRecordID(appdef.SystemField_ID, 1)
			doc.PutInt32("RequiredField", 7)
			rec := doc.ChildBuilder("child")
			rec.PutRecordID(appdef.SystemField_ID, 1) // <- error here
			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrRecordIDUniqueViolationError),
				require.HasAll(doc, rec, 1))
		})

		t.Run("error if ref to unknown id", func(t *testing.T) {
			e := oDocEvent(false)
			const unknownID = istructs.RecordID(7)
			doc := e.ArgumentObjectBuilder()
			doc.PutRecordID(appdef.SystemField_ID, 1)
			doc.PutInt32("RequiredField", 7)
			doc.PutRecordID("RefField", unknownID) // <- error here
			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrIDNotFoundError),
				require.HasAll(doc, "RefField", unknownID))
		})

		t.Run("error if ref to id from invalid target QName", func(t *testing.T) {
			e := oDocEvent(false)
			doc := e.ArgumentObjectBuilder()
			doc.PutRecordID(appdef.SystemField_ID, 1)
			doc.PutInt32("RequiredField", 7)
			doc.PutRecordID("RefField", 1) // <- error here
			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrWrongRecordIDError),
				require.HasAll(doc, "RefField", 1))
		})
	})

	t.Run("error if invalid argument QName", func(t *testing.T) {
		e := oDocEvent(false)
		doc := e.ArgumentObjectBuilder()

		doc.(interface{ clear() }).clear()

		doc.PutQName(appdef.SystemField_QName, rec1Name) // <- error here
		doc.PutRecordID(appdef.SystemField_ID, 1)
		_, err := e.BuildRawEvent()
		require.Error(err, require.Is(ErrWrongTypeError),
			require.Has("event «test.document» argument uses wrong type «test.record1», expected «test.document»"))
	})

	t.Run("error if invalid unlogged argument QName", func(t *testing.T) {
		e := oDocEvent(false)
		doc := e.ArgumentObjectBuilder()
		doc.PutRecordID(appdef.SystemField_ID, 1)
		doc.PutInt32("RequiredField", 7)

		unl := e.ArgumentUnloggedObjectBuilder()
		unl.PutQName(appdef.SystemField_QName, objName) // <- error here

		_, err := e.BuildRawEvent()
		require.Error(err, require.Is(ErrWrongTypeError),
			require.Has("event «test.document» unlogged argument uses wrong type «test.object»"))
	})

	t.Run("error if argument not valid", func(t *testing.T) {

		t.Run("error if misses required field", func(t *testing.T) {
			e := oDocEvent(false)
			doc := e.ArgumentObjectBuilder()
			doc.PutRecordID(appdef.SystemField_ID, 1)
			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrFieldIsEmptyError),
				require.HasAll(doc, "RequiredField"))
		})

		t.Run("error if required ref field filled with NullRecordID", func(t *testing.T) {
			e := oDocEvent(false)
			doc := e.ArgumentObjectBuilder()
			doc.PutRecordID(appdef.SystemField_ID, 1)
			doc.PutInt32("RequiredField", 7)
			rec := doc.ChildBuilder("child2")
			rec.PutRecordID(appdef.SystemField_ID, 2)
			rec.PutRecordID("RequiredRefField", istructs.NullRecordID) // <- error here
			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrWrongRecordIDError),
				require.HasAll(rec, "RequiredRefField"))
		})

		t.Run("error if corrupted argument container structure", func(t *testing.T) {

			t.Run("error if min occurs violated", func(t *testing.T) {
				e := oDocEvent(false)
				doc := e.ArgumentObjectBuilder()
				doc.PutRecordID(appdef.SystemField_ID, 1)
				doc.PutInt32("RequiredField", 7)

				_, err := e.BuildRawEvent()
				require.Error(err, require.Is(ErrMinOccursViolationError),
					require.HasAll(doc, "child", 0, 1))
			})

			t.Run("error if max occurs exceeded", func(t *testing.T) {
				t.Skip("AIR-5387: runtime maximum-occurrence validation is disabled for ODoc containers; retained to document the previous behavior")

				e := oDocEvent(false)
				doc := e.ArgumentObjectBuilder()
				doc.PutRecordID(appdef.SystemField_ID, 1)
				doc.PutInt32("RequiredField", 7)

				doc.ChildBuilder("child").
					PutRecordID(appdef.SystemField_ID, 2)

				doc.ChildBuilder("child"). // <- error here
								PutRecordID(appdef.SystemField_ID, 3)

				_, err := e.BuildRawEvent()
				require.Error(err, require.Is(ErrMaxOccursViolationError),
					require.HasAll(doc, "child", 2, 1))
			})

			t.Run("error if unknown container used", func(t *testing.T) {
				e := oDocEvent(false)
				doc := e.ArgumentObjectBuilder()
				doc.PutRecordID(appdef.SystemField_ID, 1)
				doc.PutInt32("RequiredField", 7)

				rec := doc.ChildBuilder("child")
				rec.PutRecordID(appdef.SystemField_ID, 2)
				rec.PutString(appdef.SystemField_Container, "objChild") // <- error here
				_, err := e.BuildRawEvent()
				require.Error(err, require.Is(ErrNameNotFoundError),
					require.HasAll(doc, "objChild"))
			})

			t.Run("error if invalid QName used for container", func(t *testing.T) {
				e := oDocEvent(false)
				doc := e.ArgumentObjectBuilder()
				doc.PutRecordID(appdef.SystemField_ID, 1)
				doc.PutInt32("RequiredField", 7)

				rec := doc.ChildBuilder("child")
				rec.PutRecordID(appdef.SystemField_ID, 2)
				rec.PutString(appdef.SystemField_Container, "child2") // <- error here
				_, err := e.BuildRawEvent()
				require.Error(err, require.Is(ErrWrongTypeError),
					require.Has("ODoc «test.document» child[0] ORecord «child2: test.record1» has wrong type name, expected «test.record2»"))
			})

			t.Run("error if wrong parent ID", func(t *testing.T) {
				e := oDocEvent(false)
				doc := e.ArgumentObjectBuilder()
				doc.PutRecordID(appdef.SystemField_ID, 1)
				doc.PutInt32("RequiredField", 7)

				rec := doc.ChildBuilder("child")
				rec.PutRecordID(appdef.SystemField_ID, 2)
				rec.PutRecordID(appdef.SystemField_ParentID, 2) // <- error here
				_, err := e.BuildRawEvent()
				require.Error(err, require.Is(ErrWrongRecordIDError),
					require.HasAll(doc, "child", 0, rec, 2, 1))
			})

			t.Run("should ok if parent ID if omitted", func(t *testing.T) {
				e := oDocEvent(false)
				doc := e.ArgumentObjectBuilder()
				doc.PutRecordID(appdef.SystemField_ID, 1)
				doc.PutInt32("RequiredField", 7)

				rec := doc.ChildBuilder("child")
				rec.PutRecordID(appdef.SystemField_ID, 2)
				rec.PutRecordID(appdef.SystemField_ParentID, istructs.NullRecordID) // <- to restore omitted parent ID
				_, err := e.BuildRawEvent()
				require.NoError(err)

				t.Run("check restored parent ID", func(t *testing.T) {
					d, err := doc.Build()
					require.NoError(err)
					cnt := 0
					for c := range d.Children("child") {
						cnt++
						require.EqualValues(1, c.AsRecordID(appdef.SystemField_ParentID))
					}
					require.Equal(1, cnt)
				})
			})
		})
	})
}

func Test_EventContainerOccurrences(t *testing.T) {
	require := require.New(t)

	for _, test := range []struct {
		name              string
		items             int
		soldArticles      int
		nestedChildren    int
		minItems          appdef.Occurs
		minNestedChildren appdef.Occurs
		missingField      bool
		expectedError     error
		expectedCode      int
	}{
		{name: "accepts large ODoc containers", items: 167, soldArticles: 165},
		{name: "accepts nested ORecord children above their maximum", items: 1, nestedChildren: 2},
		{name: "rejects missing required ODoc children", minItems: 1,
			expectedError: ErrMinOccursViolationError, expectedCode: ECode_InvalidOccursMin},
		{name: "rejects missing required ORecord children", items: 1, minNestedChildren: 1,
			expectedError: ErrMinOccursViolationError, expectedCode: ECode_InvalidOccursMin},
		{name: "validates required fields beyond the ODoc maximum", items: 101, missingField: true,
			expectedError: ErrFieldIsEmptyError, expectedCode: ECode_EmptyData},
	} {
		t.Run(test.name, func(t *testing.T) {
			adb := builder.New()
			adb.AddPackage("test", "test.com/test")
			ws := adb.AddWorkspace(appdef.NewQName("test", "workspace"))
			ws.AddCDoc(appdef.NewQName("test", "WSDesc"))
			ws.SetDescriptor(appdef.NewQName("test", "WSDesc"))
			docName := appdef.NewQName("test", "bill")
			recName := appdef.NewQName("test", "item")
			childName := appdef.NewQName("test", "detail")
			ws.AddODoc(docName).
				AddContainer("items", recName, test.minItems, 100).
				AddContainer("sold_articles", recName, 0, 100)
			rec := ws.AddORecord(recName)
			rec.AddField("Value", appdef.DataKind_int32, true)
			rec.AddContainer("children", childName, test.minNestedChildren, 1)
			ws.AddORecord(childName).AddField("Value", appdef.DataKind_int32, true)

			cfgs := make(AppConfigsType)
			cfg := cfgs.AddBuiltInAppConfig(istructs.AppQName_test1_app1, adb)
			cfg.SetNumAppWorkspaces(istructs.DefaultNumAppWorkspaces)
			provider := Provide(cfgs, testTokensFactory(), simpleStorageProvider(), istructs.SequencesTrustLevel_0, nil)
			app, err := provider.BuiltIn(istructs.AppQName_test1_app1)
			require.NoError(err)
			e := app.Events().GetNewRawEventBuilder(istructs.NewRawEventBuilderParams{
				HandlingPartition: 1,
				PLogOffset:        1,
				Workspace:         1,
				WLogOffset:        1,
				QName:             docName,
				RegisteredAt:      123456789,
			})
			doc := e.ArgumentObjectBuilder()
			doc.PutRecordID(appdef.SystemField_ID, 1)
			id := istructs.RecordID(1)
			containers := []struct {
				name  string
				count int
			}{
				{"items", test.items},
				{"sold_articles", test.soldArticles},
			}
			for _, container := range containers {
				for i := range container.count {
					id++
					item := doc.ChildBuilder(container.name)
					item.PutRecordID(appdef.SystemField_ID, id)
					if !test.missingField || i < container.count-1 {
						item.PutInt32("Value", int32(i))
					}
					for j := range test.nestedChildren {
						id++
						child := item.ChildBuilder("children")
						child.PutRecordID(appdef.SystemField_ID, id)
						child.PutInt32("Value", int32(j))
					}
				}
			}

			event, err := e.BuildRawEvent()
			if test.expectedError != nil {
				require.ErrorIs(err, test.expectedError)
				var validationErr ValidateError
				require.ErrorAs(err, &validationErr)
				require.Equal(test.expectedCode, validationErr.Code())
				return
			}
			require.NoError(err)
			for _, container := range containers {
				actual := 0
				for item := range event.ArgumentObject().Children(container.name) {
					require.Equal(int32(actual), item.AsInt32("Value"))
					actual++
					actualNested := 0
					for child := range item.Children("children") {
						require.Equal(int32(actualNested), child.AsInt32("Value"))
						actualNested++
					}
					require.Equal(test.nestedChildren, actualNested)
				}
				require.Equal(container.count, actual)
			}
		})
	}
}

func Test_ValidSysCudEvent(t *testing.T) {
	require := require.New(t)

	appName := istructs.AppQName_test1_app1

	adb := builder.New()
	adb.AddPackage("test", "test.com/test")

	wsName := appdef.NewQName("test", "workspace")
	wsDescName := appdef.NewQName("test", "WSDesc")

	docName := appdef.NewQName("test", "document")
	rec1Name := appdef.NewQName("test", "record1")
	rec2Name := appdef.NewQName("test", "record2")

	objName := appdef.NewQName("test", "object")

	t.Run("should be ok to build test application", func(t *testing.T) {
		wsb := adb.AddWorkspace(wsName)
		wsb.AddCDoc(wsDescName)
		wsb.SetDescriptor(wsDescName)
		doc := wsb.AddCDoc(docName)
		doc.
			AddField("RequiredField", appdef.DataKind_int32, true).
			AddRefField("RefField", false, rec1Name)
		doc.
			AddContainer("child", rec1Name, 0, appdef.Occurs_Unbounded).
			AddContainer("child2", rec2Name, 0, appdef.Occurs_Unbounded)

		_ = wsb.AddCRecord(rec1Name)
		_ = wsb.AddCRecord(rec2Name)

		obj := wsb.AddObject(objName)
		obj.AddContainer("objChild", objName, 0, appdef.Occurs_Unbounded)
	})

	cfgs := make(AppConfigsType, 1)
	cfg := cfgs.AddBuiltInAppConfig(appName, adb)
	cfg.SetNumAppWorkspaces(istructs.DefaultNumAppWorkspaces)

	provider := Provide(cfgs, testTokensFactory(), simpleStorageProvider(), istructs.SequencesTrustLevel_0, nil)

	app, err := provider.BuiltIn(appName)
	require.NoError(err)

	cudRawEvent := func(sync bool) istructs.IRawEventBuilder {
		var b istructs.IRawEventBuilder
		if sync {
			b = app.Events().GetSyncRawEventBuilder(
				istructs.SyncRawEventBuilderParams{
					HandlingPartition: 25,
					PLogOffset:        100500,
					Workspace:         1,
					WLogOffset:        1050,
					QName:             istructs.QNameCommandCUD,
					RegisteredAt:      123456789,
					Device:            1,
					SyncedAt:          123456789,
				})
		} else {
			b = app.Events().GetNewRawEventBuilder(
				istructs.NewRawEventBuilderParams{
					HandlingPartition: 25,
					PLogOffset:        100500,
					Workspace:         1,
					WLogOffset:        1050,
					QName:             istructs.QNameCommandCUD,
					RegisteredAt:      123456789,
				})
		}
		return b
	}

	testDocRec := func(id istructs.RecordID) istructs.IRecord {
		r := newRecord(cfg)
		r.PutQName(appdef.SystemField_QName, docName)
		r.PutRecordID(appdef.SystemField_ID, id)
		r.PutInt32("RequiredField", 7)
		require.NoError(r.build())
		return r
	}

	t.Run("error if empty CUD", func(t *testing.T) {
		e := cudRawEvent(false)
		_, err := e.BuildRawEvent()
		require.Error(err, require.Is(ErrCUDsMissedError), require.Has(e))
	})

	t.Run("should be error if empty CUD QName", func(t *testing.T) {
		e := cudRawEvent(false)
		_ = e.CUDBuilder().Create(appdef.NullQName) // <- error here
		_, err := e.BuildRawEvent()
		require.Error(err, require.Is(ErrUnexpectedTypeError),
			require.HasAll(istructs.QNameCommandCUD, "null row"))
	})

	t.Run("should be error if wrong CUD type kind", func(t *testing.T) {
		e := cudRawEvent(false)
		_ = e.CUDBuilder().Create(objName) // <- error here
		_, err := e.BuildRawEvent()
		require.Error(err, require.Is(ErrUnexpectedTypeError),
			require.HasAll(istructs.QNameCommandCUD, objName))
	})

	t.Run("test raw IDs in CUD.Create", func(t *testing.T) {

		t.Run("should require for new raw event", func(t *testing.T) {
			const badID = istructs.RecordID(123456789012345)
			e := cudRawEvent(false)
			rec := e.CUDBuilder().Create(docName)
			rec.PutRecordID(appdef.SystemField_ID, badID) // <- error here
			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrRawRecordIDRequiredError),
				require.HasAll(docName, appdef.SystemField_ID, badID))
		})

		t.Run("no error for sync events", func(t *testing.T) {
			e := cudRawEvent(true)
			d := e.CUDBuilder().Create(docName)
			d.PutRecordID(appdef.SystemField_ID, 123456789012345)
			d.PutInt32("RequiredField", 1)
			_, err := e.BuildRawEvent()
			require.NoError(err)
		})
	})

	t.Run("should be error if raw id in CUD.Update", func(t *testing.T) {
		e := cudRawEvent(false)
		_ = e.CUDBuilder().Update(testDocRec(1)) // <- error here
		_, err := e.BuildRawEvent()
		require.Error(err, require.Is(ErrUnexpectedRawRecordIDError),
			require.HasAll(docName, appdef.SystemField_ID, 1))
	})

	t.Run("should be error if ID duplication", func(t *testing.T) {

		t.Run("raw ID duplication", func(t *testing.T) {
			e := cudRawEvent(false)
			d := e.CUDBuilder().Create(docName)
			d.PutRecordID(appdef.SystemField_ID, 1)
			d.PutInt32("RequiredField", 7)

			r := e.CUDBuilder().Create(rec1Name)
			r.PutRecordID(appdef.SystemField_ParentID, 1)
			r.PutString(appdef.SystemField_Container, "child")
			r.PutRecordID(appdef.SystemField_ID, 1) // <- error here

			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrRecordIDUniqueViolationError),
				require.HasAll(d, r, 1))
		})

		t.Run("storage ID duplication in Update", func(t *testing.T) {
			e := cudRawEvent(true)

			const dupID = istructs.RecordID(123456789012345)
			c := e.CUDBuilder().Create(docName)
			c.PutRecordID(appdef.SystemField_ID, dupID)
			c.PutInt32("RequiredField", 7)

			u := e.CUDBuilder().Update(testDocRec(dupID)) // <- error here
			u.PutInt32("RequiredField", 7)

			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrRecordIDUniqueViolationError),
				require.HasAll(c, u, dupID))
		})

	})

	t.Run("should be error if invalid ID refs", func(t *testing.T) {

		t.Run("should be error if unknown ID refs", func(t *testing.T) {
			e := cudRawEvent(false)
			d := e.CUDBuilder().Create(docName)
			const unknownID = istructs.RecordID(7)
			d.PutRecordID(appdef.SystemField_ID, 1)
			d.PutInt32("RequiredField", 1)
			d.PutRecordID("RefField", unknownID) // <- error here

			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrIDNotFoundError),
				require.Has(docName), require.Has("RefField"), require.Has(unknownID))
		})

		t.Run("should be error if ID refs to invalid QName", func(t *testing.T) {
			e := cudRawEvent(false)
			d := e.CUDBuilder().Create(docName)
			d.PutRecordID(appdef.SystemField_ID, 1)
			d.PutInt32("RequiredField", 1)
			d.PutRecordID("RefField", 1) // <- error here

			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrWrongRecordIDError),
				require.HasAll(docName, "RefField", 1))
		})

		t.Run("should be error if sys.Parent / sys.Container causes invalid hierarchy", func(t *testing.T) {

			t.Run("should be error if container unknown for specified ParentID", func(t *testing.T) {
				e := cudRawEvent(false)
				d := e.CUDBuilder().Create(docName)
				d.PutRecordID(appdef.SystemField_ID, 1)
				d.PutInt32("RequiredField", 1)

				r := e.CUDBuilder().Create(rec1Name)
				r.PutRecordID(appdef.SystemField_ID, 2)
				r.PutRecordID(appdef.SystemField_ParentID, 1)
				r.PutString(appdef.SystemField_Container, "objChild") // <- error here

				_, err := e.BuildRawEvent()
				require.Error(err, require.Is(ErrWrongRecordIDError),
					require.HasAll(d, r, 1, "objChild"))
			})

			t.Run("should be error if specified container has another QName", func(t *testing.T) {
				e := cudRawEvent(false)
				d := e.CUDBuilder().Create(docName)
				d.PutRecordID(appdef.SystemField_ID, 1)
				d.PutInt32("RequiredField", 1)

				c := e.CUDBuilder().Create(rec1Name)
				c.PutRecordID(appdef.SystemField_ID, 2)
				c.PutRecordID(appdef.SystemField_ParentID, 1)
				c.PutString(appdef.SystemField_Container, "child2") // <- error here

				_, err := e.BuildRawEvent()
				require.Error(err, require.Is(ErrWrongRecordIDError),
					require.HasAll(d, c, 1, "child2", rec1Name, rec2Name))
			})
		})
	})
}

func Test_ValidCommandEvent(t *testing.T) {
	require := require.New(t)

	appName := istructs.AppQName_test1_app1

	adb := builder.New()
	adb.AddPackage("test", "test.com/test")

	wsb := adb.AddWorkspace(appdef.NewQName("test", "workspace"))
	wsb.AddCDoc(appdef.NewQName("test", "WSDesc"))
	wsb.SetDescriptor(appdef.NewQName("test", "WSDesc"))

	cmdName := appdef.NewQName("test", "command")
	oDocName := appdef.NewQName("test", "ODocument")
	wDocName := appdef.NewQName("test", "WDocument")

	t.Run("should be ok to build test application", func(t *testing.T) {
		oDoc := wsb.AddODoc(oDocName)
		oDoc.AddRefField("RefField", false)

		wDoc := wsb.AddWDoc(wDocName)
		wDoc.AddRefField("RefField", false, oDocName)

		wsb.AddCommand(cmdName).SetParam(oDocName).SetResult(wDocName)
	})

	cfgs := make(AppConfigsType, 1)
	cfg := cfgs.AddBuiltInAppConfig(appName, adb)
	cfg.SetNumAppWorkspaces(istructs.DefaultNumAppWorkspaces)
	cfg.Resources.Add(NewCommandFunction(cmdName, NullCommandExec))

	provider := Provide(cfgs, testTokensFactory(), simpleStorageProvider(), istructs.SequencesTrustLevel_0, nil)

	app, err := provider.BuiltIn(appName)
	require.NoError(err)

	eventBuilder := func(sync bool) istructs.IRawEventBuilder {
		var b istructs.IRawEventBuilder
		if sync {
			b = app.Events().GetSyncRawEventBuilder(
				istructs.SyncRawEventBuilderParams{
					HandlingPartition: 25,
					PLogOffset:        100500,
					Workspace:         1,
					WLogOffset:        1050,
					QName:             cmdName,
					RegisteredAt:      123456789,
					Device:            1,
					SyncedAt:          123456789,
				})
		} else {
			b = app.Events().GetNewRawEventBuilder(
				istructs.NewRawEventBuilderParams{
					HandlingPartition: 25,
					PLogOffset:        100500,
					Workspace:         1,
					WLogOffset:        1050,
					QName:             cmdName,
					RegisteredAt:      123456789,
				})
		}
		return b
	}

	t.Run("should be ok to ref from result to argument", func(t *testing.T) {
		e := eventBuilder(false)
		obj := e.ArgumentObjectBuilder()
		obj.PutRecordID(appdef.SystemField_ID, 1)
		res := e.CUDBuilder().Create(wDocName)
		res.PutRecordID(appdef.SystemField_ID, 2)
		res.PutRecordID("RefField", 1)

		_, err := e.BuildRawEvent()
		require.NoError(err)
	})

	t.Run("should be error if repeatedly uses record ID", func(t *testing.T) {

		t.Run("repeated raw record ID in new event", func(t *testing.T) {
			e := eventBuilder(false)
			obj := e.ArgumentObjectBuilder()
			obj.PutRecordID(appdef.SystemField_ID, 1)
			res := e.CUDBuilder().Create(wDocName)
			res.PutRecordID(appdef.SystemField_ID, 1) // <- error here

			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrRecordIDUniqueViolationError),
				require.HasAll(obj, res, 1))
		})

		t.Run("repeated storage record ID in synced event", func(t *testing.T) {
			e := eventBuilder(false)
			dupID := istructs.RecordID(123456789012345)
			obj := e.ArgumentObjectBuilder()
			obj.PutRecordID(appdef.SystemField_ID, dupID)
			res := e.CUDBuilder().Create(wDocName)
			res.PutRecordID(appdef.SystemField_ID, dupID) // <- error here

			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrRecordIDUniqueViolationError),
				require.HasAll(obj, res, dupID))
		})
	})

	t.Run("should be error if invalid references", func(t *testing.T) {

		t.Run("should be error to ref from argument to result", func(t *testing.T) {
			e := eventBuilder(false)
			resultID := istructs.RecordID(7)
			obj := e.ArgumentObjectBuilder()
			obj.PutRecordID(appdef.SystemField_ID, 1)
			obj.PutRecordID("RefField", resultID)

			res := e.CUDBuilder().Create(wDocName)
			res.PutRecordID(appdef.SystemField_ID, resultID)

			_, err := e.BuildRawEvent()
			require.Error(err, require.Is(ErrIDNotFoundError),
				require.Has(obj), require.Has("RefField"), require.Has(resultID))
		})

	})
}

func Test_IObjectBuilderBuild(t *testing.T) {
	require := require.New(t)

	appName := istructs.AppQName_test1_app1

	adb := builder.New()
	adb.AddPackage("test", "test.com/test")

	wsb := adb.AddWorkspace(appdef.NewQName("test", "workspace"))
	wsb.AddCDoc(appdef.NewQName("test", "WSDesc"))
	wsb.SetDescriptor(appdef.NewQName("test", "WSDesc"))

	docName := appdef.NewQName("test", "document")
	recName := appdef.NewQName("test", "record")
	childName := appdef.NewQName("test", "child")
	objName := appdef.NewQName("test", "object")
	cDocName := appdef.NewQName("test", "cdoc")
	cRecName := appdef.NewQName("test", "crecord")

	t.Run("should be ok to build test application", func(t *testing.T) {
		oDoc := wsb.AddODoc(docName)
		oDoc.AddField("RequiredField", appdef.DataKind_string, true)
		oDoc.AddContainer("child", recName, 0, appdef.Occurs_Unbounded)
		oDoc.AddContainer("bounded", recName, 0, 1)
		wsb.AddORecord(recName).AddContainer("nested", childName, 0, 1)
		wsb.AddORecord(childName).AddField("Value", appdef.DataKind_int32, true)
		wsb.AddObject(objName).AddContainer("child", objName, 0, 1)
		wsb.AddCDoc(cDocName).AddContainer("child", cRecName, 0, 1)
		wsb.AddCRecord(cRecName)
	})

	cfgs := make(AppConfigsType, 1)
	cfg := cfgs.AddBuiltInAppConfig(appName, adb)
	cfg.SetNumAppWorkspaces(istructs.DefaultNumAppWorkspaces)

	provider := Provide(cfgs, testTokensFactory(), simpleStorageProvider(), istructs.SequencesTrustLevel_0, nil)

	app, err := provider.BuiltIn(appName)
	require.NoError(err)

	eventBuilder := func() istructs.IRawEventBuilder {
		return app.Events().GetSyncRawEventBuilder(
			istructs.SyncRawEventBuilderParams{
				HandlingPartition: 25,
				PLogOffset:        100500,
				Workspace:         1,
				WLogOffset:        1050,
				QName:             docName,
				RegisteredAt:      123456789,
				Device:            1,
				SyncedAt:          123456789,
			})
	}

	for _, test := range []struct {
		name           string
		children       int
		nestedChildren int
	}{
		{name: "accepts standalone ODoc children above their maximum", children: 2},
		{name: "accepts nested ORecord children in a standalone ODoc", children: 1, nestedChildren: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := app.ObjectBuilder(docName)
			doc.PutRecordID(appdef.SystemField_ID, 1)
			doc.PutString("RequiredField", "value")
			for i := range test.children {
				rec := doc.ChildBuilder("bounded")
				rec.PutRecordID(appdef.SystemField_ID, istructs.RecordID(i+2))
				for j := range test.nestedChildren {
					child := rec.ChildBuilder("nested")
					child.PutRecordID(appdef.SystemField_ID, istructs.RecordID(j+10))
					child.PutInt32("Value", int32(j+1))
				}
			}

			object, err := doc.Build()
			require.NoError(err)
			require.Equal("value", object.AsString("RequiredField"))
			actual := 0
			for rec := range object.Children("bounded") {
				require.Equal(istructs.RecordID(actual+2), rec.AsRecord().ID())
				actual++
				actualNested := 0
				for child := range rec.Children("nested") {
					actualNested++
					require.Equal(int32(actualNested), child.AsInt32("Value"))
				}
				require.Equal(test.nestedChildren, actualNested)
			}
			require.Equal(test.children, actual)
		})
	}

	for _, name := range []appdef.QName{objName, cDocName} {
		t.Run("rejects excessive children for "+name.String(), func(t *testing.T) {
			doc := app.ObjectBuilder(name)
			if name == cDocName {
				doc.PutRecordID(appdef.SystemField_ID, 1)
			}
			for i := range 2 {
				child := doc.ChildBuilder("child")
				if name == cDocName {
					child.PutRecordID(appdef.SystemField_ID, istructs.RecordID(i+2))
				}
			}

			_, err := doc.Build()
			require.ErrorIs(err, ErrMaxOccursViolationError)
			var validationErr ValidateError
			require.ErrorAs(err, &validationErr)
			require.Equal(ECode_InvalidOccursMax, validationErr.Code())
		})
	}

	t.Run("should be error if required field is empty", func(t *testing.T) {
		b := eventBuilder()
		d := b.ArgumentObjectBuilder()
		_, err := d.Build()
		require.Error(err, require.Is(ErrFieldIsEmptyError),
			require.HasAll(d, "RequiredField"))
	})

	t.Run("should be error if builder has empty type name", func(t *testing.T) {
		b := eventBuilder()
		d := b.ArgumentObjectBuilder()
		d.(*objectType).clear()
		_, err := d.Build()
		require.Error(err, require.Is(ErrNameMissedError), require.Has("empty type name"))
	})

	t.Run("should be error if builder has wrong type name", func(t *testing.T) {
		b := eventBuilder()
		d := b.ArgumentObjectBuilder()
		d.(*objectType).clear()
		d.PutQName(appdef.SystemField_QName, recName) // <- error here
		_, err := d.Build()
		require.Error(err, require.Is(ErrUnexpectedTypeError), require.Has(recName))
	})

	t.Run("should be error if builder has errors in IDs", func(t *testing.T) {
		b := eventBuilder()
		d := b.ArgumentObjectBuilder()
		d.PutRecordID(appdef.SystemField_ID, 1)
		r := d.ChildBuilder("child")
		r.PutRecordID(appdef.SystemField_ID, 1) // <- error here
		_, err := d.Build()
		require.Error(err, require.Is(ErrRecordIDUniqueViolationError),
			require.HasAll(d, r, 1))
	})
}

func Test_VerifiedFields(t *testing.T) {
	require := require.New(t)
	test := newTest()

	objName := appdef.NewQName("test", "obj")

	adb := builder.New()
	adb.AddPackage("test", "test.com/test")

	wsb := adb.AddWorkspace(appdef.NewQName("test", "workspace"))
	wsb.AddCDoc(appdef.NewQName("test", "WSDesc"))
	wsb.SetDescriptor(appdef.NewQName("test", "WSDesc"))

	t.Run("should be ok to build application", func(t *testing.T) {
		wsb.AddObject(objName).
			AddField("int32", appdef.DataKind_int32, true).
			AddField("email", appdef.DataKind_string, false).
			SetFieldVerify("email", appdef.VerificationKind_EMail).
			AddField("age", appdef.DataKind_int32, false).
			SetFieldVerify("age", appdef.VerificationKind_Any...)
	})

	cfgs := make(AppConfigsType, 1)
	cfg := cfgs.AddBuiltInAppConfig(test.appName, adb)
	cfg.SetNumAppWorkspaces(istructs.DefaultNumAppWorkspaces)

	email := "test@test.io"

	tokens := testTokensFactory().New(test.appName)
	asp := Provide(cfgs, testTokensFactory(), simpleStorageProvider(), istructs.SequencesTrustLevel_0, nil)
	_, err := asp.BuiltIn(test.appName) // need to set cfg.app because IAppTokens are taken from cfg.app
	require.NoError(err)

	t.Run("test row verification", func(t *testing.T) {

		t.Run("ok verified value type in token", func(t *testing.T) {
			okEmailToken := func() string {
				p := payloads.VerifiedValuePayload{
					VerificationKind: appdef.VerificationKind_EMail,
					Entity:           objName,
					Field:            "email",
					Value:            email,
				}
				token, err := tokens.IssueToken(time.Minute, &p)
				require.NoError(err)
				return token
			}()

			okAgeToken := func() string {
				p := payloads.VerifiedValuePayload{
					VerificationKind: appdef.VerificationKind_Phone,
					Entity:           objName,
					Field:            "age",
					Value:            7,
				}
				token, err := tokens.IssueToken(time.Minute, &p)
				require.NoError(err)
				return token
			}()

			row := makeObject(cfg, objName, nil)
			row.PutInt32("int32", 1)
			row.PutString("email", okEmailToken)
			row.PutString("age", okAgeToken)

			_, err := row.Build()
			require.NoError(err)
		})

		t.Run("error if not token, but not string value", func(t *testing.T) {

			row := makeObject(cfg, objName, nil)
			row.PutInt32("int32", 1)
			row.PutInt32("age", 7) //<- verified field

			_, err := row.Build()
			require.Error(err, require.Is(ErrWrongFieldTypeError), require.Has("age"))
		})

		t.Run("error if not a token, but plain string value", func(t *testing.T) {

			row := makeObject(cfg, objName, nil)
			row.PutInt32("int32", 1)
			row.PutString("email", email)

			_, err := row.Build()
			require.ErrorIs(err, itokens.ErrInvalidToken)
		})

		t.Run("error if malformed token clarifies entity and field", func(t *testing.T) {

			row := makeObject(cfg, objName, nil)
			row.PutInt32("int32", 1)
			row.PutString("email", "this-is-not-a-jwt")

			_, err := row.Build()
			require.Error(err, require.Is(itokens.ErrInvalidToken), require.HasAll(objName, "email", "verification token"))
		})

		t.Run("error if unexpected token kind", func(t *testing.T) {
			ukToken := func() string {
				p := payloads.VerifiedValuePayload{
					VerificationKind: appdef.VerificationKind_Phone,
					Entity:           objName,
					Field:            "email",
					Value:            email,
				}
				token, err := tokens.IssueToken(time.Minute, &p)
				require.NoError(err)
				return token
			}()

			row := makeObject(cfg, objName, nil)
			row.PutInt32("int32", 1)
			row.PutString("email", ukToken)

			_, err := row.Build()
			require.Error(err, require.Is(ErrInvalidVerificationKindError),
				require.HasAll(objName, "email", "Phone"))
		})

		t.Run("error if wrong verified entity in token", func(t *testing.T) {
			weToken := func() string {
				p := payloads.VerifiedValuePayload{
					VerificationKind: appdef.VerificationKind_EMail,
					Entity:           appdef.NewQName("test", "other"),
					Field:            "email",
					Value:            email,
				}
				token, err := tokens.IssueToken(time.Minute, &p)
				require.NoError(err)
				return token
			}()

			row := makeObject(cfg, objName, nil)
			row.PutInt32("int32", 1)
			row.PutString("email", weToken)

			_, err := row.Build()
			require.Error(err, require.Is(ErrInvalidNameError), require.Has("test.other"), require.Has(objName))
		})

		t.Run("error if wrong verified field in token", func(t *testing.T) {
			wfToken := func() string {
				p := payloads.VerifiedValuePayload{
					VerificationKind: appdef.VerificationKind_EMail,
					Entity:           objName,
					Field:            "otherField",
					Value:            email,
				}
				token, err := tokens.IssueToken(time.Minute, &p)
				require.NoError(err)
				return token
			}()

			row := makeObject(cfg, objName, nil)
			row.PutInt32("int32", 1)
			row.PutString("email", wfToken)

			_, err := row.Build()
			require.Error(err, require.Is(ErrInvalidNameError), require.Has("otherField"), require.Has("email"))
		})

		t.Run("error if wrong verified value type in token", func(t *testing.T) {
			wtToken := func() string {
				p := payloads.VerifiedValuePayload{
					VerificationKind: appdef.VerificationKind_EMail,
					Entity:           objName,
					Field:            "email",
					Value:            3.141592653589793238,
				}
				token, err := tokens.IssueToken(time.Minute, &p)
				require.NoError(err)
				return token
			}()

			row := makeObject(cfg, objName, nil)
			row.PutInt32("int32", 1)
			row.PutString("email", wtToken)

			_, err := row.Build()
			require.Error(err, require.Is(ErrWrongFieldTypeError), require.HasAll(row, "email"))
		})

	})
}

func Test_CharsFieldRestricts(t *testing.T) {
	require := require.New(t)
	test := newTest()

	objName := appdef.NewQName("test", "obj")

	adb := builder.New()

	t.Run("should be ok to build application", func(t *testing.T) {
		adb.AddPackage("test", "test.com/test")
		wsb := adb.AddWorkspace(appdef.NewQName("test", "workspace"))
		wsb.AddCDoc(appdef.NewQName("test", "WSDesc"))
		wsb.SetDescriptor(appdef.NewQName("test", "WSDesc"))

		s100Data := appdef.NewQName("test", "s100")
		emailData := appdef.NewQName("test", "email")
		mimeData := appdef.NewQName("test", "mime")

		wsb.AddData(s100Data, appdef.DataKind_string, appdef.NullQName,
			constraints.MinLen(1), constraints.MaxLen(100)).SetComment("string 1..100")

		_ = wsb.AddData(emailData, appdef.DataKind_string, s100Data,
			constraints.MinLen(6), constraints.Pattern(`^[\w-\.]+@([\w-]+\.)+[\w-]{2,4}$`))

		_ = wsb.AddData(mimeData, appdef.DataKind_bytes, appdef.NullQName,
			constraints.MinLen(4), constraints.MaxLen(4), constraints.Pattern(`^\w+$`))

		wsb.AddObject(objName).
			AddDataField("email", emailData, true).
			AddDataField("mime", mimeData, false)
	})

	cfgs := make(AppConfigsType, 1)
	cfg := cfgs.AddBuiltInAppConfig(test.appName, adb)
	cfg.SetNumAppWorkspaces(istructs.DefaultNumAppWorkspaces)

	asp := Provide(cfgs, testTokensFactory(), simpleStorageProvider(), istructs.SequencesTrustLevel_0, nil)
	_, err := asp.BuiltIn(test.appName)
	require.NoError(err)

	t.Run("test constraints", func(t *testing.T) {

		t.Run("should be ok check good value", func(t *testing.T) {
			row := makeObject(cfg, objName, nil)
			row.PutString("email", `test@test.io`)
			row.PutBytes("mime", []byte(`abcd`))

			_, err := row.Build()
			require.NoError(err)
		})

		t.Run("should be error if length constraint violated", func(t *testing.T) {
			row := makeObject(cfg, objName, nil)
			row.PutString("email", strings.Repeat("a", 97)+".com") // 97 + 4 = 101 : too long
			row.PutBytes("mime", []byte(`abc`))                    // 3 < 4 : too short

			_, err := row.Build()
			require.Error(err, require.Is(ErrDataConstraintViolationError),
				require.HasAll("email", "MaxLen: 100"),
				require.HasAll("mime", "MinLen: 4"))
		})

		t.Run("should be error if pattern restricted", func(t *testing.T) {
			row := makeObject(cfg, objName, nil)
			row.PutString("email", "naked@🔫.error")
			row.PutBytes("mime", []byte(`++++`))

			_, err := row.Build()
			require.ErrorIs(err, ErrDataConstraintViolationError)
			require.Error(err, require.Is(ErrDataConstraintViolationError),
				require.HasAll("email", "mime", "Pattern:"))
		})
	})
}
