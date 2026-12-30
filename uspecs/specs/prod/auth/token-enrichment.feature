Feature: Principal token enrichment

  Clients enrich a PrincipalToken in a Workspace to use the roles that Subjects assign there in the immediate children of that Workspace
  Enrichment preserves the identity and the grants that the PrincipalToken already carries

  Background:
    Given the Application and all Workspaces in the scenario are initialized and active
    And no role assignments or token grants exist except those stated
    And test.manager is allowed to call q.sys.EnrichPrincipalToken and to read test.articles in every Workspace of the scenario
    And request bodies are valid and automatic retries are disabled
    And enrichment requests select EnrichedToken and use the canonical Login in args.Login

  Rule: Enrichment passes Subject roles to the children of the Workspace

    Scenario: Token enrichment allows work in a foreign child Workspace of the member's Workspace
      Given the ProfileWorkspace of User Login "bob" owns Workspace 100
      And Workspace 100 owns Workspace 200, and Workspace 200 owns Workspace 300
      And User Login "alice" has a regular PrincipalToken with no RoleGrants
      And an active Subject in Workspace 100 assigns test.manager to "alice"
      When Client sends these requests in order, waiting for each response:
        | Request | Workspace | Operation                         | Token    | Save token as |
        | 1       | 200       | q.sys.Collection of test.articles | original |               |
        | 2       | 100       | q.sys.EnrichPrincipalToken        | original | enriched      |
        | 3       | 200       | q.sys.Collection of test.articles | enriched |               |
        | 4       | 300       | q.sys.Collection of test.articles | enriched |               |
      Then the responses are:
        | Request | Status        |
        | 1       | 403 Forbidden |
        | 2       | 200 OK        |
        | 3       | 200 OK        |
        | 4       | 403 Forbidden |
      And the enriched token has the original decoded PrincipalPayload plus only {Scope: RoleScopeWorkspacesOwnedBy, WSID: 100, QName: test.manager}

    Scenario Outline: Enrichment adds no grant for a sys role or a role from another source
      Given Workspace 100 owns Workspace 200
      And a valid regular PrincipalToken is authorized in Workspace 200 only through <source>
      When Client calls q.sys.EnrichPrincipalToken in Workspace 200 with this token
      Then the response is 200 OK with the original decoded PrincipalPayload unchanged

      Examples:
        | source                                                     |
        | Workspace ownership through ProfileWSID 100                |
        | GlobalRoles [sys.WorkspaceOwner]                           |
        | an active Subject in Workspace 200 that assigns sys.System |
        | Device eligibility of a Device token                       |
        | the System identity with ProfileWSID NullWSID              |

    Scenario Outline: Re-enrichment in a child does not pass a carried role to the grandchildren
      Given Workspace 100 owns Workspace 200, and Workspace 200 owns Workspace 300
      And a valid regular User token with ProfileWSID 42 carries only this RoleGrant:
        | Scope   | WSID         | QName        |
        | <scope> | <grant_wsid> | test.manager |
      And the grant's Scope field is <scope_encoding>
      And no Subject in Workspace 200 assigns roles to this User
      When Client sends these requests in order, waiting for each response:
        | Request | Workspace | Operation                         | Token    | Save token as |
        | 1       | 200       | q.sys.EnrichPrincipalToken        | original | enriched      |
        | 2       | 300       | q.sys.Collection of test.articles | enriched |               |
      Then the responses are:
        | Request | Status        |
        | 1       | 200 OK        |
        | 2       | 403 Forbidden |
      And the enriched token has the original decoded PrincipalPayload unchanged
      And its RoleGrant has an explicit Scope field

      Examples:
        | scope                      | grant_wsid | scope_encoding |
        | RoleScopeWorkspacesOwnedBy | 100        | explicit       |
        | RoleScopeWorkspacesOwnedBy | 100        | absent         |
        | RoleScopeWorkspace         | 200        | explicit       |

  Rule: Enrichment preserves the original token

    Scenario Outline: Enrichment adds each Subject role once and keeps the original claims
      Given Workspace 100 owns Workspace 200
      And a valid regular PrincipalToken identifies <subject_kind> Login "canonical" with Alias "alias" and ProfileWSID 42
      And its GlobalRoles are [test.global, test.shared] and its issued lifetime is 17 minutes
      And it carries these RoleGrants:
        | Scope                      | WSID | QName          |
        | RoleScopeWorkspacesOwnedBy | 100  | test.carried   |
        | RoleScopeWorkspacesOwnedBy | 999  | test.unmatched |
        | RoleScopeWorkspace         | 200  | test.existing  |
      And active Subjects in Workspace 200 assign these roles:
        | Login     | Roles                                                 |
        | canonical | sys.WorkspaceOwner, test.shared, test.subject         |
        | alias     | test.subject, test.alias, test.carried, test.existing |
      When Client sends these requests in order, waiting for each response:
        | Request | Workspace | Operation                  | Token    | Save token as |
        | 1       | 200       | q.sys.EnrichPrincipalToken | original | enriched      |
        | 2       | 200       | q.sys.EnrichPrincipalToken | enriched | repeated      |
      Then the responses are:
        | Request | Status |
        | 1       | 200 OK |
        | 2       | 200 OK |
      And both returned tokens have the same decoded PrincipalPayload
      And both tokens retain every original grant and add exactly these grants, once each:
        | Scope                      | WSID | QName         |
        | RoleScopeWorkspacesOwnedBy | 200  | test.shared   |
        | RoleScopeWorkspacesOwnedBy | 200  | test.subject  |
        | RoleScopeWorkspacesOwnedBy | 200  | test.alias    |
        | RoleScopeWorkspacesOwnedBy | 200  | test.carried  |
        | RoleScopeWorkspacesOwnedBy | 200  | test.existing |
      And the original SubjectKind, canonical Login, Alias, ProfileWSID, GlobalRoles, token kind, and Application are unchanged
      And both issued lifetimes are DefaultPrincipalTokenExpiration

      Examples:
        | subject_kind |
        | User         |
        | Device       |

    Scenario Outline: API-token enrichment returns the original payload
      Given Workspace 100 owns Workspace 200
      And a valid API token for Login "alice" has only the RoleGrant {Scope: RoleScopeWorkspace, WSID: 100, QName: sys.WorkspaceOwner}
      And the grant's Scope field is <scope_encoding>
      And an active Subject in Workspace 100 assigns test.manager to "alice"
      When Client calls q.sys.EnrichPrincipalToken in Workspace 100 with this token
      Then the response is 200 OK with exactly the original decoded PrincipalPayload and an explicit RoleScopeWorkspace

      Examples:
        | scope_encoding |
        | explicit 1     |
        | absent         |
