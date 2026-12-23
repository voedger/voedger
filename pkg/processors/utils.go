/*
 * Copyright (c) 2024-present unTill Software Development Group B.V.
 * @author Denis Gribanov
 */

package processors

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/coreutils"
	"github.com/voedger/voedger/pkg/goutils/logger"
	"github.com/voedger/voedger/pkg/iauthnz"
	"github.com/voedger/voedger/pkg/istructs"
	"github.com/voedger/voedger/pkg/state"
	"github.com/voedger/voedger/pkg/sys"
)

// CompactRequestBody compacts valid JSON for logging and preserves other request bodies as received.
func CompactRequestBody(body []byte) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, body); err != nil {
		return string(body)
	}
	return buf.String()
}

func RetryAfterSecondsOnLimitExceeded(appDef appdef.IAppDef, limit appdef.QName) int {
	rate := appdef.Limit(appDef.Type, limit).Rate()
	seconds := int(math.Ceil(rate.Period().Seconds() / float64(rate.Count())))
	if seconds < 1 {
		return 1
	}
	return seconds
}

// CheckUnexpectedFields validates that all keys in args are known fields of argsType.
// Returns HTTP 400 SysError if unexpected fields are found.
// Skips the check if argsType is nil, args is empty, or argsType does not implement IWithFields.
func CheckUnexpectedFields(args map[string]any, argsType appdef.IType) error {
	if argsType == nil || len(args) == 0 {
		return nil
	}
	wf, ok := argsType.(appdef.IWithFields)
	if !ok {
		return nil
	}
	var unexpected []string
	for key := range args {
		if wf.Field(key) == nil {
			unexpected = append(unexpected, key)
		}
	}
	if len(unexpected) > 0 {
		slices.Sort(unexpected)
		return coreutils.NewHTTPErrorf(http.StatusBadRequest, "unexpected field(s): "+strings.Join(unexpected, ", "))
	}
	return nil
}

func CheckResponseIntent(st state.IHostState) error {
	kb, err := st.KeyBuilder(sys.Storage_Response, appdef.NullQName)
	if err != nil {
		// notest
		return err
	}
	respIntent := st.FindIntent(kb)
	if respIntent == nil {
		return nil
	}
	respIntentValue := respIntent.BuildValue()
	statusCode := respIntentValue.AsInt32(sys.Storage_Response_Field_StatusCode)
	if statusCode == http.StatusOK {
		return nil
	}
	return coreutils.NewHTTPErrorf(int(statusCode), respIntentValue.AsString(sys.Storage_Response_Field_ErrorMessage))
}

// returns ErrWSNotInited
func GetWSDesc(wsid istructs.WSID, appStructs istructs.IAppStructs) (wsDesc istructs.IRecord, err error) {
	wsDesc, err = appStructs.Records().GetSingleton(wsid, appdef.QNameCDocWorkspaceDescriptor)
	if err == nil && wsDesc.QName() == appdef.NullQName {
		err = ErrWSNotInited
	}
	return wsDesc, err
}

func GetRoles(principals []iauthnz.Principal) (roles []appdef.QName) {
	for _, prn := range principals {
		if prn.Kind != iauthnz.PrincipalKind_Role {
			continue
		}
		roles = append(roles, prn.QName)
	}
	return roles
}

func cudOpToStringForLog(cud istructs.ICUDRow) string {
	if cud.IsNew() {
		return "create"
	}
	if cud.IsDeactivated() {
		return "deactivate"
	}
	if cud.IsActivated() {
		return "activate"
	}
	return "update"
}

func SetPrincipalsForAnonymousOnlyFunc(appDef appdef.IAppDef, funcQName appdef.QName, setter interface{ SetAuthnResult(iauthnz.AuthnResult) }) (ok bool) {
	queryType := appDef.Type(funcQName)
	rulesForQuery := []appdef.IACLRule{}
	for _, acl := range appDef.ACL() {
		if acl.Filter().Match(queryType) {
			rulesForQuery = append(rulesForQuery, acl)
		}
	}
	if len(rulesForQuery) == 1 {
		if len(rulesForQuery[0].Ops()) == 1 &&
			rulesForQuery[0].Ops()[0] == appdef.OperationKind_Execute &&
			rulesForQuery[0].Policy() == appdef.PolicyKind_Allow &&
			rulesForQuery[0].Principal().Kind() == appdef.TypeKind_Role &&
			rulesForQuery[0].Principal().QName() == iauthnz.QNameRoleAnonymous {
			setter.SetAuthnResult(iauthnz.AuthnResult{PrincipalPayload: iauthnz.GuestPrincipalPayload(), Principals: []iauthnz.Principal{{
				Kind:  iauthnz.PrincipalKind_Role,
				QName: iauthnz.QNameRoleAnonymous,
			}}})
			return true
		}
	}
	return false
}

// WithEventLogAttrs preserves event identity independently of detail logging.
func WithEventLogAttrs(logCtx context.Context, event istructs.IPLogEvent, pLogOffset istructs.Offset) context.Context {
	return logger.WithContextAttrs(logCtx, map[string]any{
		"woffset": event.WLogOffset(),
		"poffset": pLogOffset,
		"evqname": event.QName(),
	})
}

// returns logCtx enriched by `woffset`, `poffset`, `evqname` log attribs
// returns initial logCtx if verbose level is off
func LogEventAndCUDs(logCtx context.Context, event istructs.IPLogEvent, pLogOffset istructs.Offset, appDef appdef.IAppDef,
	skipStackFrames int, stage string, perCUDLogCallback func(istructs.ICUDRow) (bool, string, error), eventMessageAdds string) (enrichedCtx context.Context, err error) {
	return logEventAndCUDs(logCtx, event, pLogOffset, appDef, skipStackFrames+1, stage, perCUDLogCallback, eventMessageAdds, true)
}

// LogEventAndCUDsWithoutArgs logs event details without accessing argument payloads.
func LogEventAndCUDsWithoutArgs(logCtx context.Context, event istructs.IPLogEvent, pLogOffset istructs.Offset, appDef appdef.IAppDef,
	skipStackFrames int, stage string, perCUDLogCallback func(istructs.ICUDRow) (bool, string, error), eventMessageAdds string) (context.Context, error) {
	return logEventAndCUDs(logCtx, event, pLogOffset, appDef, skipStackFrames+1, stage, perCUDLogCallback, eventMessageAdds, false)
}

func logEventAndCUDs(logCtx context.Context, event istructs.IPLogEvent, pLogOffset istructs.Offset, appDef appdef.IAppDef,
	skipStackFrames int, stage string, perCUDLogCallback func(istructs.ICUDRow) (bool, string, error), eventMessageAdds string, logArgs bool) (enrichedCtx context.Context, err error) {
	if !logger.IsVerbose() {
		return logCtx, nil
	}
	enrichedCtx = WithEventLogAttrs(logCtx, event, pLogOffset)
	msg := eventMessageAdds
	if logArgs {
		argsJSON := []byte("{}")
		if args := event.ArgumentObject(); args != nil && args.QName() != appdef.NullQName {
			argsJSON, err = json.Marshal(coreutils.ObjectToMap(args, appDef))
			if err != nil {
				// notest
				return nil, err
			}
		}
		msg = fmt.Sprintf("args=%s", argsJSON)
		if len(eventMessageAdds) > 0 {
			msg += ", " + eventMessageAdds
		}
	}
	logger.LogCtx(enrichedCtx, skipStackFrames+1, logger.LogLevelVerbose, stage, msg)
	for cud := range event.CUDs {
		shouldLog, extraMsg := true, ""
		if perCUDLogCallback != nil {
			shouldLog, extraMsg, err = perCUDLogCallback(cud)
			if err != nil {
				return nil, err
			}
		}
		if !shouldLog {
			continue
		}
		newFieldsJSON, err := json.Marshal(coreutils.FieldsToMap(cud, appDef))
		if err != nil {
			// notest
			return nil, err
		}
		cudCtx := logger.WithContextAttrs(enrichedCtx, map[string]any{
			"rectype": cud.QName(),
			"recid":   cud.ID(),
			"op":      cudOpToStringForLog(cud),
		})
		msg := fmt.Sprintf("newfields=%s", newFieldsJSON)
		if len(extraMsg) > 0 {
			msg += ", " + extraMsg
		}
		logger.LogCtx(cudCtx, skipStackFrames+4, logger.LogLevelVerbose, stage+".log_cud", msg) // +4 because call stack goes from cudType.enumRecs() here
	}
	return enrichedCtx, nil
}
