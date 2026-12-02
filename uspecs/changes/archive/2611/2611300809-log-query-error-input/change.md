---
change_id: 2611271438-log-query-error-input
type: fix
issue_url: https://untill.atlassian.net/jira/browse/AIR-5355
domains: [prod]
scope: [apps, observability]
---

# Change request: Request input in query error logs

Refs:

- [AIR-5355: voedger: do not see the request URL and query in APIv2](./issue-AIR-5355.md)

## Why

An API v2 request for `untill.untill_users` failed on the field `"sys.ID"`. The log identified the field and the document type, but the operator could not tell which parameters the client had sent. Command errors already include the request body, which helps operators reproduce a failure.

## What

Symptom: A query error log entry identifies the failure but omits the request input that triggered it.

```text
Client submits an API v1 query body or API v2 query parameters
    |
    v
The query processor receives Body() for v1 or RawParams() for v2
    |
    v
Query validation or execution fails
    |
    v
query/impl.go or query2/impl.go writes qp.error  <-- fault: logs only the error
    |
    +-- If sending the v2 error response also fails, its qp.error logs only the delivery error
    |
    v
The operator sees the error without the input for that request
```

Corrected behavior: Every `qp.error` entry includes the error and its request input, including API v2 error-response delivery failures. API v1 compacts valid JSON bodies and preserves malformed input. API v2 logs the incoming parameters as received, including login passwords.

## How

Decisions:

- Format the input at the point where the query processor writes the error log. Keep the original error available to the responder so the request input stays out of client-facing errors
- Share the command processor’s body formatter with API v1 queries. Use the body received from the client for logging so an empty body remains distinguishable from the query parser’s default `{}`
- Pass the incoming API v2 parameter map directly to the logger for processing and delivery errors, including parameter validation failures

Assumptions:

- None

Out of scope:

- Capturing the original HTTP URL, including its query-string order and encoding

References:

- [Command error body formatting](../../../../../pkg/processors/command/provide.go)
- [API v1 query errors and empty-body handling](../../../../../pkg/processors/query/impl.go)
- [API v2 query errors and response delivery](../../../../../pkg/processors/query2/impl.go)
- [Request parameters forwarded by the router](../../../../../pkg/router/utils.go)
- [Login arguments forwarded to the token query](../../../../../pkg/processors/query2/impl_auth_login_handler.go)

## Construction

### Tests

- [x] update: [query/impl_test.go](../../../../../pkg/processors/query/impl_test.go)
  - Send a malformed body through the v1 query service and assert that one error-level `qp.error` entry contains both the parse error and the exact input. Check that the HTTP 400 response contains the original error without the log suffix
  - Fail query execution with a valid, multiline JSON body and verify the compacted body in the same entry. Exercise an empty body and an explicit `{}` on an early failure to distinguish their log output

- [x] update: [it/impl_qpv2_test.go](../../../../../pkg/sys/it/impl_qpv2_test.go)
  - Use the existing query integration fixture to send `limit=bad` alongside a valid `keys` value. Verify both received values and the validation error in one error-level `qp.error` entry, and check that the client receives the original HTTP 400 error

- [x] update: [query2/impl_test.go](../../../../../pkg/processors/query2/impl_test.go)
  - Exercise a single-response path with a responder that returns a delivery error. Verify each of the two error-level `qp.error` entries contains its own error and the same parameters
  - Exercise the public login and registry token-query paths with valid and malformed arguments. Verify that the log preserves the complete `args` value, including whitespace and the supplied password

- [x] update: [command/impl_test.go](../../../../../pkg/processors/command/impl_test.go)
  - Give the existing command execution failure test a multiline JSON body and assert its compact form alongside the error in the same `cp.error` entry

### Processor changes

- [x] update: [processors/utils.go](../../../../../pkg/processors/utils.go) and [command/provide.go](../../../../../pkg/processors/command/provide.go)
  - Move the existing command body formatter into the shared processors package and use it from command error logging

- [x] update: [query/impl.go](../../../../../pkg/processors/query/impl.go)
  - Append the shared formatter’s output at the v1 error log call. Read the original bytes for messages constructed by the processor, preserve the existing `Body()` contract for decoding and use that accessor for other message implementations
  - Pass the original processing error to the response writer

- [x] update: [query2/impl.go](../../../../../pkg/processors/query2/impl.go)
  - Pass `msg.RawParams()` directly to both `qp.error` log calls. The logger renders the map in Go’s native format, for example `params: map[keys:Year limit:bad]`
