# voedger: do not see the request URL and query in APIv2

- URL: https://untill.atlassian.net/jira/browse/AIR-5355
- ID: AIR-5355
- State: In Progress⚒️
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov

## Why

have a problem, [link to logs](https://untillmon.grafana.net/a/grafana-lokiexplore-app/explore/app/airs-bp/logs?from=2026-11-25T09%3A10%3A52.465Z&to=2026-11-25T09%3A10%3A53.465Z&var-ds=fejlmj7udkv7ka&var-filters=app%7C%3D%7Cairs-bp&var-filters=cluster%7C%3D%7Cair-dev&patterns=%5B%5D&var-lineFormat=&var-jsonFields=&var-patterns=&var-lineFilterV2=&var-lineFilters=caseInsensitive%2C0%7C__gfp__%3D%7C11231311-51622&displayedFields=%5B%22time%22%2C%22vapp%22%2C%22wsid%22%2C%22reqid%22%2C%22stage%22%2C%22extension%22%2C%22msg%22%2C%22woffset%22%2C%22poffset%22%2C%22op%22%2C%22rectype%22%2C%22recid%22%5D&visualizationType=%22table%22&timezone=utc&var-all-fields=&userDisplayedFields=false&prettifyLogMessage=false&sortOrder=%22Descending%22&wrapLogMessage=false&urlColumns=%5B%5D&panelState=%7B%22logs%22%3A%7B%22displayedFields%22%3A%5B%22time%22%2C%22vapp%22%2C%22wsid%22%2C%22reqid%22%2C%22stage%22%2C%22extension%22%2C%22msg%22%2C%22woffset%22%2C%22poffset%22%2C%22op%22%2C%22rectype%22%2C%22recid%22%5D%2C%22id%22%3A%221795597852965481488_87b5688b%22%2C%22sortOrder%22%3A%22Descending%22%7D%7D&var-levels=detected_level%7C%3D%7Cerror&var-fields=extension%7C%3D%7C__CV%CE%A9__%7B%22value%22%3A%22untill.untill_users%22__gfc__%22parser%22%3A%22mixed%22%7D%2Cuntill.untill_users&var-fields=msg%7C%3D%7C__CV%CE%A9__%7B%22value%22%3A%22not+found%3A+field+%C2%AB%5C%22sys.ID%5C%22%C2%BB+in+CDoc+%C2%ABuntill.untill_users%C2%BB%22__gfc__%22parser%22%3A%22mixed%22%7D%2Cnot+found%3A+field+%C2%AB%22sys.ID%22%C2%BB+in+CDoc+%C2%ABuntill.untill_users%C2%BB): `msg="not found: field «\"sys.ID\"» in CDoc «untill.untill_users»"`

Have no idea what is the request

When a query fails, `qp.error` records the error but omits the input that triggered it. This makes failures such as invalid arguments or filters difficult to reproduce from the log. The command processor already includes the request body in `cp.error`

## What

* For API v1 queries, append `, body: <request body>` to each `qp.error` message. Match `cp.error` formatting by compacting valid JSON and preserving malformed input as received
* For API v2 queries, include the incoming query parameters in `qp.error`, since the processor receives parameters in place of an HTTP body. Redact the password from login parameters
* Include the input when validation or execution fails, and in the API v2 error log emitted when sending an error response fails
* Add tests that assert the error and request input appear in the same log entry, including a malformed API v1 body and an API v2 query with parameters
