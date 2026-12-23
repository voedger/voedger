---
change_id: 2611081205-preserve-grants-drop-principal-wsid
type: fix
issue_url: https://untill.atlassian.net/browse/AIR-5213
domains: [prod]
scope: [auth, apps]
breaking: true
---

# Change request: Preserve enrichment grants and remove Principal.WSID

Refs:

- [AIR-5213: Remove Principal.WSID and separate effective principals from token grants](./issue-AIR-5213.md)

## Why

`Principal.WSID` conflates role applicability with Subject identity: it denotes the request Workspace for a Role Principal and the ProfileWorkspace for a User or Device Principal. Authentication projects token grants into effective Principals without retaining each role's original Scope, WSID, or source.

Enrichment reconstructs grants from all effective Principals and binds each of them, with owned-by scope, to the request Workspace. Because the source of a role is lost, two kinds of roles reach the children of the request Workspace although nothing assigns them there:

- A role supplied only by a carried grant becomes a new grant one ownership level lower
- A `sys` role becomes valid in every child. A caller with `sys.WorkspaceOwner` can assign `sys.System` to itself through a direct CUD of `sys.Subject`, because only the invitation flow checks Subject roles

Problematic example 1, a carried role:

- Workspace 100 owns Workspace 200, and Workspace 200 owns Workspace 300
- A regular token contains `{Scope: RoleScopeWorkspacesOwnedBy, WSID: 100, QName: sys.WorkspaceOwner}`
- That grant authorizes Workspace 200 but does not authorize Workspace 300
- No Subject, ownership, or GlobalRole independently grants WorkspaceOwner to the User in Workspace 200

| Request                                                        | Workspace | Actual result                                                                                                           |
| -------------------------------------------------------------- | --------- | ----------------------------------------------------------------------------------------------------------------------- |
| An operation requiring WorkspaceOwner using the original token | 300       | 403 Forbidden                                                                                                           |
| q.sys.EnrichPrincipalToken using the original token            | 200       | 200 OK; EnrichedToken additionally contains `{Scope: RoleScopeWorkspacesOwnedBy, WSID: 200, QName: sys.WorkspaceOwner}` |
| The same operation using EnrichedToken                         | 300       | 200 OK                                                                                                                  |

Problematic example 2, a self-assigned `sys` role:

- The User's ProfileWorkspace owns Workspace 100, and Workspace 100 owns Workspace 200
- The User has no role in Workspace 200

| Request                                                                              | Workspace | Actual result                                                                                      |
| ------------------------------------------------------------------------------------ | --------- | -------------------------------------------------------------------------------------------------- |
| c.sys.CUD that creates a `sys.Subject` assigning `sys.System` to the User            | 100       | 200 OK                                                                                             |
| q.sys.EnrichPrincipalToken                                                           | 100       | 200 OK; EnrichedToken contains `{Scope: RoleScopeWorkspacesOwnedBy, WSID: 100, QName: sys.System}` |
| API v2 creation of a document that only `sys.System` can create, using EnrichedToken | 200       | 201 Created                                                                                        |

The grant does not apply in Workspace 100 itself, but it applies in each child of 100, including children created later. Deactivating the Subject does not remove it, and refresh keeps it.

## What

- Remove `Principal.WSID`; keep the target Application and Workspace in request context and Subject identity in PrincipalPayload
- Return one AuthnResult with the original PrincipalPayload, effective Principals, and SubjectRoles: the distinct roles that active Subjects in the request Workspace assign to the canonical Login or the captured Alias
- For a regular token, add `{Scope: RoleScopeWorkspacesOwnedBy, WSID: requestWSID, QName: role}` for each role in SubjectRoles outside the `sys` package
- Add no grant for `sys` roles, including `sys` roles that Subjects assign, or for GlobalRoles, ownership-derived roles, Device eligibility, the derived System role, authentication markers, and carried grants
- Add no grants to API tokens
- Preserve every existing grant tuple and identity claim, including unmatched grants, canonical Login, Alias, SubjectKind, ProfileWSID, GlobalRoles, and IsAPIToken
- Deduplicate additions by the complete `{Scope, WSID, QName}` tuple without changing or removing original entries
- Preserve the endpoint URL, bearer authentication, Login argument, EnrichedToken response field, endpoint authorization, and issuance lifetime
- Preserve the complete payload and scope information through refresh

Breaking changes:

- Exported Go API: `IAuthenticator.Authenticate` returns `AuthnResult`, and `Principal.WSID` is removed
- An owner of a Workspace no longer gets access to its children through enrichment. A client that needs child access must assign a role outside the `sys` package through a Subject in the parent, and the child Workspace kind must grant that role
- `sys` roles from Subjects, GlobalRoles, and Device eligibility no longer pass to children
- Re-enrichment in a child no longer passes carried roles to the grandchildren
- An exact-Workspace grant in a regular token now applies in a Workspace that has no descriptor; before, authentication matched token grants only when the request Workspace descriptor existed
- Tokens issued before the update keep their wider grants until they expire; refresh preserves them

## How

Approaches considered:

- Reconstruct new grants from all effective Principals (current behavior): loses role origin, passes carried roles one level lower, and passes `sys` roles to children
- Add exact-Workspace grants for Subject roles: removes child delegation, which is the only purpose of enrichment for known clients. In the request Workspace the Subjects already supply the same roles on each request, so such a grant only keeps a role after its Subject is deactivated
- Store explicit child targets in Subjects: precise for each child, but needs a Subject schema change, a CUD validator, invitation arguments, and client changes; deferred to a separate change if a need appears. A target outside the children of the Subject's Workspace is not an option: a caller who can write Subjects in one Workspace could then give itself roles in any Workspace
- Add owned-by grants bound to the request Workspace for Subject roles outside the `sys` package: selected because it keeps child delegation for Subject-assigned roles, removes the passing of carried and `sys` roles, and needs no schema change

Decisions:

- Collect SubjectRoles when Subjects are read for the canonical Login and the captured Alias, independently of effective-Principal deduplication, so a role that another source also supplies stays a candidate
- Keep `sys` roles in SubjectRoles and exclude them in enrichment with `iauthnz.IsSystemRole`, the same check that invitations use
- Read AuthnResult from the request workpiece without reauthentication, repeated Subject reads, or repeated Device eligibility checks
- Clone the original Roles slice before appending additions, preserving the authentication result and its backing storage
- Keep role composition order, System short-circuits, scope-aware validation, legacy scope normalization, exact-grant matching, and immediate-owner matching of owned-by grants without recursion
- Keep the enrichment endpoint authorization unchanged
- Express requirements, specifications, code, comments, and tests using platform concepts

Acceptance criteria:

- A User with an active Subject in Workspace 100 that another User owns, assigning a role outside `sys`, enriches at 100 and can use that role in each immediate child of 100 without a Subject there, but not in the grandchildren of 100
- Enrichment adds no grant for `sys` roles from Subjects, GlobalRoles, ownership, Device eligibility, the System identity, or carried grants
- A self-assigned `sys.System` Subject role in 100 does not make the enriched token valid as System in a child of 100
- Without a Subject in the child, re-enrichment in the child does not pass a carried exact or owned-by role to the grandchildren
- Canonical Login and Alias Subjects both contribute roles, for User and Device tokens
- Repeated enrichment in one Workspace adds each tuple once; tuples that share a QName stay distinct when Scope or WSID differs; original grants and identity claims stay unchanged
- API-token enrichment returns the original payload
- Refresh preserves the enriched payload
- If a Subject is the only source of access to the parent, deactivating it ends parent access for the original token, the enriched token, and its refreshed copy. Previously issued child grants keep their original scope

Assumptions:

- Known clients of the endpoint enrich with roles outside the `sys` package that invitations assign; invitations already reject `sys` roles. The reseller portal in web-portals enriches in an administration or reseller Workspace and uses the token in its child Workspaces with `air.*` roles

Out of scope, each for a separate change:

- Validation of `sys.Subject` roles on direct CUD with the rules that invitations use
- Revocation: grants added by enrichment stay after the Subject is deactivated, and refresh has no limit
- Lifetime of an enriched API token: enrichment issues it with DefaultPrincipalTokenExpiration
- Explicit child targets for Subject roles
- New endpoint parameters, a separate delegation API, and changes to role inheritance or legacy authorization policy

References:

- [Authentication boundary](../../../../../pkg/iauthnz/authn-interface.go)
- [Principal and identity types](../../../../../pkg/iauthnz/authn-types.go)
- [System role check](../../../../../pkg/iauthnz/utils.go)
- [Role source composition](../../../../../pkg/iauthnzimpl/impl.go)
- [Token enrichment endpoint](../../../../../pkg/sys/authnz/impl_enrichprincipaltoken.go)
- [Principal payload and grant scopes](../../../../../pkg/itokens-payloads/types.go)
- [Scope validation and legacy normalization](../../../../../pkg/itokens-payloads/impl_principalpayload.go)
- [Invitation role validation](../../../../../pkg/sys/invite/utils.go)
- [Child Workspace authorization tests](../../../../../pkg/sys/it/impl_childworkspace_test.go)
- [Endpoint declaration and authorization](../../../../../pkg/sys/sys.vsql)
- [Authorization role expansion](../../../../../pkg/processors/oldacl/utils.go)

## Domain design

- [x] update: [prod/domain.md](../../../../specs/prod/domain.md)
  - distinguish: request-local Principal authorization from Subject identity and token-carried RoleGrant values

- [x] update: [prod/auth/context.md](../../../../specs/prod/auth/context.md)
  - define: WSID-free effective Principals and identity obtained from the immutable original token payload
  - define: `AuthnResult.subject_roles` as the Subject roles of the request Workspace, recorded independently of Principal deduplication and including `sys` roles
  - define: enrichment rules: owned-by grants bound to the request Workspace for Subject roles outside `sys`, no grants from other sources, original grant preservation, full tuple equality, and unchanged API-token payloads
  - add: membership invariant that enrichment can pass membership roles to the immediate children of the membership Workspace
  - document: grants added by enrichment do not follow later Subject changes

## Functional design

- [x] create: [auth/token-enrichment.feature](../../../../specs/prod/auth/token-enrichment.feature)
  - Feature specification: Subject roles outside `sys` reach the immediate children through owned-by grants; `sys` roles and other sources add no grants; re-enrichment does not pass carried roles further; original claims, deduplication, and API-token payloads are preserved

- [x] update: [auth/authn.feature](../../../../specs/prod/auth/authn.feature)
  - specify: refresh with no grants or mixed owned-by and exact grants preserves the complete PrincipalPayload, Application, issued lifetime, response ProfileWSID, expiration, and Content-Type

## Technical design

- [x] update: [prod/auth/arch.md](../../../../specs/prod/auth/arch.md) and [prod/auth/arch-authz.md](../../../../specs/prod/auth/arch-authz.md)
  - define: AuthnResult with PrincipalPayload, effective Principals, and SubjectRoles, including Guest, API-token, System, and error paths
  - document: SubjectRoles collection independently of effective-role deduplication, including `sys` roles; enrichment selects the roles that produce grants
  - document: canonical Login and Alias lookups, ownership and Device-derived roles, exact-grant matching without a descriptor, existing System short-circuits, and atomic failure results
  - document: grants added by enrichment are owned-by grants that apply in the immediate children of the enrichment Workspace

- [x] update: [prod/auth/arch-tokens.md](../../../../specs/prod/auth/arch-tokens.md)
  - document: immutable payload copying and owned-by tuples bound to the request Workspace for SubjectRoles outside `sys`, with complete tuple deduplication and no API-token additions
  - document: existing endpoint authorization, response shape, DefaultPrincipalTokenExpiration, no additional source reads, scope-aware validation, legacy scope normalization, and scope-preserving refresh and serialization
  - document: rolling-update compatibility for tokens issued with the earlier, wider grants

- [x] update: [prod/auth/authn--td.md](../../../../specs/prod/auth/authn--td.md)
  - document: refresh preserves the complete PrincipalPayload, including grant scopes and bindings, Application, and issued lifetime

- [x] update: [prod/apps/arch-processing.md](../../../../specs/prod/apps/arch-processing.md)
  - document: authentication-result propagation and reset across command, query v1/v2, and subscription processing
  - define: PrincipalPayload for identity, Principals for authorization, and SubjectRoles for enrichment grants
  - document: RequestSubject identity projection, System and Guest checks, diagnostics, and verification ownership

## Construction

At `d6c16b01e`, the handler adds an exact grant for every Subject role, including `sys` roles. Five subtests in `TestTokenEnrichment` and `TestSysSubjectRolesAddNoGrants` fail. The enrichment subtest in `TestForeignAuthorization` still expects an exact `sys.WorkspaceOwner` grant and successful writes after Subject deactivation.

Complete the correction in this order.

1. Grant the test role permission to enrich in the [test application](#test-application)
2. Replace the conflicting [integration test](#tests) and reproduce the failures through `q.sys.EnrichPrincipalToken`
3. Correct [grant creation](#token-enrichment) without changing authentication, refresh, or production permissions
4. Run the [platform and client checks](#validation) with freshly issued tokens before testing existing grants

### Tests

- [x] update: [pkg/iauthnz/utils_test.go](../../../../../pkg/iauthnz/utils_test.go)
  - verify: request-local System role checks without Principal.WSID

- [x] update: [pkg/iauthnzimpl/impl_test.go](../../../../../pkg/iauthnzimpl/impl_test.go)
  - verify: original payload preservation, User/Device/Guest/API/System identity, explicit and legacy scopes, role deduplication, and empty results on failure
  - verify: SubjectRoles for canonical Login and Alias Subjects, including roles that GlobalRoles also supply and a Subject `sys.System` role
  - verify: no Subject reads and no SubjectRoles for API tokens
  - reuse: shared MockAppStructs, MockRecords, and TestObject descriptors through `newAuthenticationApp`, which replaces `AppStructsWithTestStorage` and the local storage doubles
  - count: Login and Subject reads explicitly and keep explicit Device eligibility expectations
  - replace: `TestSubjectRolesResolveAgainstLoginAndAlias` with `TestAuthenticationPayload`, and move the early-return identity cases of `TestAuthenticate` into its subtests
  - add: `TestLegacyAuthenticationPayload`, `TestDeviceEligibilityIsRequiredWithoutRoleGrant`, and `TestSubjectLookupFailureDiscardsAuthenticationResult`

- [x] remove: `pkg/sys/storages/impl_subject_storage_test.go`
  - consolidate: RequestSubject identity projection and Token checks into state-provider tests, which add storage-key equality and callback freshness checks

- [x] update: [state/stateprovide/impl_host_state_test.go](../../../../../pkg/state/stateprovide/impl_host_state_test.go)
  - verify: PrincipalPayload-based identity with request Workspace different from ProfileWSID, Token retrieval, key equality, and fresh callback values

- [x] update: [pkg/processors/utils_test.go](../../../../../pkg/processors/utils_test.go)
  - verify: anonymous-only result replacement and synthetic Guest identity

- [x] update: [processors/query/impl_test.go](../../../../../pkg/processors/query/impl_test.go)
  - verify: a real query extension reads Login, SubjectKind, ProfileWSID, and Token through RequestSubject when no User or Device Principal is emitted

- [x] update: [processors/n10n/impl_test.go](../../../../../pkg/processors/n10n/impl_test.go)
  - verify: per-Workspace subscription authorization and unauthorized/forbidden response mapping using shared descriptor mocks

- [x] create: [processors/oldacl/impl_test.go](../../../../../pkg/processors/oldacl/impl_test.go)
  - Test reserved Guest identity matching against all identity fields
  - Verify authorization role ancestry and explicit legacy role expansion without changing the input
  - Verify Verbose denial diagnostics and suppression below Verbose severity

- [x] create: [sys/authnz/impl_enrichprincipaltoken_test.go](../../../../../pkg/sys/authnz/impl_enrichprincipaltoken_test.go)
  - `TestTokenEnrichment`: scenario subtests that expect owned-by tuples bound to the request Workspace
  - add: cases in which `sys.WorkspaceOwner`, `sys.WorkspaceDevice`, and `sys.System` from SubjectRoles add no grants while other Subject roles of the same request do
  - `TestSysSubjectRolesAddNoGrants`: a Device case in which a Subject role outside `sys` is added and `sys.WorkspaceDevice` is not, and no repeated Subject reads or Device eligibility checks during enrichment
  - `TestEnrichmentRejectsMissingBearerToken`: missing-bearer rejection without an enriched token
  - verify: original payload and backing-storage isolation, tuple deduplication, explicit Scope claims, and API-token payload equality
  - use: one `require` instance created as the first statement of each root test and shared by its subtests and helpers
  - map: "Enrichment adds each Subject role once and keeps the original claims", "API-token enrichment returns the original payload", and the `sys.System` row of "Enrichment adds no grant for a sys role or a role from another source" to named production-path cases

- [x] update: [sys/it/impl_authn_feature_test.go](../../../../../pkg/sys/it/impl_authn_feature_test.go)
  - verify: complete refresh payload, Application, lifetime, ProfileWSID, expiration, Content-Type, and new issuance through the real endpoint with no grants and mixed-scope grants
  - move: the refresh scenario from `TestAuthn` to the new `TestRefreshPrincipalToken`, with one subtest per Examples row and the traceability tag `[~server.authnz/it.TestRefreshPrincipalToken~impl]`

- [x] update: [sys/it/impl_childworkspace_test.go](../../../../../pkg/sys/it/impl_childworkspace_test.go)
  - Replace the enrichment subtest of `TestForeignAuthorization` with a test of access through a parent Subject
  - Use a regular User with no token grants and no independent access to the test Workspaces
  - Assign `app1pkg.SpecialAPITokenRole` to the User through the parent Subject
  - Check that reading articles returns `200` in the parent and `403` in the child before enrichment
  - Call `q.sys.EnrichPrincipalToken` in the parent and verify exactly one new owned-by grant bound to the parent
  - Check that the enriched token returns `200` in the child and `403` in the grandchild
  - Deactivate the parent Subject and refresh the enriched token in the User's ProfileWorkspace
  - Expect `403` for the parent read with the original, enriched, and refreshed tokens
  - Verify that the enriched and refreshed tokens still allow the child read and deny the grandchild read
  - In a separate case, verify that a parent Subject assigning `sys.System` adds no grant and child access remains forbidden
  - Verify that re-enrichment in the child cannot extend carried exact or owned-by grants to the grandchild
  - Check that refresh preserves the payload and its access boundaries
  - map: "Token enrichment allows work in a foreign child Workspace of the member's Workspace", "Re-enrichment in a child does not pass a carried role to the grandchildren", and every row of "Enrichment adds no grant for a sys role or a role from another source"; the `sys.System` row also checks access in a child
  - use: shared VIT setup, explicit expected HTTP statuses, no automatic retries for access checks, and feature-to-test traceability with verbatim steps and Examples rows
  - extract: shared helpers for child Workspaces, Subjects, token issue and decoding, scope-claim removal, enrichment, and article reads, and the `articlesQueryBody` constant that the API token subtest and `TestRoleScopedToOneForeignWorkspace` also use
  - use: the root `require` instance in all subtests and helpers

- [x] update: [tests/wasm/main_test.go](../../../../../pkg/iextengine/wazero/_testdata/tests/wasm/main_test.go)
  - verify: extension-visible SubjectKind, Login, ProfileWSID, and Token through PrincipalPayload-based test-state fixtures

### Test application

- [x] update: [pkg/vit/schemaTestApp1.vsql](../../../../../pkg/vit/schemaTestApp1.vsql)
  - add: `GRANT EXECUTE ON QUERY sys.EnrichPrincipalToken TO SpecialAPITokenRole` so that a Subject role outside `sys` alone authorizes enrichment, as it does for known clients

### Authentication and request state

- [x] update: [pkg/coreutils/mock.go](../../../../../pkg/coreutils/mock.go)
  - extend: shared MockAppStructs with nil-safe AppTokens expectations, retaining ClusterAppID and the existing interface compliance checks
  - reuse: shared records and other interface mocks instead of duplicating general dependency boundaries

- [x] update: [pkg/iauthnz/authn-types.go](../../../../../pkg/iauthnz/authn-types.go)
  - remove: Principal.WSID
  - define: AuthnResult with PrincipalPayload, Principals, and distinct SubjectRoles

- [x] update: [pkg/iauthnz/authn-interface.go](../../../../../pkg/iauthnz/authn-interface.go)
  - return: AuthnResult and error from Authenticate
  - remove: the unused NewDefaultAuthenticatorType declaration

- [x] update: [pkg/iauthnz/utils.go](../../../../../pkg/iauthnz/utils.go)
  - implement: request-local System checks and shared synthetic Guest identity construction

- [x] update: [pkg/iauthnzimpl/impl.go](../../../../../pkg/iauthnzimpl/impl.go)
  - implement: original payload retention, WSID-free effective-role deduplication, SubjectRoles collection, and complete result clearing on failure
  - collect: SubjectRoles from canonical Login and Alias Subjects, and from `sys.Guest` Subjects for anonymous requests, independently of effective-role deduplication
  - apply: carried exact and owned-by grants, GlobalRoles, ownership, and Device eligibility to effective Principals only
  - preserve: source evaluation order and System short-circuits
  - match: exact grants by requestWSID independently of a descriptor and owned-by grants by immediate OwnerWSID
  - return: the synthetic Guest PrincipalPayload for anonymous requests, and only the SubjectKind in the unsupported-subject-kind error

- [x] update: [pkg/state/types.go](../../../../../pkg/state/types.go)
  - replace: Principal callbacks with PrincipalPayload callbacks for command and query identity

- [x] update: [state/stateprovide/impl_command_processor_state.go](../../../../../pkg/state/stateprovide/impl_command_processor_state.go) and [state/stateprovide/impl_query_processor_state.go](../../../../../pkg/state/stateprovide/impl_query_processor_state.go)
  - wire: PrincipalPayload providers into RequestSubject

- [x] update: [sys/storages/impl_subject_storage.go](../../../../../pkg/sys/storages/impl_subject_storage.go)
  - project: identity from PrincipalPayload while retaining storage fields and the Token callback

- [x] update: [state/teststate/impl.go](../../../../../pkg/state/teststate/impl.go) and [state/teststate/interface.go](../../../../../pkg/state/teststate/interface.go)
  - accept: explicit PrincipalPayload fixtures in PutRequestSubject and wire them into state providers

### Request processors and authorization

- [x] update: [pkg/processors/types.go](../../../../../pkg/processors/types.go)
  - expose: the shared authentication result through GetAuthnResult in place of GetPrincipals

- [x] update: [pkg/processors/utils.go](../../../../../pkg/processors/utils.go)
  - initialize: anonymous-only authentication results with synthetic Guest identity and no enrichment authority

- [x] update: [processors/command/impl.go](../../../../../pkg/processors/command/impl.go) and [processors/command/types.go](../../../../../pkg/processors/command/types.go)
  - propagate: authentication results, reset request state, project PrincipalPayload identity, and migrate System checks and legacy authorization
  - preserve: existing Verbose fallback-success diagnostics

- [x] update: [processors/query/impl.go](../../../../../pkg/processors/query/impl.go)
  - propagate: authentication results through query v1 authorization and extension execution; expose GetAuthnResult and reset the result on release
  - reset: the result on authentication failure, and check the System role in the Workspace activity check without Principal.WSID

- [x] update: [processors/query2/impl.go](../../../../../pkg/processors/query2/impl.go) and [processors/query2/util.go](../../../../../pkg/processors/query2/util.go)
  - propagate: authentication results through query v2 authorization and state construction, expose GetAuthnResult, and reset results on release
  - reset: the result on authentication failure, and check the System role in the Workspace activity check without Principal.WSID

- [x] update: [query2/impl_auth_refresh_handler.go](../../../../../pkg/processors/query2/impl_auth_refresh_handler.go)
  - populate: refresh response ProfileWSID from PrincipalPayload
  - use: PrincipalPayload.ProfileWSID in the `sys.RefreshPrincipalToken` federation URL, and `jsonu.Jprintf` for the response body

- [x] update: [query2/impl_cdocs_handler.go](../../../../../pkg/processors/query2/impl_cdocs_handler.go), [query2/impl_docs_handler.go](../../../../../pkg/processors/query2/impl_docs_handler.go), and [query2/impl_view_handler.go](../../../../../pkg/processors/query2/impl_view_handler.go)
  - pass: effective Principals and PrincipalPayload to legacy result authorization while retaining existing diagnostics

- [x] update: [processors/n10n/impl_subscribeandwatch.go](../../../../../pkg/processors/n10n/impl_subscribeandwatch.go)
  - use: each subscription Workspace's authentication result independently

- [x] update: [processors/oldacl/acl.go](../../../../../pkg/processors/oldacl/acl.go), [processors/oldacl/impl.go](../../../../../pkg/processors/oldacl/impl.go), and [processors/oldacl/utils.go](../../../../../pkg/processors/oldacl/utils.go)
  - match: Guest access using PrincipalPayload identity, and role access using request-local Principals without WSID
  - preserve: authorization ancestry and legacy role expansion, input immutability, and Verbose diagnostics
  - remove: WSID from Principal formatting

### Token enrichment

- [x] update: [sys/authnz/impl_enrichprincipaltoken.go](../../../../../pkg/sys/authnz/impl_enrichprincipaltoken.go)
  - Iterate over the request's `AuthnResult.SubjectRoles` snapshot in place of the role Principals and their WSID
  - Skip each role for which `iauthnz.IsSystemRole(role)` returns true
  - Replace `RoleScopeWorkspace` with `RoleScopeWorkspacesOwnedBy` when constructing a new grant
  - Append `{Scope: RoleScopeWorkspacesOwnedBy, WSID: args.WSID, QName: role}` only if the full tuple is absent
  - Preserve all incoming grants, including exact grants with the same WSID and QName
  - Leave the API-token payload unchanged without a token-kind branch: authentication returns no SubjectRoles for API tokens
  - Reject a missing bearer token with `itokens.ErrInvalidToken`
  - Read the payload from the request's `AuthnResult.PrincipalPayload` instead of validating the token again, and clone its Roles slice before appending grants
  - Keep the Application binding and `DefaultPrincipalTokenExpiration`, and return the shared `issuePrincipalTokenRR` in place of the handler's own `enrichPrincipalTokenRR`

### Validation

- [x] verify: enrichment sources and ownership boundaries
  - run: `go test ./pkg/iauthnz ./pkg/iauthnzimpl ./pkg/sys/authnz -count=1`
  - Run `go test ./pkg/sys/it -run '^Test(ForeignAuthorization|RoleScopedToOneForeignWorkspace|RefreshPrincipalToken|Invites)$' -count=1`
  - verify: Subject roles outside `sys` reach the immediate children only; `sys` roles and other sources add no grants; carried roles are not passed further
  - verify: original payload immutability, complete tuple deduplication, API-token non-expansion, and scope-preserving refresh

- [x] verify: authentication-result integration
  - run: focused tests for coreutils, itokens-payloads, itokensjwt, processors, command, query, query2, oldacl, N10n, stateprovide, and storages without repeating packages already validated unless changes or failures require it
  - run: `go -C pkg/iextengine/wazero/_testdata test ./tests/wasm -run '^Test_CommandStorages$' -count=1`
  - run: `go test ./... -run '^$'` to compile root-module packages and tests without executing unrelated suites
  - verify: canonical identity, API and System identity, Guest matching, request isolation, explicit scope semantics, legacy normalization, and existing endpoint authorization

- [x] Verify Resellers Portal access with `airs-bp3` against this branch
  - Test `air.ResellersAdmin` in `air.Resellers` with an `air.Reseller` child
  - Test `air.UntillPaymentsReseller` in `air.Reseller` with an `air.UntillPayments` child
  - For each case, sign in as a parent member without independent child access or existing grants
  - Expect `200` from `q.sys.EnrichPrincipalToken` in the parent
  - Use the returned `EnrichedToken` for each child request in the table
  - Verify delivery to the test email capture service
  - Repeat with an existing owned-by grant and verify that enrichment preserves it without duplication

| Child request after fresh sign-in and enrichment                    | Air baseline `0c23ebc74` | Branch `d6c16b01e` | Expected after correction |
| ------------------------------------------------------------------- | ------------------------ | ------------------ | ------------------------- |
| Read `air.Reseller` or `air.UntillPayments` with `q.sys.Collection` | 200                      | 403                | 200                       |
| List `sys.Invite` with `q.sys.Collection`                           | 200                      | 403                | 200                       |
| Send an invitation with `c.sys.InitiateInvitationByEMail`           | 200                      | 403                | 200                       |

- [x] Verify membership removal in `airs-bp3`
  - Invite a User with no other reseller access as `air.UntillPaymentsReseller`
  - As the User, accept the invitation and enrich the token in the reseller Workspace
  - As the owner, cancel the accepted invitation
  - When the invitation reaches `Cancelled`, refresh the User's enriched token
  - Read `air.Reseller` with the original, enriched, and refreshed tokens, in that order
  - Expect `403, 403, 403` as on `0c23ebc74`. The branch at `d6c16b01e` returned `403, 200, 200`

- [x] Check related client flows before the merge
  - Check reseller and location creation followed by invitations, role updates, cancellation, location rates, and deactivation
  - Run the Air integration tests for Backoffice support access, POS device linking, and payments

- [x] review: platform design and implementation
  - compare: the complete change against main and the requirements in What, including both examples in Why
  - verify: one SubjectRoles snapshot, no duplicated source lookups or candidate abstractions, and no dependence on Principal.WSID
  - verify: specifications share canonical grant rules and contain no consumer-specific names or dependencies
  - verify: every modified root test initializes require once as its first statement; shared mocks and independent expectations exercise production behavior
  - verify: feature Scenario names, verbatim step and Examples mappings, exactly one When and Then per Scenario, and precise observable outcomes
  - verify: every Scenario, Examples row, and acceptance criterion has mapped production assertions; token-claim checks alone do not prove the child and grandchild access boundaries
  - run: formatting, scoped lint, relative-link and changed-file coverage checks, and `git diff --check`
  - report: only the unit, VIT, compilation, and source-review checks actually performed
