/*
 * Copyright (c) 2020-present unTill Pro, Ltd.
 */

package authnz

import (
	"context"
	"slices"

	"github.com/voedger/voedger/pkg/iauthnz"
	"github.com/voedger/voedger/pkg/istructs"
	"github.com/voedger/voedger/pkg/istructsmem"
	"github.com/voedger/voedger/pkg/itokens"
	payloads "github.com/voedger/voedger/pkg/itokens-payloads"
	"github.com/voedger/voedger/pkg/processors"
	"github.com/voedger/voedger/pkg/sys/storages"
)

// targetApp/requestWS/q.sys.EnrichPrincipalToken
// bearer token; WorkspaceOwner or a role with an explicit EXECUTE grant
func provideExecQryEnrichPrincipalToken(atf payloads.IAppTokensFactory) istructsmem.ExecQueryClosure {
	return func(_ context.Context, args istructs.ExecQueryArgs, callback istructs.ExecQueryCallback) (err error) {
		appTokens := atf.New(args.State.App())

		principalToken, err := storages.GetPrincipalTokenFromState(args.State)
		if err != nil {
			return err
		}

		if principalToken == "" {
			return itokens.ErrInvalidToken
		}
		result := args.Workpiece.(processors.IProcessorWorkpiece).GetAuthnResult()
		principalPayload := result.PrincipalPayload
		principalPayload.Roles = slices.Clone(principalPayload.Roles)

		// Subject roles outside sys apply in the immediate children of the request Workspace
		// API-token authentication supplies no SubjectRoles, so an API token gets no additions
		for _, role := range result.SubjectRoles {
			if iauthnz.IsSystemRole(role) {
				continue
			}
			newRole := payloads.RoleType{
				Scope: payloads.RoleScopeWorkspacesOwnedBy,
				WSID:  args.WSID,
				QName: role,
			}
			if !slices.Contains(principalPayload.Roles, newRole) {
				principalPayload.Roles = append(principalPayload.Roles, newRole)
			}
		}

		enrichedToken, err := appTokens.IssueToken(DefaultPrincipalTokenExpiration, &principalPayload)
		if err != nil {
			return err
		}
		return callback(&issuePrincipalTokenRR{principalToken: enrichedToken})
	}
}
