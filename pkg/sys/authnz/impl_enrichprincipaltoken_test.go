/*
 * Copyright (c) 2026-present unTill Software Development Group B.V.
 * @author Denis Gribanov
 */

package authnz

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/coreutils"
	"github.com/voedger/voedger/pkg/goutils/timeu"
	"github.com/voedger/voedger/pkg/iauthnz"
	"github.com/voedger/voedger/pkg/iauthnzimpl"
	"github.com/voedger/voedger/pkg/istructs"
	"github.com/voedger/voedger/pkg/itokens"
	payloads "github.com/voedger/voedger/pkg/itokens-payloads"
	"github.com/voedger/voedger/pkg/itokensjwt"
	"github.com/voedger/voedger/pkg/processors"
	"github.com/voedger/voedger/pkg/sys"
)

func TestTokenEnrichment(t *testing.T) {
	require := require.New(t)
	t.Run("token-enrichment: scn: Enrichment adds no grant for a sys role or a role from another source: Subject sys.System", func(t *testing.T) {
		factory, appTokens := newTestAppTokens()
		// | source                                                     |
		// | an active Subject in Workspace 200 that assigns sys.System |
		// Given Workspace 100 owns Workspace 200
		// The System short-circuit returns before the Workspace descriptor is read, so the strict mock expects no calls
		app := &coreutils.MockAppStructs{}
		// And a valid regular PrincipalToken is authorized in Workspace 200 only through <source>
		// source = an active Subject in Workspace 200 that assigns sys.System
		original := payloads.PrincipalPayload{Login: "alice", SubjectKind: istructs.SubjectKind_User, ProfileWSID: 42}
		token, err := appTokens.IssueToken(time.Hour, &original)
		require.NoError(err)
		var lookups []string
		authn := iauthnzimpl.NewDefaultAuthenticator(subjectRolesGetter(require, 200, map[string][]appdef.QName{
			"alice": {iauthnz.QNameRoleSystem},
		}, &lookups), nil)

		// When Client calls q.sys.EnrichPrincipalToken in Workspace 200 with this token
		result, err := authn.Authenticate(t.Context(), app, appTokens, iauthnz.AuthnRequest{RequestWSID: 200, Token: token})
		require.NoError(err)
		enrichedToken, err := enrich(t, factory, result, 200, token)

		// Then the response is 200 OK with the original decoded PrincipalPayload unchanged
		require.NoError(err)
		actual, _ := decodeEnrichedToken(t, require, appTokens, enrichedToken)
		require.Equal(original, actual)
		require.Equal([]string{"alice"}, lookups)
	})

	t.Run("token-enrichment: scn: Enrichment adds each Subject role once and keeps the original claims: User", func(t *testing.T) {
		// | subject_kind |
		// | User         |
		// And a valid regular PrincipalToken identifies <subject_kind> Login "canonical" with Alias "alias" and ProfileWSID 42
		// subject_kind = User
		testSubjectRolesAreAddedOnce(t, require, istructs.SubjectKind_User)
	})

	t.Run("token-enrichment: scn: Enrichment adds each Subject role once and keeps the original claims: Device", func(t *testing.T) {
		// | subject_kind |
		// | Device       |
		// And a valid regular PrincipalToken identifies <subject_kind> Login "canonical" with Alias "alias" and ProfileWSID 42
		// subject_kind = Device
		testSubjectRolesAreAddedOnce(t, require, istructs.SubjectKind_Device)
	})

	t.Run("token-enrichment: scn: API-token enrichment returns the original payload: explicit 1", func(t *testing.T) {
		// | scope_encoding |
		// | explicit 1     |
		// And the grant's Scope field is <scope_encoding>
		// scope_encoding = explicit 1
		testAPITokenEnrichmentReturnsOriginalPayload(t, require, false)
	})

	t.Run("token-enrichment: scn: API-token enrichment returns the original payload: absent", func(t *testing.T) {
		// | scope_encoding |
		// | absent         |
		// And the grant's Scope field is <scope_encoding>
		// scope_encoding = absent
		testAPITokenEnrichmentReturnsOriginalPayload(t, require, true)
	})
}

func testSubjectRolesAreAddedOnce(t *testing.T, require *require.Assertions, kind istructs.SubjectKindType) {
	t.Helper()
	factory, appTokens := newTestAppTokens()
	globalRole := appdef.NewQName("test", "global")
	sharedRole := appdef.NewQName("test", "shared")
	carriedRole := appdef.NewQName("test", "carried")
	existingRole := appdef.NewQName("test", "existing")
	subjectRole := appdef.NewQName("test", "subject")
	aliasRole := appdef.NewQName("test", "alias")

	// Given Workspace 100 owns Workspace 200
	authenticateIn200 := func(authn iauthnz.IAuthenticator, token string) iauthnz.AuthnResult {
		result, err := authn.Authenticate(t.Context(), newEnrichmentApp(t, 200, 100), appTokens, iauthnz.AuthnRequest{RequestWSID: 200, Host: "host", Token: token})
		require.NoError(err)
		return result
	}
	// And its GlobalRoles are [test.global, test.shared] and its issued lifetime is 17 minutes
	// And it carries these RoleGrants:
	initialGrants := []payloads.RoleType{
		{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: 100, QName: carriedRole},
		{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: 999, QName: appdef.NewQName("test", "unmatched")},
		{Scope: payloads.RoleScopeWorkspace, WSID: 200, QName: existingRole},
	}
	original := payloads.PrincipalPayload{Login: "canonical", Alias: "alias", SubjectKind: kind, ProfileWSID: 42,
		GlobalRoles: []appdef.QName{globalRole, sharedRole}, Roles: initialGrants}
	token, err := appTokens.IssueToken(17*time.Minute, &original)
	require.NoError(err)
	// And active Subjects in Workspace 200 assign these roles:
	var lookups []string
	authn := iauthnzimpl.NewDefaultAuthenticator(subjectRolesGetter(require, 200, map[string][]appdef.QName{
		"canonical": {iauthnz.QNameRoleWorkspaceOwner, sharedRole, subjectRole},
		"alias":     {subjectRole, aliasRole, carriedRole, existingRole},
	}, &lookups), iauthnzimpl.TestIsDeviceAllowedFuncs)

	// Spare capacity in the authenticated payload exposes appends into its backing array
	result := authenticateIn200(authn, token)
	roles := make([]payloads.RoleType, len(result.PrincipalPayload.Roles), 12)
	copy(roles, result.PrincipalPayload.Roles)
	result.PrincipalPayload.Roles = roles
	expectedBacking := slices.Clone(roles[:cap(roles)])

	// When Client sends these requests in order, waiting for each response:
	enrichedToken, enrichedErr := enrich(t, factory, result, 200, token)
	repeatedToken, repeatedErr := enrich(t, factory, authenticateIn200(authn, enrichedToken), 200, enrichedToken)

	// Then the responses are:
	require.NoError(enrichedErr)
	require.NoError(repeatedErr)
	enriched, enrichedMetadata := decodeEnrichedToken(t, require, appTokens, enrichedToken)
	repeated, repeatedMetadata := decodeEnrichedToken(t, require, appTokens, repeatedToken)

	// And both returned tokens have the same decoded PrincipalPayload
	require.Equal(enriched, repeated)

	// And both tokens retain every original grant and add exactly these grants, once each:
	expectedGrants := append(slices.Clone(initialGrants),
		payloads.RoleType{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: 200, QName: sharedRole},
		payloads.RoleType{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: 200, QName: subjectRole},
		payloads.RoleType{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: 200, QName: aliasRole},
		payloads.RoleType{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: 200, QName: carriedRole},
		payloads.RoleType{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: 200, QName: existingRole},
	)
	require.Equal(expectedGrants, enriched.Roles)

	// And the original SubjectKind, canonical Login, Alias, ProfileWSID, GlobalRoles, token kind, and Application are unchanged
	expectedClaims := original
	expectedClaims.Roles = enriched.Roles
	require.Equal(expectedClaims, enriched)
	require.Equal(istructs.AppQName_test1_app1, enrichedMetadata.AppQName)
	require.Equal(istructs.AppQName_test1_app1, repeatedMetadata.AppQName)

	// And both issued lifetimes are DefaultPrincipalTokenExpiration
	require.Equal(DefaultPrincipalTokenExpiration, enrichedMetadata.Duration)
	require.Equal(DefaultPrincipalTokenExpiration, repeatedMetadata.Duration)

	// Each request reads Subjects for the canonical Login and the Alias once; enrichment reads none
	require.Equal([]string{"canonical", "alias", "canonical", "alias"}, lookups)
	// Enrichment must not append into the backing array of the authentication result
	require.Equal(expectedBacking, roles[:cap(roles)])
}

func testAPITokenEnrichmentReturnsOriginalPayload(t *testing.T, require *require.Assertions, withoutScopeClaims bool) {
	t.Helper()
	factory, appTokens := newTestAppTokens()

	// Given Workspace 100 owns Workspace 200
	// API-token authentication reads no Workspace descriptor, so the strict mock expects no calls
	app := &coreutils.MockAppStructs{}
	// And a valid API token for Login "alice" has only the RoleGrant {Scope: RoleScopeWorkspace, WSID: 100, QName: sys.WorkspaceOwner}
	original := payloads.PrincipalPayload{Login: "alice", SubjectKind: istructs.SubjectKind_User, ProfileWSID: 42, IsAPIToken: true,
		Roles: []payloads.RoleType{{Scope: payloads.RoleScopeWorkspace, WSID: 100, QName: iauthnz.QNameRoleWorkspaceOwner}}}
	token, err := appTokens.IssueToken(time.Hour, &original)
	require.NoError(err)
	if withoutScopeClaims {
		token = removeScopeClaims(t, require, token)
	}
	// And an active Subject in Workspace 100 assigns test.manager to "alice"
	var lookups []string
	authn := iauthnzimpl.NewDefaultAuthenticator(subjectRolesGetter(require, 100, map[string][]appdef.QName{
		"alice": {appdef.NewQName("test", "manager")},
	}, &lookups), nil)

	// When Client calls q.sys.EnrichPrincipalToken in Workspace 100 with this token
	result, err := authn.Authenticate(t.Context(), app, appTokens, iauthnz.AuthnRequest{RequestWSID: 100, Token: token})
	require.NoError(err)
	enrichedToken, err := enrich(t, factory, result, 100, token)

	// Then the response is 200 OK with exactly the original decoded PrincipalPayload and an explicit RoleScopeWorkspace
	require.NoError(err)
	actual, _ := decodeEnrichedToken(t, require, appTokens, enrichedToken)
	require.Equal(original, actual)
	// API-token authentication reads no Subjects
	require.Empty(lookups)
}

// Subject roles from the sys package produce no grants, while the other Subject roles of the same request do
func TestSysSubjectRolesAddNoGrants(t *testing.T) {
	require := require.New(t)
	subjectRole := appdef.NewQName("test", "subject")
	for _, tc := range []struct {
		name                      string
		kind                      istructs.SubjectKindType
		sysRole                   appdef.QName
		newApp                    func(t *testing.T) istructs.IAppStructs
		expectedEligibilityChecks int
	}{
		{
			name: "Device Subject role sys.WorkspaceDevice", kind: istructs.SubjectKind_Device, sysRole: iauthnz.QNameRoleWorkspaceDevice,
			newApp:                    func(t *testing.T) istructs.IAppStructs { return newEnrichmentApp(t, 200, 900) },
			expectedEligibilityChecks: 1,
		},
		{
			name: "User Subject role sys.System", kind: istructs.SubjectKind_User, sysRole: iauthnz.QNameRoleSystem,
			// The System short-circuit returns before the Workspace descriptor is read
			newApp: func(*testing.T) istructs.IAppStructs { return &coreutils.MockAppStructs{} },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			factory, appTokens := newTestAppTokens()
			original := payloads.PrincipalPayload{Login: "subject-1", SubjectKind: tc.kind, ProfileWSID: 100}
			token, err := appTokens.IssueToken(time.Hour, &original)
			require.NoError(err)
			var lookups []string
			eligibilityChecks := 0
			authn := iauthnzimpl.NewDefaultAuthenticator(
				subjectRolesGetter(require, 200, map[string][]appdef.QName{"subject-1": {tc.sysRole, subjectRole}}, &lookups),
				iauthnzimpl.IsDeviceAllowedFuncs{istructs.AppQName_test1_app1: func(_ istructs.IAppStructs, requestWSID, profileWSID istructs.WSID) (bool, error) {
					eligibilityChecks++
					require.Equal(istructs.WSID(200), requestWSID)
					require.Equal(istructs.WSID(100), profileWSID)
					return true, nil
				}})
			result, err := authn.Authenticate(t.Context(), tc.newApp(t), appTokens, iauthnz.AuthnRequest{RequestWSID: 200, Token: token})
			require.NoError(err)

			enrichedToken, err := enrich(t, factory, result, 200, token)

			require.NoError(err)
			actual, _ := decodeEnrichedToken(t, require, appTokens, enrichedToken)
			expected := original
			expected.Roles = []payloads.RoleType{{Scope: payloads.RoleScopeWorkspacesOwnedBy, WSID: 200, QName: subjectRole}}
			require.Equal(expected, actual)
			// Enrichment uses the authentication result without repeating Subject reads or the Device eligibility check
			require.Equal([]string{"subject-1"}, lookups)
			require.Equal(tc.expectedEligibilityChecks, eligibilityChecks)
		})
	}
}

func TestEnrichmentRejectsMissingBearerToken(t *testing.T) {
	require := require.New(t)
	factory, _ := newTestAppTokens()
	called := false
	err := provideExecQryEnrichPrincipalToken(factory)(t.Context(), istructs.ExecQueryArgs{State: newEnrichmentState(t, ""),
		Workpiece: &enrichmentWorkpiece{result: iauthnz.AuthnResult{PrincipalPayload: iauthnz.GuestPrincipalPayload()}}}, func(istructs.IObject) error { called = true; return nil })
	// Missing credentials must fail without publishing an enriched token
	require.ErrorIs(err, itokens.ErrInvalidToken)
	require.False(called)
}

type enrichmentWorkpiece struct {
	processors.IProcessorWorkpiece
	result iauthnz.AuthnResult
}

func (w *enrichmentWorkpiece) GetAuthnResult() iauthnz.AuthnResult { return w.result }

var _ processors.IProcessorWorkpiece = (*enrichmentWorkpiece)(nil)

func newTestAppTokens() (payloads.IAppTokensFactory, istructs.IAppTokens) {
	factory := payloads.ProvideIAppTokensFactory(itokensjwt.ProvideITokens(itokensjwt.SecretKeyExample, timeu.NewITime()))
	return factory, factory.New(istructs.AppQName_test1_app1)
}

// enrich calls q.sys.EnrichPrincipalToken in wsid with the bearer token and the authentication result of that request
func enrich(t *testing.T, factory payloads.IAppTokensFactory, result iauthnz.AuthnResult, wsid istructs.WSID, token string) (enrichedToken string, err error) {
	t.Helper()
	err = provideExecQryEnrichPrincipalToken(factory)(t.Context(), istructs.ExecQueryArgs{
		Workpiece: &enrichmentWorkpiece{result: result}, WSID: wsid, State: newEnrichmentState(t, token),
	}, func(object istructs.IObject) error {
		enrichedToken = object.AsString("EnrichedToken")
		return nil
	})
	return enrichedToken, err
}

// decodeEnrichedToken validates an enriched token and requires an explicit Scope claim in each of its grants
func decodeEnrichedToken(t *testing.T, require *require.Assertions, appTokens istructs.IAppTokens, token string) (payloads.PrincipalPayload, istructs.GenericPayload) {
	t.Helper()
	var payload payloads.PrincipalPayload
	metadata, err := appTokens.ValidateToken(token, &payload)
	require.NoError(err)
	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	require.NoError(err)
	grants, _ := parsed.Claims.(jwt.MapClaims)["Roles"].([]any)
	require.Len(grants, len(payload.Roles))
	for i, role := range payload.Roles {
		require.Equal(float64(role.Scope), grants[i].(map[string]any)["Scope"])
	}
	return payload, metadata
}

// removeScopeClaims re-signs the token without the Scope claim of its grants, as tokens issued before explicit role scopes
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

// subjectRolesGetter returns the roles that active Subjects in wsid assign to each login and records every lookup
func subjectRolesGetter(require *require.Assertions, wsid istructs.WSID, rolesByLogin map[string][]appdef.QName, lookups *[]string) iauthnzimpl.SubjectGetterFunc {
	return func(_ context.Context, login string, _ istructs.IAppStructs, actualWSID istructs.WSID) ([]appdef.QName, error) {
		require.Equal(wsid, actualWSID)
		*lookups = append(*lookups, login)
		return rolesByLogin[login], nil
	}
}

func newEnrichmentState(t *testing.T, token string) *coreutils.MockState {
	t.Helper()
	key := &coreutils.MockStateKeyBuilder{}
	value := &coreutils.MockStateValue{}
	value.On("AsString", sys.Storage_RequestSubject_Field_Token).Return(token).Once()
	state := &coreutils.MockState{}
	state.On("App").Return(istructs.AppQName_test1_app1).Once()
	state.On("KeyBuilder", sys.Storage_RequestSubject, appdef.NullQName).Return(key, nil).Once()
	state.On("MustExist", key).Return(value, nil).Once()
	t.Cleanup(func() {
		state.AssertExpectations(t)
		value.AssertExpectations(t)
	})
	return state
}

// newEnrichmentApp expects one read of the Workspace descriptor of requestWSID, which reports ownerWSID as its owner
func newEnrichmentApp(t *testing.T, requestWSID istructs.WSID, ownerWSID int64) *coreutils.MockAppStructs {
	t.Helper()
	app := &coreutils.MockAppStructs{}
	records := &coreutils.MockRecords{}
	descriptor := &coreutils.TestObject{Name: appdef.QNameCDocWorkspaceDescriptor, Data: map[string]any{"OwnerWSID": ownerWSID}}
	records.On("GetSingleton", requestWSID, appdef.QNameCDocWorkspaceDescriptor).Return(descriptor, nil).Once()
	app.On("Records").Return(records).Once()
	app.On("AppQName").Return(istructs.AppQName_test1_app1).Maybe()
	t.Cleanup(func() {
		app.AssertExpectations(t)
		records.AssertExpectations(t)
	})
	return app
}
