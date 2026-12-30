/*
 * Copyright (c) 2024-present unTill Software Development Group B. V.
 * @author Michael Saigachenko
 */

package main

import (
	payloads "github.com/voedger/voedger/pkg/itokens-payloads"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/appdef"
	test "github.com/voedger/voedger/pkg/exttinygo/exttinygotests"
	"github.com/voedger/voedger/pkg/istructs"
	"github.com/voedger/voedger/pkg/state"
	"github.com/voedger/voedger/pkg/state/teststate"
)

const testPkg = "github.com/org/app/packages/mypkg"
const testWSID = istructs.WSID(1)

func Test_ActualizerStorages(t *testing.T) {
	newActualizer := func(t *testing.T) *test.TestAPI {
		t.Helper()
		api := test.NewTestAPI(teststate.ProcKind_Actualizer, testPkg,
			teststate.TestWorkspace{WorkspaceDescriptor: "TestWorkspaceDescriptor", WSID: testWSID})
		t.Cleanup(api.Release)
		return api
	}

	t.Run("projector writes the WLog count and command name to the view", func(t *testing.T) {
		test := newActualizer(t)
		firstOffset, _ := test.PutEvent(testWSID, appdef.NewFullQName(testPkg, "dummyCmd"), func(_ istructs.IObjectBuilder, _ istructs.ICUD) {})
		test.PutEvent(testWSID, appdef.NewFullQName(testPkg, "dummyCmd"), func(_ istructs.IObjectBuilder, _ istructs.ICUD) {})

		test.PutEvent(testWSID, appdef.NewFullQName(testPkg, "CmdToTestWlogStorage"), func(arg istructs.IObjectBuilder, _ istructs.ICUD) {
			arg.PutInt64("Offset", int64(firstOffset))
			arg.PutInt64("Count", int64(2))
		})

		ProjectorTestStorageWLog()
		test.RequireIntent(t, state.View, appdef.NewFullQName(testPkg, "Results"), func(_ istructs.IStateKeyBuilder) {}).Equal(func(value istructs.IStateValueBuilder) {
			value.PutInt32("IntVal", 2)
			value.PutQName("QNameVal", appdef.NewQName("tstpkg", "dummyCmd"))
		})
	})
	t.Run("projector uses the HTTP response and the secret for the email intent", func(t *testing.T) {
		test := newActualizer(t)
		test.PutSecret("smtpPassword", []byte("GOD"))
		test.PutHTTPMock(func(req teststate.HTTPRequest) (resp teststate.HTTPResponse, err error) {
			if req.Method == "GET" {
				return teststate.HTTPResponse{Status: 200, Body: []byte("Ivan")}, nil
			}
			return teststate.HTTPResponse{Status: 404, Body: []byte("Not Found")}, nil
		})
		ProjectorTestStorages()
		test.RequireIntent(t, state.SendMail, appdef.NullFullQName, func(email istructs.IStateKeyBuilder) {
			email.PutString("Host", "smtp.gmail.com")
			email.PutInt32("Port", 587)
			email.PutString("From", "no-reply@gmail.com")
			email.PutString("To", "email@gmail.com")
			email.PutString("Subject", "Test")
			email.PutString("Body", "TheBody")
			email.PutString("Username", "Ivan")
			email.PutString("Password", "GOD")
		}).Exists()
	})
}

func Test_CommandStorages(t *testing.T) {
	require := require.New(t)
	test := test.NewTestAPI(
		teststate.ProcKind_CommandProcessor,
		testPkg,
		teststate.TestWorkspace{WorkspaceDescriptor: "TestWorkspaceDescriptor", WSID: testWSID})
	t.Cleanup(test.Release)

	// Create a Doc1 record
	_, newIds := test.PutEvent(testWSID, appdef.NewFullQName(testPkg, "dummyCmd"), func(_ istructs.IObjectBuilder, cud istructs.ICUD) {
		c := cud.Create(appdef.NewQName("tstpkg", "Doc1"))
		c.PutRecordID(appdef.SystemField_ID, 1)
		c.PutInt32("Value", 42)
	})
	require.Len(newIds, 1)

	test.PutEvent(testWSID, appdef.NewFullQName(testPkg, "CommandTestStorages"), func(arg istructs.IObjectBuilder, _ istructs.ICUD) {
		arg.PutInt64("IdToRead", int64(newIds[0]))
	})
	test.PutRequestSubject(payloads.PrincipalPayload{SubjectKind: istructs.SubjectKind_User, ProfileWSID: testWSID, Login: "ivan@gmail.com"}, "atoken")
	CommandTestStorages()

	test.RequireIntent(t, state.Result, appdef.NullFullQName, func(_ istructs.IStateKeyBuilder) {}).Equal(func(value istructs.IStateValueBuilder) {
		value.PutInt32("ReadValue", 42)
		value.PutString("ReadName", "ivan@gmail.com")
		value.PutInt64("ReadWSID", int64(testWSID))
		value.PutInt32("ReadKind", int32(istructs.SubjectKind_User))
		value.PutString("ReadToken", "atoken")
	})

	test.RequireIntent(t, state.Record, appdef.NewFullQName(testPkg, "Doc1"), func(_ istructs.IStateKeyBuilder) {}).Equal(func(value istructs.IStateValueBuilder) {
		value.PutInt32("Value", 43)
	})
}
