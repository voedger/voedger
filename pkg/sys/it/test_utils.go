/*
 * Copyright (c) 2022-present unTill Pro, Ltd.
 */

package sys_it

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/coreutils/federation"
	"github.com/voedger/voedger/pkg/goutils/httpu"
	"github.com/voedger/voedger/pkg/goutils/jsonu"
	"github.com/voedger/voedger/pkg/istructs"
	"github.com/voedger/voedger/pkg/sys/invite"
	"github.com/voedger/voedger/pkg/sys/sqlquery"
	"github.com/voedger/voedger/pkg/sys/verifier"
	it "github.com/voedger/voedger/pkg/vit"
)

const awaitTime = 100 * time.Millisecond

func InitiateEmailVerification(vit *it.VIT, prn *it.Principal, entity appdef.QName, field, email string, targetWSID istructs.WSID, opts ...httpu.ReqOptFunc) (token, code string) {
	vit.T.Helper()
	resp := vit.QueryApp(prn.AppQName, prn.ProfileWSID, verifier.QNameQueryInitiateEmailVerification, map[string]any{
		"Entity": entity, "Field": field, "Email": email, "TargetWSID": targetWSID,
	}, opts...)
	return resp.Result()["VerificationToken"].(string), captureVerificationCode(vit)
}

func InitiateEmailVerificationFunc(vit *it.VIT, f func() *federation.FuncResponse) (token, code string) {
	resp := f()
	return resp.SectionRow()[0].(string), captureVerificationCode(vit)
}

func captureVerificationCode(vit *it.VIT) string {
	vit.T.Helper()
	emailMessage := vit.CaptureEmail()
	code := regexp.MustCompile(`\d{6}`).FindString(emailMessage.Body)
	require.NotEmpty(vit.T, code, "expected a six-digit verification code in the email")
	return code
}

func WaitForIndexOffset(vit *it.VIT, ws *it.AppWorkspace, index appdef.QName, offset istructs.Offset) {
	deadline := time.Now().Add(time.Second)
	now := vit.Now().UTC()
	query := fmt.Sprintf("select LastOffset from %s where Year = %d and DayOfYear = %d", index, now.Year(), now.YearDay())

	for time.Now().Before(deadline) {
		resp := vit.WaitFor(func() *federation.FuncResponse {
			return vit.QueryApp(ws.AppQName(), ws.WSID, sqlquery.QNameQrySqlQuery, map[string]any{"Query": query}, httpu.WithAuthorizeBy(ws.Owner.Token))
		})

		var row struct {
			LastOffset istructs.Offset
		}
		require.NoError(vit.T, json.Unmarshal([]byte(resp.Result()["Result"].(string)), &row))
		if row.LastOffset == offset {
			break
		}
	}
}

func InitiateInvitationByEMail(vit *it.VIT, ws *it.AppWorkspace, expireDatetime int64, email, initialRoles, inviteEmailTemplate, inviteEmailSubject string) (inviteID istructs.RecordID) {
	vit.T.Helper()
	body := jsonu.Jprintf(`{"args":{"Email":%q,"Roles":%q,"ExpireDatetime":%d,"EmailTemplate":%q,"EmailSubject":%q}}`,
		email, initialRoles, expireDatetime, inviteEmailTemplate, inviteEmailSubject)
	return vit.Func(it.WorkspacePath(ws.AppQName(), ws.WSID)+"/commands/sys.InitiateInvitationByEMail", body, httpu.WithAuthorizeBy(ws.Owner.Token)).NewID()
}

func InitiateJoinWorkspace(vit *it.VIT, ws *it.AppWorkspace, inviteID istructs.RecordID, login *it.Principal, verificationCode string, opts ...httpu.ReqOptFunc) {
	vit.T.Helper()
	opts = append(opts, httpu.WithAuthorizeBy(login.Token))
	body := jsonu.Jprintf(`{"args":{"InviteID":%d,"VerificationCode":%q}}`, inviteID, verificationCode)
	vit.Func(it.WorkspacePath(ws.AppQName(), ws.WSID)+"/commands/sys.InitiateJoinWorkspace", body, opts...)
}

func WaitForInviteState(vit *it.VIT, ws *it.AppWorkspace, inviteID istructs.RecordID, inviteStatesSeq ...invite.State) {
	deadline := it.TestDeadline()
	var actualInviteState invite.State
	path := fmt.Sprintf("%s/docs/sys.Invite/%d?keys=State", it.WorkspacePath(ws.AppQName(), ws.WSID), inviteID)
	for time.Now().Before(deadline) {
		resp := vit.GET(path, httpu.WithAuthorizeBy(ws.Owner.Token))
		var doc struct{ State invite.State }
		require.NoError(vit.T, json.Unmarshal([]byte(resp.Body), &doc))
		actualInviteState = doc.State
		if inviteStatesSeq[len(inviteStatesSeq)-1] == actualInviteState {
			return
		}
		if !slices.Contains(inviteStatesSeq, actualInviteState) {
			break
		}
	}
	_, file, line, _ := runtime.Caller(1)
	vit.T.Fatalf("%s:%d: invite %d is failed achieve the state %d. The last state was %d", file, line, inviteID, inviteStatesSeq[len(inviteStatesSeq)-1], actualInviteState)
}

type joinedWorkspaceDesc struct {
	id                    int64
	isActive              bool
	roles                 string
	invitingWorkspaceWSID istructs.WSID
	wsName                string
}

func findCDocJoinedWorkspaceByInvitingWorkspaceWSIDAndLogin(vit *it.VIT, invitingWorkspaceWSID istructs.WSID, login *it.Principal) joinedWorkspaceDesc {
	vit.T.Helper()
	path := it.WorkspacePath(login.AppQName, login.ProfileWSID) + "/cdocs/sys.JoinedWorkspace"
	resp := vit.Func(path, "", httpu.WithMethod(http.MethodGet), httpu.WithAuthorizeBy(login.Token))
	for _, row := range resp.QPv2Response {
		if istructs.WSID(row["InvitingWorkspaceWSID"].(float64)) == invitingWorkspaceWSID {
			return joinedWorkspaceDesc{
				id:                    int64(row[appdef.SystemField_ID].(float64)),
				isActive:              row[appdef.SystemField_IsActive].(bool),
				roles:                 row["Roles"].(string),
				invitingWorkspaceWSID: invitingWorkspaceWSID,
				wsName:                row["WSName"].(string),
			}
		}
	}
	vit.T.Fatalf("joined workspace %d not found in profile %d", invitingWorkspaceWSID, login.ProfileWSID)
	return joinedWorkspaceDesc{}
}
