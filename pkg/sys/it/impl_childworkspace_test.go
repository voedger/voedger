/*
 * Copyright (c) 2020-present unTill Pro, Ltd.
 */

package sys_it

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/goutils/httpu"
	"github.com/voedger/voedger/pkg/iauthnz"
	"github.com/voedger/voedger/pkg/iauthnzimpl"
	"github.com/voedger/voedger/pkg/istructs"
	payloads "github.com/voedger/voedger/pkg/itokens-payloads"
	"github.com/voedger/voedger/pkg/itokensjwt"
	it "github.com/voedger/voedger/pkg/vit"
)

func TestBasicUsage_ChildWorkspaces(t *testing.T) {
	require := require.New(t)
	vit := it.NewVIT(t, &it.SharedConfig_App1)
	defer vit.TearDown()

	parentWS := vit.WS(istructs.AppQName_test1_app1, "test_ws")
	wsName := vit.NextName()

	t.Run("404 not found on unexisting child workspace query", func(t *testing.T) {
		body := fmt.Sprintf(`
			{
				"args": {
					"WSName": %q
				},
				"elements":[
					{
						"fields":["WSID"]
					}
				]
			}`, wsName)
		resp := vit.PostWS(parentWS, "q.sys.QueryChildWorkspaceByName", body, httpu.Expect404())
		resp.Println()
	})

	t.Run("create child workspace", func(t *testing.T) {
		// init
		// note: creating workspace at non-main cluster is unsupported for now
		// because there are no AppWorkspaces in any cluster but Main (created automatically on VVM launch)
		// also GetAppWSID() uses MainCluser, not the target one
		body := fmt.Sprintf(`
			{
				"args": {
					"WSName": %q,
					"WSKind": "app1pkg.test_ws",
					"WSKindInitializationData": "{\"IntFld\": 10}",
					"TemplateName": "test_template",
					"WSClusterID": 1
				}
			}`, wsName)
		vit.PostWS(parentWS, "c.sys.InitChildWorkspace", body)

		// wait for finish
		childWS := vit.WaitForChildWorkspace(parentWS, wsName)
		require.Empty(childWS.WSError)
		require.Equal(wsName, childWS.Name)
		require.Equal(it.QNameApp1_TestWSKind, childWS.Kind)
		require.Equal(`{"IntFld": 10}`, childWS.InitDataJSON)
		require.Equal("test_template", childWS.TemplateName)
		require.Equal(istructs.ClusterID(1), childWS.WSID.ClusterID())

		t.Run("create a new workspace with an existing name -> 409 conflict", func(t *testing.T) {
			body := fmt.Sprintf(`{"args": {"WSName": %q,"WSKind": "app1pkg.test_ws","WSKindInitializationData": "{\"WorkStartTime\": \"10\"}","TemplateName": "test","WSClusterID": 1}}`, wsName)
			resp := vit.PostWS(parentWS, "c.sys.InitChildWorkspace", body, httpu.Expect409())
			resp.Println()
		})
	})

	t.Run("read child workspaces list", func(t *testing.T) {
		body := `{"args":{"Schema":"sys.ChildWorkspace"},"elements":[{"fields":["WSName","WSKind","WSID","WSError"]}]}`
		resp := vit.PostWS(parentWS, "q.sys.Collection", body)
		// note: wsKind is rendered as {} because q.sys.Collection appends QName to the object to marshal to JSON by value
		// whereas appdef.QName.MarshalJSON() func has pointer receiver
		resp.Println()
	})
}

func TestForeignAuthorization(t *testing.T) {
	require := require.New(t)
	vit := it.NewVIT(t, &it.SharedConfig_App1)
	defer vit.TearDown()

	// SpecialAPITokenRole plays test.manager of the token-enrichment scenarios
	specialAPITokenRole := appdef.NewQName("app1pkg", "SpecialAPITokenRole")

	// sign up a new login
	newLoginName := vit.NextName()
	newLogin := vit.SignUp(newLoginName, "1", istructs.AppQName_test1_app1)
	newPrn := vit.SignIn(newLogin)

	parentWS := vit.WS(istructs.AppQName_test1_app1, "test_ws")
	wsName := vit.NextName()

	// init child workspace
	body := fmt.Sprintf(`{"args": {"WSName": %q,"WSKind": "app1pkg.test_ws","WSKindInitializationData": "{\"IntFld\": 10}","TemplateName": "test_template","WSClusterID": 42}}`, wsName)
	vit.PostWS(parentWS, "c.sys.InitChildWorkspace", body)

	// wait for finish
	childWS := vit.WaitForChildWorkspace(parentWS, wsName)

	t.Run("subjects", func(t *testing.T) {
		// try to execute an operation by the foreign login, expect 403
		cudBody := `{"cuds": [{"fields": {"sys.ID": 1,"sys.QName": "app1pkg.articles","name": "cola","article_manual": 1,"article_hash": 2,"hideonhold": 3,"time_active": 4,"control_active": 5}}]}`
		vit.PostWS(parentWS, "c.sys.CUD", cudBody, httpu.Expect403(), httpu.WithAuthorizeBy(newPrn.Token))

		// make this new foreign login a subject in the existing workspace
		body := fmt.Sprintf(`{"cuds": [{"fields": {"sys.ID": 1,"sys.QName": "sys.Subject","Login": %q,"SubjectKind":%d,"Roles": %q,"ProfileWSID":%d}}]}`,
			newLoginName, istructs.SubjectKind_User, iauthnz.QNameRoleWorkspaceOwner, newPrn.ProfileWSID)
		cdocSubjectID := vit.PostWS(parentWS, "c.sys.CUD", body).NewID()

		// now the foreign login could work in the workspace
		vit.PostWS(parentWS, "c.sys.CUD", cudBody, httpu.WithAuthorizeBy(newPrn.Token))

		// deactivate cdoc.Subject
		body = fmt.Sprintf(`{"cuds": [{"sys.ID": %d,"fields": {"sys.IsActive": false}}]}`, cdocSubjectID)
		vit.PostWS(parentWS, "c.sys.CUD", body)

		// the foreign login can no longer work in the workspace
		vit.PostWS(parentWS, "c.sys.CUD", cudBody, httpu.WithAuthorizeBy(newPrn.Token), httpu.Expect403())
	})

	t.Run("token-enrichment: scn: Token enrichment allows work in a foreign child Workspace of the member's Workspace", func(t *testing.T) {
		// Given the ProfileWorkspace of User Login "bob" owns Workspace 100
		// The owner of the shared test_ws plays bob
		ws100 := parentWS
		// And Workspace 100 owns Workspace 200, and Workspace 200 owns Workspace 300
		ws200 := createChildWorkspace(vit, ws100)
		ws300 := createChildWorkspace(vit, ws200)
		// And User Login "alice" has a regular PrincipalToken with no RoleGrants
		alice := vit.SignIn(vit.SignUp(vit.NextName(), "1", istructs.AppQName_test1_app1))
		original, _ := decodePrincipalToken(t, require, vit, alice.Token)
		require.Empty(original.Roles)
		// And an active Subject in Workspace 100 assigns test.manager to "alice"
		subjectID := createSubject(vit, ws100, alice.Name, alice.ProfileWSID, specialAPITokenRole)
		// The Subject is the only source of alice's access to Workspace 100
		readArticlesExpecting(vit, ws100, alice.Token, http.StatusOK)

		// When Client sends these requests in order, waiting for each response:
		// | Request | Workspace | Operation                         | Token    | Save token as |
		// | 1       | 200       | q.sys.Collection of test.articles | original |               |
		// Then the responses are:
		// | Request | Status        |
		// | 1       | 403 Forbidden |
		readArticlesExpecting(vit, ws200, alice.Token, http.StatusForbidden)
		// When Client sends these requests in order, waiting for each response:
		// | Request | Workspace | Operation                         | Token    | Save token as |
		// | 2       | 100       | q.sys.EnrichPrincipalToken        | original | enriched      |
		// Then the responses are:
		// | Request | Status        |
		// | 2       | 200 OK        |
		enrichedToken := enrichPrincipalToken(vit, ws100, alice.Name, alice.Token)
		// When Client sends these requests in order, waiting for each response:
		// | Request | Workspace | Operation                         | Token    | Save token as |
		// | 3       | 200       | q.sys.Collection of test.articles | enriched |               |
		// Then the responses are:
		// | Request | Status        |
		// | 3       | 200 OK        |
		readArticlesExpecting(vit, ws200, enrichedToken, http.StatusOK)
		// When Client sends these requests in order, waiting for each response:
		// | Request | Workspace | Operation                         | Token    | Save token as |
		// | 4       | 300       | q.sys.Collection of test.articles | enriched |               |
		// Then the responses are:
		// | Request | Status        |
		// | 4       | 403 Forbidden |
		readArticlesExpecting(vit, ws300, enrichedToken, http.StatusForbidden)

		// And the enriched token has the original decoded PrincipalPayload plus only {Scope: RoleScopeWorkspacesOwnedBy, WSID: 100, QName: test.manager}
		enriched, enrichedMetadata := decodeScopedPrincipalToken(t, require, vit, enrichedToken)
		expected := original
		expected.Roles = []payloads.RoleType{{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: ws100.WSID, QName: specialAPITokenRole}}
		require.Equal(expected, enriched)

		// Deactivation of the Subject ends access to Workspace 100 but does not change the grant that enrichment added
		vit.PostWSSys(ws100, "c.sys.CUD", fmt.Sprintf(`{"cuds": [{"sys.ID": %d,"fields": {"sys.IsActive": false}}]}`, subjectID))
		refreshBody := `{"args":{},"elements":[{"fields":["NewPrincipalToken"]}]}`
		refreshedToken := vit.PostProfile(alice, "q.sys.RefreshPrincipalToken", refreshBody,
			httpu.WithAuthorizeBy(enrichedToken)).SectionRow()[0].(string)
		refreshed, refreshedMetadata := decodeScopedPrincipalToken(t, require, vit, refreshedToken)
		require.Equal(enriched, refreshed)
		require.Equal(enrichedMetadata.AppQName, refreshedMetadata.AppQName)
		require.Equal(enrichedMetadata.Duration, refreshedMetadata.Duration)
		for _, token := range []string{alice.Token, enrichedToken, refreshedToken} {
			readArticlesExpecting(vit, ws100, token, http.StatusForbidden)
		}
		for _, token := range []string{enrichedToken, refreshedToken} {
			readArticlesExpecting(vit, ws200, token, http.StatusOK)
			readArticlesExpecting(vit, ws300, token, http.StatusForbidden)
		}
	})

	t.Run("token-enrichment: scn: Enrichment adds no grant for a sys role or a role from another source: Workspace ownership", func(t *testing.T) {
		// | source                                                     |
		// | Workspace ownership through ProfileWSID 100                |
		// Given Workspace 100 owns Workspace 200
		ws200 := createChildWorkspace(vit, parentWS)
		// And a valid regular PrincipalToken is authorized in Workspace 200 only through <source>
		// source = Workspace ownership through ProfileWSID 100
		// The ProfileWSID of the token is the WSID of Workspace 100, so ownership makes the User WorkspaceOwner in Workspace 200
		token := issueApp1PrincipalToken(t, require, vit, payloads.PrincipalPayload{
			Login: vit.NextName(), SubjectKind: istructs.SubjectKind_User, ProfileWSID: parentWS.WSID,
		})
		testEnrichmentAddsNoGrant(t, require, vit, ws200, token)
	})

	t.Run("token-enrichment: scn: Enrichment adds no grant for a sys role or a role from another source: GlobalRoles", func(t *testing.T) {
		// | source                                                     |
		// | GlobalRoles [sys.WorkspaceOwner]                           |
		// Given Workspace 100 owns Workspace 200
		ws200 := createChildWorkspace(vit, parentWS)
		// And a valid regular PrincipalToken is authorized in Workspace 200 only through <source>
		// source = GlobalRoles [sys.WorkspaceOwner]
		token := issueApp1PrincipalToken(t, require, vit, payloads.PrincipalPayload{
			Login: vit.NextName(), SubjectKind: istructs.SubjectKind_User, ProfileWSID: unrelatedProfileWSID,
			GlobalRoles: []appdef.QName{iauthnz.QNameRoleWorkspaceOwner},
		})
		testEnrichmentAddsNoGrant(t, require, vit, ws200, token)
	})

	t.Run("token-enrichment: scn: Enrichment adds no grant for a sys role or a role from another source: Subject sys.System", func(t *testing.T) {
		// | source                                                     |
		// | an active Subject in Workspace 200 that assigns sys.System |
		// Given Workspace 100 owns Workspace 200
		ws200 := createChildWorkspace(vit, parentWS)
		// And a valid regular PrincipalToken is authorized in Workspace 200 only through <source>
		// source = an active Subject in Workspace 200 that assigns sys.System
		login := vit.NextName()
		token := issueApp1PrincipalToken(t, require, vit, payloads.PrincipalPayload{
			Login: login, SubjectKind: istructs.SubjectKind_User, ProfileWSID: unrelatedProfileWSID,
		})
		createSubject(vit, ws200, login, unrelatedProfileWSID, iauthnz.QNameRoleSystem)
		enrichedToken := testEnrichmentAddsNoGrant(t, require, vit, ws200, token)

		// The System role from the Subject gives the enriched token no access in a child of Workspace 200
		childOf200 := createChildWorkspace(vit, ws200)
		readArticlesExpecting(vit, childOf200, enrichedToken, http.StatusForbidden)
	})

	t.Run("token-enrichment: scn: Enrichment adds no grant for a sys role or a role from another source: Device eligibility", func(t *testing.T) {
		// | source                                                     |
		// | Device eligibility of a Device token                       |
		// Given Workspace 100 owns Workspace 200
		ws200 := createChildWorkspace(vit, parentWS)
		// And a valid regular PrincipalToken is authorized in Workspace 200 only through <source>
		// source = Device eligibility of a Device token
		// The test application allows Devices in every Workspace
		token := issueApp1PrincipalToken(t, require, vit, payloads.PrincipalPayload{
			Login: vit.NextName(), SubjectKind: istructs.SubjectKind_Device, ProfileWSID: unrelatedProfileWSID,
		})
		testEnrichmentAddsNoGrant(t, require, vit, ws200, token)
	})

	t.Run("token-enrichment: scn: Enrichment adds no grant for a sys role or a role from another source: System identity", func(t *testing.T) {
		// | source                                                     |
		// | the System identity with ProfileWSID NullWSID              |
		// Given Workspace 100 owns Workspace 200
		ws200 := createChildWorkspace(vit, parentWS)
		// And a valid regular PrincipalToken is authorized in Workspace 200 only through <source>
		// source = the System identity with ProfileWSID NullWSID
		token := vit.GetSystemPrincipal(istructs.AppQName_test1_app1).Token
		testEnrichmentAddsNoGrant(t, require, vit, ws200, token)
	})

	t.Run("token-enrichment: scn: Re-enrichment in a child does not pass a carried role to the grandchildren: RoleScopeWorkspacesOwnedBy explicit", func(t *testing.T) {
		// | scope                      | grant_wsid | scope_encoding |
		// | RoleScopeWorkspacesOwnedBy | 100        | explicit       |
		// Given Workspace 100 owns Workspace 200, and Workspace 200 owns Workspace 300
		ws200 := createChildWorkspace(vit, parentWS)
		ws300 := createChildWorkspace(vit, ws200)
		// And a valid regular User token with ProfileWSID 42 carries only this RoleGrant:
		// | Scope   | WSID         | QName        |
		// | <scope> | <grant_wsid> | test.manager |
		// scope = RoleScopeWorkspacesOwnedBy
		// grant_wsid = 100
		grant := payloads.RoleType{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: parentWS.WSID, QName: specialAPITokenRole}
		// And the grant's Scope field is <scope_encoding>
		// scope_encoding = explicit
		testReEnrichmentDoesNotReachGrandchild(t, require, vit, ws200, ws300, grant, false)
	})

	t.Run("token-enrichment: scn: Re-enrichment in a child does not pass a carried role to the grandchildren: RoleScopeWorkspacesOwnedBy absent", func(t *testing.T) {
		// | scope                      | grant_wsid | scope_encoding |
		// | RoleScopeWorkspacesOwnedBy | 100        | absent         |
		// Given Workspace 100 owns Workspace 200, and Workspace 200 owns Workspace 300
		ws200 := createChildWorkspace(vit, parentWS)
		ws300 := createChildWorkspace(vit, ws200)
		// And a valid regular User token with ProfileWSID 42 carries only this RoleGrant:
		// | Scope   | WSID         | QName        |
		// | <scope> | <grant_wsid> | test.manager |
		// scope = RoleScopeWorkspacesOwnedBy
		// grant_wsid = 100
		grant := payloads.RoleType{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: parentWS.WSID, QName: specialAPITokenRole}
		// And the grant's Scope field is <scope_encoding>
		// scope_encoding = absent
		testReEnrichmentDoesNotReachGrandchild(t, require, vit, ws200, ws300, grant, true)
	})

	t.Run("token-enrichment: scn: Re-enrichment in a child does not pass a carried role to the grandchildren: RoleScopeWorkspace explicit", func(t *testing.T) {
		// | scope                      | grant_wsid | scope_encoding |
		// | RoleScopeWorkspace         | 200        | explicit       |
		// Given Workspace 100 owns Workspace 200, and Workspace 200 owns Workspace 300
		ws200 := createChildWorkspace(vit, parentWS)
		ws300 := createChildWorkspace(vit, ws200)
		// And a valid regular User token with ProfileWSID 42 carries only this RoleGrant:
		// | Scope   | WSID         | QName        |
		// | <scope> | <grant_wsid> | test.manager |
		// scope = RoleScopeWorkspace
		// grant_wsid = 200
		grant := payloads.RoleType{Scope: payloads.RoleScopeWorkspace, WSID: ws200.WSID, QName: specialAPITokenRole}
		// And the grant's Scope field is <scope_encoding>
		// scope_encoding = explicit
		testReEnrichmentDoesNotReachGrandchild(t, require, vit, ws200, ws300, grant, false)
	})

	t.Run("API token", func(t *testing.T) {
		// 403 forbidden on try to execute a stricted operation in the child workspace
		vit.PostWS(childWS, "q.sys.Collection", articlesQueryBody, httpu.Expect403())

		// issue an API token
		as, err := vit.IAppStructsProvider.BuiltIn(istructs.AppQName_test1_app1)
		require.NoError(err)
		apiToken, err := iauthnzimpl.IssueAPIToken(as.AppTokens(), time.Hour, []appdef.QName{specialAPITokenRole},
			childWS.WSID, payloads.PrincipalPayload{
				Login:       parentWS.Owner.Name,
				SubjectKind: istructs.SubjectKind_User,
				ProfileWSID: parentWS.Owner.ProfileWSID,
			})
		require.NoError(err)

		// API token has role.app1pkg.SpecialAPITokenRole, q.sys.Collection is allowed for that role according to grants in vsql -> the request should be successful
		vit.PostWS(childWS, "q.sys.Collection", articlesQueryBody, httpu.WithAuthorizeBy(apiToken))
		apiPayload, _ := decodeScopedPrincipalToken(t, require, vit, apiToken)
		require.Equal([]payloads.RoleType{{
			Scope: payloads.RoleScopeWorkspace, WSID: childWS.WSID, QName: specialAPITokenRole,
		}}, apiPayload.Roles)
		vit.PostWS(parentWS, "q.sys.Collection", articlesQueryBody, httpu.WithAuthorizeBy(apiToken), httpu.Expect403())
	})
}

func TestRoleScopedToOneForeignWorkspace(t *testing.T) {
	require := require.New(t)

	// Workspace hierarchy and q.sys.Collection results with the foreign principal's scoped token:
	//
	// parentWS (test_ws)                     -> 403
	// +-- workspaces[0]                      -> 403
	// +-- workspaces[1] (targetWS)           -> 200 (WorkspaceOwner scoped to targetWS.WSID)
	// +-- workspaces[2]                      -> 403

	vit := it.NewVIT(t, &it.SharedConfig_App1)
	defer vit.TearDown()

	login := vit.SignUp(vit.NextName(), "1", istructs.AppQName_test1_app1)
	newPrincipal := vit.SignIn(login)
	parentWS := vit.WS(istructs.AppQName_test1_app1, "test_ws")
	workspaces := make([]*it.AppWorkspace, 3)

	// create 3 childs of test_ws
	for i := range workspaces {
		name := vit.NextName()
		body := fmt.Sprintf(`{"args":{"WSName":%q,"WSKind":"app1pkg.test_ws","WSKindInitializationData":"{\"IntFld\":10}","TemplateName":"test_template","WSClusterID":1}}`, name)
		vit.PostWS(parentWS, "c.sys.InitChildWorkspace", body)
		workspaces[i] = vit.WaitForChildWorkspace(parentWS, name)
		require.Empty(workspaces[i].WSError)
	}
	targetWS := workspaces[1]

	// The foreign caller has no access before receiving the scoped grant.
	for _, ws := range []*it.AppWorkspace{parentWS, workspaces[0], targetWS, workspaces[2]} {
		vit.PostWS(ws, "q.sys.Collection", articlesQueryBody, httpu.WithAuthorizeBy(newPrincipal.Token), httpu.Expect403())
	}

	// add role.sys.WorkspaceOwner to the actual token scoped to targetWorkspace
	as, err := vit.IAppStructsProvider.BuiltIn(istructs.AppQName_test1_app1)
	require.NoError(err)
	var expectedPayload payloads.PrincipalPayload
	_, err = as.AppTokens().ValidateToken(newPrincipal.Token, &expectedPayload)
	require.NoError(err)
	require.Empty(expectedPayload.Roles)
	require.Empty(expectedPayload.GlobalRoles)
	require.False(expectedPayload.IsAPIToken)
	expectedPayload.Roles = []payloads.RoleType{{
		Scope: payloads.RoleScopeWorkspace, WSID: targetWS.WSID, QName: iauthnz.QNameRoleWorkspaceOwner,
	}}
	token, err := as.AppTokens().IssueToken(time.Hour, &expectedPayload)
	require.NoError(err)
	actualPayload, _ := decodeScopedPrincipalToken(t, require, vit, token)
	require.Equal(expectedPayload, actualPayload)

	// now the enriched token allows to work in targetWS
	vit.PostWS(targetWS, "q.sys.Collection", articlesQueryBody, httpu.WithAuthorizeBy(token))

	// but still unable to work in other foreign workspaces because it is scoped to targetWS only
	for _, ws := range []*it.AppWorkspace{workspaces[0], workspaces[2], parentWS} {
		vit.PostWS(ws, "q.sys.Collection", articlesQueryBody, httpu.WithAuthorizeBy(token), httpu.Expect403())
	}
}

// decodeScopedPrincipalToken validates the token and requires an explicit Scope claim in each of its grants
func decodeScopedPrincipalToken(t *testing.T, require *require.Assertions, vit *it.VIT, token string) (payloads.PrincipalPayload, istructs.GenericPayload) {
	t.Helper()
	payload, metadata := decodePrincipalToken(t, require, vit, token)
	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	require.NoError(err)
	// A token without grants has a null Roles claim
	roles, _ := parsed.Claims.(jwt.MapClaims)["Roles"].([]any)
	require.Len(roles, len(payload.Roles))
	for i, role := range payload.Roles {
		claims := roles[i].(map[string]any)
		require.Contains(claims, "Scope")
		require.Equal(float64(role.Scope), claims["Scope"])
	}
	return payload, metadata
}

// decodePrincipalToken validates the token and returns its payload, in which the platform sets the Scope of legacy grants
func decodePrincipalToken(t *testing.T, require *require.Assertions, vit *it.VIT, token string) (payloads.PrincipalPayload, istructs.GenericPayload) {
	t.Helper()
	var payload payloads.PrincipalPayload
	metadata, err := vit.ValidateToken(token, &payload)
	require.NoError(err)
	return payload, metadata
}

// articlesQueryBody reads test.articles through q.sys.Collection
const articlesQueryBody = `{"args":{"Schema":"app1pkg.articles"},"elements":[{"fields":["sys.ID"]}]}`

// unrelatedProfileWSID is a ProfileWSID that owns no Workspace of the token-enrichment scenarios
const unrelatedProfileWSID istructs.WSID = 42

// testEnrichmentAddsNoGrant enriches the token in ws200 and requires the original decoded payload in the enriched token
func testEnrichmentAddsNoGrant(t *testing.T, require *require.Assertions, vit *it.VIT, ws200 *it.AppWorkspace, token string) (enrichedToken string) {
	t.Helper()
	original, _ := decodePrincipalToken(t, require, vit, token)

	// When Client calls q.sys.EnrichPrincipalToken in Workspace 200 with this token
	// Then the response is 200 OK with the original decoded PrincipalPayload unchanged
	enrichedToken = enrichPrincipalToken(vit, ws200, original.Login, token)
	enriched, _ := decodeScopedPrincipalToken(t, require, vit, enrichedToken)
	require.Equal(original, enriched)
	return enrichedToken
}

// testReEnrichmentDoesNotReachGrandchild enriches a token that carries only the grant in ws200 and requires that the result stays unchanged and gives no access in ws300
func testReEnrichmentDoesNotReachGrandchild(t *testing.T, require *require.Assertions, vit *it.VIT, ws200, ws300 *it.AppWorkspace, grant payloads.RoleType, withoutScopeClaims bool) {
	t.Helper()
	// And no Subject in Workspace 200 assigns roles to this User
	login := vit.NextName()
	token := issueApp1PrincipalToken(t, require, vit, payloads.PrincipalPayload{
		Login: login, SubjectKind: istructs.SubjectKind_User, ProfileWSID: unrelatedProfileWSID, Roles: []payloads.RoleType{grant},
	})
	if withoutScopeClaims {
		token = removeScopeClaims(t, require, token)
	}
	original, _ := decodePrincipalToken(t, require, vit, token)

	// When Client sends these requests in order, waiting for each response:
	// | Request | Workspace | Operation                         | Token    | Save token as |
	// | 1       | 200       | q.sys.EnrichPrincipalToken        | original | enriched      |
	// Then the responses are:
	// | Request | Status        |
	// | 1       | 200 OK        |
	enrichedToken := enrichPrincipalToken(vit, ws200, login, token)
	// When Client sends these requests in order, waiting for each response:
	// | Request | Workspace | Operation                         | Token    | Save token as |
	// | 2       | 300       | q.sys.Collection of test.articles | enriched |               |
	// Then the responses are:
	// | Request | Status        |
	// | 2       | 403 Forbidden |
	readArticlesExpecting(vit, ws300, enrichedToken, http.StatusForbidden)

	// And the enriched token has the original decoded PrincipalPayload unchanged
	// And its RoleGrant has an explicit Scope field
	enriched, _ := decodeScopedPrincipalToken(t, require, vit, enrichedToken)
	require.Equal(original, enriched)
}

// createChildWorkspace creates a test_ws child of parentWS as System and waits for its initialization
func createChildWorkspace(vit *it.VIT, parentWS *it.AppWorkspace) *it.AppWorkspace {
	vit.T.Helper()
	asSystem := httpu.WithAuthorizeBy(vit.GetSystemPrincipal(istructs.AppQName_test1_app1).Token)
	name := vit.NextName()
	vit.InitChildWorkspace(it.SimpleWSParams(name), parentWS, asSystem)
	return vit.WaitForChildWorkspace(parentWS, name, asSystem)
}

// createSubject creates, as System, an active Subject in ws that assigns the role to the User login, and returns its ID
func createSubject(vit *it.VIT, ws *it.AppWorkspace, login string, profileWSID istructs.WSID, role appdef.QName) istructs.RecordID {
	vit.T.Helper()
	body := fmt.Sprintf(`{"cuds": [{"fields": {"sys.ID": 1,"sys.QName": "sys.Subject","Login": %q,"SubjectKind":%d,"Roles": %q,"ProfileWSID":%d}}]}`,
		login, istructs.SubjectKind_User, role, profileWSID)
	return vit.PostWSSys(ws, "c.sys.CUD", body).NewID()
}

// issueApp1PrincipalToken issues a test1/app1 token with the payload
func issueApp1PrincipalToken(t *testing.T, require *require.Assertions, vit *it.VIT, payload payloads.PrincipalPayload) string {
	t.Helper()
	token, err := vit.ITokens.IssueToken(istructs.AppQName_test1_app1, time.Hour, &payload)
	require.NoError(err)
	return token
}

// removeScopeClaims signs the token again without the Scope claims of its grants, as tokens issued before explicit grant scopes
func removeScopeClaims(t *testing.T, require *require.Assertions, token string) string {
	t.Helper()
	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	require.NoError(err)
	claims := parsed.Claims.(jwt.MapClaims)
	for _, grant := range claims["Roles"].([]any) {
		delete(grant.(map[string]any), "Scope")
	}
	legacyToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(itokensjwt.SecretKeyExample))
	require.NoError(err)
	return legacyToken
}

// enrichPrincipalToken calls q.sys.EnrichPrincipalToken in ws without retries, requires 200 OK, and returns EnrichedToken
func enrichPrincipalToken(vit *it.VIT, ws *it.AppWorkspace, login, token string) string {
	vit.T.Helper()
	body := fmt.Sprintf(`{"args":{"Login":%q},"elements":[{"fields":["EnrichedToken"]}]}`, login)
	resp := vit.PostWS(ws, "q.sys.EnrichPrincipalToken", body, httpu.WithAuthorizeBy(token),
		httpu.WithExpectedCode(http.StatusOK), httpu.WithNoRetryPolicy())
	return resp.SectionRow()[0].(string)
}

// readArticlesExpecting reads test.articles in ws without retries and requires the expected HTTP status
func readArticlesExpecting(vit *it.VIT, ws *it.AppWorkspace, token string, expectedStatus int) {
	vit.T.Helper()
	vit.PostWS(ws, "q.sys.Collection", articlesQueryBody,
		httpu.WithAuthorizeBy(token), httpu.WithExpectedCode(expectedStatus), httpu.WithNoRetryPolicy())
}
