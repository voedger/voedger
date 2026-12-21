/*
 * Copyright (c) 2022-present unTill Pro, Ltd.
 */

package vit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/coreutils"
	"github.com/voedger/voedger/pkg/coreutils/federation"
	"github.com/voedger/voedger/pkg/goutils/httpu"
	"github.com/voedger/voedger/pkg/goutils/logger"
	"github.com/voedger/voedger/pkg/in10n"
	"github.com/voedger/voedger/pkg/istorage"
	"github.com/voedger/voedger/pkg/istorage/provider"
	"github.com/voedger/voedger/pkg/istructs"
	payloads "github.com/voedger/voedger/pkg/itokens-payloads"
	"github.com/voedger/voedger/pkg/parser"
	"github.com/voedger/voedger/pkg/registry"
	"github.com/voedger/voedger/pkg/sys/authnz"
	"github.com/voedger/voedger/pkg/sys/workspace"
	"github.com/voedger/voedger/pkg/vit/internal"
)

func (vit *VIT) GetBLOB(appQName appdef.AppQName, wsid istructs.WSID, ownerRecord appdef.QName, ownerRecordField appdef.FieldName, ownerID istructs.RecordID, token string) *BLOB {
	vit.T.Helper()
	blobReader, err := vit.IFederation.ReadBLOB(appQName, wsid, ownerRecord, ownerRecordField, ownerID, httpu.WithAuthorizeBy(token))
	require.NoError(vit.T, err)
	blobContent, err := io.ReadAll(blobReader)
	require.NoError(vit.T, err)
	return &BLOB{
		Content:     blobContent,
		Name:        blobReader.Name,
		ContentType: blobReader.ContentType,
	}
}

func (vit *VIT) signUp(login Login, opts ...httpu.ReqOptFunc) {
	vit.T.Helper()
	pseudoWSID := coreutils.GetPseudoWSID(istructs.NullWSID, login.Name, istructs.CurrentClusterID())
	as, err := vit.IAppStructsProvider.BuiltIn(login.AppQName)
	require.NoError(vit.T, err)
	appWSID := coreutils.PseudoWSIDToAppWSID(pseudoWSID, as.NumAppWorkspaces())
	p := payloads.VerifiedValuePayload{
		VerificationKind: appdef.VerificationKind_EMail,
		WSID:             appWSID,
		Field:            "Email", // CreateEmailLoginParams.Email
		Value:            login.Name,
		Entity:           appdef.NewQName(registry.RegistryPackage, "CreateEmailLoginParams"),
	}
	verifiedEmailToken, err := vit.ITokens.IssueToken(istructs.AppQName_sys_registry, 10*time.Minute, &p)
	require.NoError(vit.T, err)
	bodyBytes, err := json.Marshal(map[string]any{
		"verifiedEmailToken": verifiedEmailToken,
		"password":           login.Pwd,
		"displayName":        login.Name,
	})
	require.NoError(vit.T, err)
	vit.Func(fmt.Sprintf("api/v2/apps/%s/%s/users", login.AppQName.Owner(), login.AppQName.Name()), string(bodyBytes), opts...)
}

func WithClusterID(clusterID istructs.ClusterID) ISignUpOpt {
	return signUpOptFunc(func(opts *signUpOpts) {
		opts.profileClusterID = clusterID
	})
}

func WithReqOpt(reqOpt httpu.ReqOptFunc) ISignUpOpt {
	return signUpOptFunc(func(opts *signUpOpts) {
		opts.reqOpts = append(opts.reqOpts, reqOpt)
	})
}

func (vit *VIT) SignUp(loginName, pwd string, appQName appdef.AppQName, opts ...ISignUpOpt) Login {
	vit.T.Helper()
	signUpOpts := getSignUpOpts(opts)
	login := NewLogin(loginName, pwd, appQName, istructs.SubjectKind_User, signUpOpts.profileClusterID)
	vit.signUp(login, signUpOpts.reqOpts...)
	return login
}

func getSignUpOpts(opts []ISignUpOpt) *signUpOpts {
	res := &signUpOpts{
		profileClusterID: istructs.CurrentClusterID(),
	}
	for _, opt := range opts {
		opt.applySignUpOpt(res)
	}
	return res
}

func (vit *VIT) SignUpDevice(appQName appdef.AppQName, opts ...ISignUpOpt) Login {
	vit.T.Helper()
	signUpOpts := getSignUpOpts(opts)
	resp := vit.Func(fmt.Sprintf("api/v2/apps/%s/%s/devices", appQName.Owner(), appQName.Name()), "", signUpOpts.reqOpts...)
	m := map[string]interface{}{}
	require.NoError(vit.T, json.Unmarshal([]byte(resp.Body), &m))
	deviceLogin := NewLogin(m["login"].(string), m["password"].(string), appQName, istructs.SubjectKind_Device, signUpOpts.profileClusterID)
	return deviceLogin
}

func (vit *VIT) GetCDocLoginID(login Login) int64 {
	vit.T.Helper()
	as, err := vit.IAppStructsProvider.BuiltIn(istructs.AppQName_sys_registry)
	require.NoError(vit.T, err) // notest
	appWSID := coreutils.PseudoWSIDToAppWSID(login.PseudoProfileWSID, as.NumAppWorkspaces())
	query := fmt.Sprintf("select CDocLoginID from registry.LoginIdx where AppWSID = %d and AppIDLoginHash = '%s/%s'",
		appWSID, login.AppQName, registry.GetLoginHash(login.Name))
	sys := vit.GetSystemPrincipal(istructs.AppQName_sys_registry)
	rows := vit.sqlQueryRows(sys.AppQName, login.PseudoProfileWSID, sys.Token, query)
	require.NotEmpty(vit.T, rows, "login %q not found", login.Name)
	return int64(rows[0]["CDocLoginID"].(float64))
}

func (vit *VIT) GetCDocWSKind(ws *AppWorkspace) (cdoc map[string]interface{}, id int64) {
	vit.T.Helper()
	return vit.getCDoc(ws.AppQName(), ws.WSID, ws.Kind.String())
}

func (vit *VIT) getCDoc(appQName appdef.AppQName, wsid istructs.WSID, source string) (cdoc map[string]interface{}, id int64) {
	vit.T.Helper()
	sys := vit.GetSystemPrincipal(appQName)
	rows := vit.sqlQueryRows(appQName, wsid, sys.Token, "select * from "+source)
	require.NotEmpty(vit.T, rows, "no CDoc<%s> at workspace id %d", source, wsid)
	cdoc = rows[0]
	id = int64(cdoc[appdef.SystemField_ID].(float64))
	for field := range cdoc {
		if appdef.IsSysField(field) {
			delete(cdoc, field)
		}
	}
	return cdoc, id
}

func (vit *VIT) GetCDocChildWorkspace(ws *AppWorkspace) (cdoc map[string]interface{}, id int64) {
	vit.T.Helper()
	sys := vit.GetSystemPrincipal(ws.AppQName())
	doc := authnz.QNameCDocChildWorkspace.String()
	childID := vit.findDocID(ws.AppQName(), ws.Owner.ProfileWSID, sys.Token, doc)
	require.NotEqual(vit.T, istructs.NullRecordID, childID, "no %s at workspace id %d", doc, ws.Owner.ProfileWSID)
	return vit.getCDoc(ws.AppQName(), ws.Owner.ProfileWSID, fmt.Sprintf("%s.%d", doc, childID))
}

func (vit *VIT) waitForWorkspace(wsName string, owner *Principal, parentWSID istructs.WSID, opts []httpu.ReqOptFunc, expectWSInitErrorChunks ...string) (ws *AppWorkspace) {
	vit.T.Helper()
	deadline := time.Now().Add(getWorkspaceInitAwaitTimeout())
	logger.Verbose("workspace", wsName, "awaiting started")
	opts = append(slices.Clip(opts), httpu.WithDefaultAuthorize(owner.Token))
	for time.Now().Before(deadline) {
		resp := vit.QueryApp(owner.AppQName, parentWSID, workspace.QNameQueryChildWorkspaceByName, map[string]any{"WSName": wsName}, opts...)
		row := resp.Result()
		wsid := istructs.WSID(row["WSID"].(float64))
		wsError := row["WSError"].(string)
		if wsid == 0 && len(wsError) == 0 {
			time.Sleep(workspaceQueryDelay)
			continue
		}
		wsKind, err := appdef.ParseQName(row["WSKind"].(string))
		require.NoError(vit.T, err)

		if len(expectWSInitErrorChunks) > 0 {
			tempWSError := wsError
			for _, errChunk := range expectWSInitErrorChunks {
				if strings.Contains(wsError, errChunk) {
					tempWSError = tempWSError[:strings.Index(tempWSError, errChunk)+len(errChunk)]
					continue
				}
				vit.T.Fatalf("expected ws init error template is [%s] but is %q", strings.Join(expectWSInitErrorChunks, ", "), wsError)
			}
		} else {
			require.Empty(vit.T, wsError)
		}

		return &AppWorkspace{
			Name:           row["WSName"].(string),
			Kind:           wsKind,
			InitDataJSON:   row["WSKindInitializationData"].(string),
			TemplateName:   row["TemplateName"].(string),
			TemplateParams: row["TemplateParams"].(string),
			ClusterID:      istructs.CurrentClusterID(),
			ownerLoginName: owner.Name,
			WSID:           wsid,
			WSError:        wsError,
			Owner:          owner,
		}
	}
	vit.T.Fatalf("workspace %s is not initialized in an acceptable time", wsName)
	return ws
}

func (vit *VIT) WaitForProfile(cdocLoginID istructs.RecordID, login string, _ appdef.AppQName, expectWSInitErrorChunks ...string) (profileWSID istructs.WSID) {
	vit.T.Helper()
	deadline := time.Now().Add(getWorkspaceInitAwaitTimeout())
	pseudoWSID := coreutils.GetPseudoWSID(istructs.NullWSID, login, istructs.CurrentClusterID())
	query := fmt.Sprintf("select * from registry.Login.%d", cdocLoginID)
	sysToken, err := payloads.GetSystemPrincipalToken(vit.ITokens, istructs.AppQName_sys_registry)
	require.NoError(vit.T, err)
	for time.Now().Before(deadline) {
		rows := vit.sqlQueryRows(istructs.AppQName_sys_registry, pseudoWSID, sysToken, query)
		require.NotEmpty(vit.T, rows, "login record %d not found", cdocLoginID)
		m := rows[0]
		wsError := m["WSError"].(string)
		if len(wsError) > 0 {
			if len(expectWSInitErrorChunks) > 0 {
				tempWSErr := wsError
				for _, errChunk := range expectWSInitErrorChunks {
					errChunkIdx := strings.Index(tempWSErr, errChunk)
					if errChunkIdx == 0 {
						vit.T.Fatalf("expected error should contain [%s] but is %s", strings.Join(expectWSInitErrorChunks, ","), wsError)
					}
					tempWSErr = tempWSErr[errChunkIdx+len(errChunk):]
				}
				return istructs.WSID(m["WSID"].(float64))
			}
			vit.T.Fatalf("profile init error: %s", wsError)
		}
		if m["WSID"].(float64) > 0 {
			if len(expectWSInitErrorChunks) > 0 {
				vit.T.Fatalf("profile init error should contain [%s] but inited with no error", strings.Join(expectWSInitErrorChunks, ","))
			}
			return istructs.WSID(m["WSID"].(float64))
		}
	}
	panic("profile init await taimout")
}

func (vit *VIT) WaitForWorkspace(wsName string, owner *Principal, expectWSInitErrorChunks ...string) (ws *AppWorkspace) {
	return vit.waitForWorkspace(wsName, owner, owner.ProfileWSID, nil, expectWSInitErrorChunks...)
}

func (vit *VIT) WaitForChildWorkspace(parentWS *AppWorkspace, wsName string, opts ...httpu.ReqOptFunc) (ws *AppWorkspace) {
	return vit.waitForWorkspace(wsName, parentWS.Owner, parentWS.WSID, opts)
}

func DoNotFailOnTimeout() ISignInOpt {
	return signInOptFunc(func(opts *signInOpts) {
		opts.failOnTimeout = false
	})
}

func (vit *VIT) SignIn(login Login, options ...ISignInOpt) (prn *Principal) {
	vit.T.Helper()
	opts := &signInOpts{
		failOnTimeout: true,
	}
	for _, opt := range options {
		opt.applySignInOpt(opts)
	}
	deadline := time.Now().Add(getWorkspaceInitAwaitTimeout())
	for time.Now().Before(deadline) {
		bodyBytes, err := json.Marshal(map[string]any{"login": login.Name, "password": login.Pwd})
		require.NoError(vit.T, err)
		body := string(bodyBytes)
		resp := vit.POST(fmt.Sprintf("api/v2/apps/%s/%s/auth/login", login.AppQName.Owner(), login.AppQName.Name()), body,
			httpu.Expect409(),
			httpu.Expect503(),
			httpu.WithExpectedCode(http.StatusOK),
		)
		if resp.HTTPResp.StatusCode == http.StatusConflict || resp.HTTPResp.StatusCode == http.StatusServiceUnavailable {
			time.Sleep(workspaceQueryDelay)
			continue
		}
		require.Equal(vit.T, http.StatusOK, resp.HTTPResp.StatusCode)
		result := make(map[string]interface{})
		err = json.Unmarshal([]byte(resp.Body), &result)
		require.NoError(vit.T, err)
		profileWSID := istructs.WSID(result["profileWSID"].(float64))
		token := result["principalToken"].(string)
		require.NotEmpty(vit.T, token)
		return &Principal{
			Login:       login,
			Token:       token,
			ProfileWSID: profileWSID,
		}
	}
	if opts.failOnTimeout {
		vit.T.Fatal("user profile is not initialized in an acceptable time")
	}
	return nil
}

// owner could be *vit.Principal or *vit.AppWorkspace
func (vit *VIT) InitChildWorkspace(wsd WSParams, ownerIntf interface{}, opts ...httpu.ReqOptFunc) {
	vit.T.Helper()
	body, err := json.Marshal(map[string]any{"args": map[string]any{
		"WSName":                   wsd.Name,
		"WSKind":                   wsd.Kind,
		"WSKindInitializationData": wsd.InitDataJSON,
		"TemplateName":             wsd.TemplateName,
		"TemplateParams":           wsd.TemplateParams,
		"WSClusterID":              wsd.ClusterID,
	}})
	require.NoError(vit.T, err)
	var prn *Principal
	var wsid istructs.WSID
	switch owner := ownerIntf.(type) {
	case *Principal:
		prn, wsid = owner, owner.ProfileWSID
	case *AppWorkspace:
		prn, wsid = owner.Owner, owner.WSID
	default:
		panic("ownerIntf could be vit.*Principal or vit.*AppWorkspace only")
	}
	opts = append(slices.Clip(opts), httpu.WithDefaultAuthorize(prn.Token))
	vit.Func(WorkspacePath(prn.AppQName, wsid)+"/commands/sys.InitChildWorkspace", string(body), opts...)
}

func SimpleWSParams(wsName string) WSParams {
	return WSParams{
		Name:         wsName,
		Kind:         QNameApp1_TestWSKind,
		ClusterID:    istructs.CurrentClusterID(),
		InitDataJSON: `{"IntFld": 42}`,
	}
}

func (vit *VIT) CreateWorkspace(wsp WSParams, owner *Principal, opts ...httpu.ReqOptFunc) *AppWorkspace {
	vit.InitChildWorkspace(wsp, owner, opts...)
	ws := vit.WaitForWorkspace(wsp.Name, owner)
	require.Empty(vit.T, ws.WSError)
	return ws
}

func (vit *VIT) WaitForOffset(offsetsCh federation.OffsetsChan, targetOffset istructs.Offset) {
	vit.T.Helper()
	start := time.Now()
	for off := range offsetsCh {
		if off >= targetOffset {
			return
		}
		if time.Since(start) >= testTimeout {
			vit.T.Fatal("failed to wait for offset", targetOffset)
		}
	}
}

func (vit *VIT) SubscribeForN10n(ws *AppWorkspace, projectionQName appdef.QName) federation.OffsetsChan {
	vit.T.Helper()
	return vit.SubscribeForN10nProjectionKey(in10n.ProjectionKey{
		App:        ws.AppQName(),
		Projection: projectionQName,
		WS:         ws.WSID,
	})
}

// will be unsubscribed automatically on vit.RestartVVM() or vit.TearDown()
func (vit *VIT) SubscribeForN10nProjectionKey(pk in10n.ProjectionKey) federation.OffsetsChan {
	vit.T.Helper()
	offsetsChan, unsubscribe := vit.SubscribeForN10nUnsubscribe(pk)
	vit.lock.Lock() // need to lock because the vit instance is used in different goroutines in e.g. Test_Race_RestaurantIntenseUsage()
	vit.currentTestCleanups = append(vit.currentTestCleanups, unsubscribe)
	vit.lock.Unlock()
	return offsetsChan
}

func (vit *VIT) SubscribeForN10nUnsubscribe(pk in10n.ProjectionKey) (offsetsChan federation.OffsetsChan, unsubscribe func()) {
	vit.T.Helper()
	offsetsChan, unsubscribe, err := vit.IFederation.N10NSubscribe(pk, httpu.WithRetryPolicy(vitHTTPClientRetryPolicy...))
	require.NoError(vit.T, err)
	return offsetsChan, unsubscribe
}

func (vit *VIT) MetricsRequest(client httpu.IHTTPClient, opts ...httpu.ReqOptFunc) (resp string) {
	vit.T.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/metrics", vit.VoedgerVM.MetricsServicePort())
	res, err := client.Req(context.Background(), url, "", opts...)
	require.NoError(vit.T, err)
	return res.Body
}

func (vit *VIT) GetAny(entity string, ws *AppWorkspace) istructs.RecordID {
	vit.T.Helper()
	id := vit.findDocID(ws.AppQName(), ws.WSID, ws.Owner.Token, entity)
	require.NotEqual(vit.T, istructs.NullRecordID, id, "no %s at workspace id %d", entity, ws.WSID)
	return id
}

func (vit *VIT) findDocID(app appdef.AppQName, wsid istructs.WSID, token, entity string) istructs.RecordID {
	vit.T.Helper()
	query := fmt.Sprintf("select DocID from sys.CollectionView where PartKey = 1 and DocQName = '%s' limit 1", strings.ReplaceAll(entity, "'", "''"))
	rows := vit.sqlQueryRows(app, wsid, token, query)
	if len(rows) == 0 {
		return istructs.NullRecordID
	}
	return istructs.RecordID(rows[0]["DocID"].(float64))
}

func (vit *VIT) RatePerPeriod(appQName appdef.AppQName, rateQName appdef.QName) (count appdef.RateCount, perPeriod time.Duration) {
	vit.T.Helper()
	appDef, err := vit.AppDef(appQName)
	require.NoError(vit.T, err)
	rate := appdef.Rate(appDef.Type, rateQName)
	require.NotNil(vit.T, rate, "rate %s not found", rateQName)
	return rate.Count(), rate.Period()
}

func NewLogin(name, pwd string, appQName appdef.AppQName, subjectKind istructs.SubjectKindType, clusterID istructs.ClusterID) Login {
	pseudoWSID := coreutils.GetPseudoWSID(istructs.NullWSID, name, istructs.CurrentClusterID())
	return Login{name, pwd, pseudoWSID, appQName, subjectKind, clusterID, configuredDocs{}, []subject{}}
}

func TestDeadline() time.Time {
	deadline := time.Now().Add(5 * time.Second)
	if internal.IsDebug() {
		deadline = deadline.Add(time.Hour)
	}
	return deadline
}

func getTestEmailsAwaitingTimeout() time.Duration {
	if internal.IsDebug() {
		return math.MaxInt
	}
	return testEmailsAwaitingTimeout
}

func getWorkspaceInitAwaitTimeout() time.Duration {
	if internal.IsDebug() {
		// so long for Test_Race_RestaurantIntenseUsage with -race
		return math.MaxInt
	}
	return defaultWorkspaceAwaitTimeout
}

// RestartStorage provides test-friendly access to the storage shared by both
// VVM runs.
type RestartStorage interface {
	AppStorage(t testing.TB, appQName appdef.AppQName) istorage.IAppStorage
}

// RestartPreservingStorageHooks defines actions at the running and stopped
// phases of two VVM instances that share storage.
type RestartPreservingStorageHooks struct {
	FirstRun        func(t *testing.T, vit *VIT)
	AfterFirstStop  func(t *testing.T, storage RestartStorage)
	SecondRun       func(t *testing.T, vit *VIT)
	AfterSecondStop func(t *testing.T, storage RestartStorage)
}

type restartStorage struct {
	provider istorage.IAppStorageProvider
}

func (s restartStorage) AppStorage(t testing.TB, appQName appdef.AppQName) istorage.IAppStorage {
	t.Helper()
	storage, err := s.provider.AppStorage(appQName)
	require.NoError(t, err)
	return storage
}

// TestRestartPreservingStorageWithHooks runs two phases on the same VIT and
// storage, using either an owned or shared configuration. An optional second-run
// config changes the effective server configuration without changing ownership.
// Declared entities are provisioned only on initial creation of the VIT.
// Stop hooks run after the respective VVM has fully stopped. A shared VVM is
// resumed after AfterSecondStop so later acquisitions can reuse it.
func TestRestartPreservingStorageWithHooks(t *testing.T, cfg *VITConfig, hooks RestartPreservingStorageHooks, secondRun ...*VITConfig) {
	t.Helper()
	require.LessOrEqual(t, len(secondRun), 1, "at most one second-run configuration is allowed")
	require.NotNil(t, cfg)
	var options []RestartOptFunc
	if len(secondRun) == 1 {
		require.NotNil(t, secondRun[0])
		options = append(options, WithNewConfig(secondRun[0]))
	}
	if hooks.AfterFirstStop != nil {
		options = append(options, WithAfterStop(func(storage RestartStorage) { hooks.AfterFirstStop(t, storage) }))
	}

	vit := NewVIT(t, cfg)
	defer vit.TearDown()
	if hooks.FirstRun != nil {
		hooks.FirstRun(t, vit)
	}

	// End the first phase's config callbacks without releasing the acquisition.
	// RestartVVM performs the shutdown for either configuration ownership mode.
	vit.runConfigCleanups()
	require.NoError(t, vit.RestartVVM(options...))
	initializeVIT(t, vit)
	if hooks.SecondRun != nil {
		hooks.SecondRun(t, vit)
	}
	if hooks.AfterSecondStop == nil {
		return
	}

	vit.runConfigCleanups()
	if vit.isOnSharedConfig {
		require.NoError(t, vit.RestartVVM(WithAfterStop(func(storage RestartStorage) {
			hooks.AfterSecondStop(t, storage)
		})))
		return
	}
	require.NoError(t, vit.cleanupOnRestart())
	hooks.AfterSecondStop(t, restartStorage{provider: provider.Provide(vit.storageFactory, vit.storageSuffix)})
}

// TestRestartPreservingStorage calls testBeforeRestart, stops the VVM, then
// calls testAfterRestart with a new VVM backed by the preserved storage.
// Config-declared logins, workspaces, subjects, and documents are not recreated.
// An optional second-run config supports upgrades with owned or shared configs.
// Caller configuration options are not modified.
func TestRestartPreservingStorage(t *testing.T, cfg *VITConfig, testBeforeRestart, testAfterRestart func(t *testing.T, vit *VIT), secondRun ...*VITConfig) {
	t.Helper()
	TestRestartPreservingStorageWithHooks(t, cfg, RestartPreservingStorageHooks{
		FirstRun:  testBeforeRestart,
		SecondRun: testAfterRestart,
	}, secondRun...)
}

func (c *implISchemasCache_nonTestApps) Get(appQName appdef.AppQName) *parser.AppSchemaAST {
	switch appQName {
	case istructs.AppQName_test1_app1, istructs.AppQName_test1_app2, istructs.AppQName_test2_app1, istructs.AppQName_test2_app2:
		return nil
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	return c.schemas[appQName]
}

func (c *implISchemasCache_nonTestApps) Put(appQName appdef.AppQName, schema *parser.AppSchemaAST) {
	switch appQName {
	case istructs.AppQName_test1_app1, istructs.AppQName_test1_app2, istructs.AppQName_test2_app1, istructs.AppQName_test2_app2:
		return
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	c.schemas[appQName] = schema
}
