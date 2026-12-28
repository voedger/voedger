---
change_id: 2612280722-authorize-apiv1-blob-reads
type: fix
issue_url: https://untill.atlassian.net/jira/browse/AIR-5579
domains: [prod]
scope: [auth]
breaking: true
---

# Change request: Token check for APIv1 BLOB reads

Refs:

- [AIR-5579: authorize BLOB reads via APIv1](./issue-AIR-5579.md)

## Why

The APIv1 BLOB read endpoint returns persistent and temporary BLOBs to a client that sends no token, so anyone who knows a workspace ID and a BLOB ID can download the BLOB. Persistent BLOB IDs are record IDs and are easy to guess, which makes this an access control hole in the auth context.

## What

Symptom: an APIv1 BLOB read request without a token gets `200 OK` and the content of a persistent or temporary BLOB, instead of `403 Forbidden`.

```text
client: GET|POST /blob/{owner}/{app}/{wsid}/{blobID|suuid}, no token
      |
      v
router: blobHTTPRequestHandler_Read      validates app and WSID only, no token check
      |
      v
blobber: HandleRead                      isAPIv2 = false
      |
      v
read pipeline: getBLOBIDFromOwner        skipped for APIv1
      |
      v
read pipeline: getBLOBKeyRead
      |
      v
read pipeline: queryBLOBState            reads the BLOB state, no token check
      |
      v
read pipeline: downloadBLOBHelper        <-- fault: `if !isAPIv2 { return nil }`
      |                                      skips q.sys.DownloadBLOBAuthnz
      v
read pipeline: initResponse, readBLOB
      |
      v
200 OK and the BLOB content              (symptom)
```

Corrected behavior: the blobber checks the token with `q.sys.DownloadBLOBAuthnz` for every BLOB read, APIv1 and APIv2, before it reads the BLOB state, so a request without a valid token gets `403 Forbidden` whether the BLOB exists or not.

## How

Decisions:

- Keep one authorization stage in the blobber read pipeline for all read kinds: APIv1 persistent, APIv1 temporary, APIv2 persistent and APIv2 temporary. Do not move the check to the router, because the SQL BLOB functions call the blobber read handler directly
- Send `q.sys.DownloadBLOBAuthnz` to the APIv2 query processor for every read, APIv1 reads included. The old ACL fallback of the APIv1 query processor gives no more access to this query: in air, `sys.WorkspaceOwner`, `air.BOReader` and `air.ResellerSupport` have the grant in VSQL, and a request without a token in a demo location gets `air.BOReader`
- Keep both checks for APIv2 persistent reads: read access on the owner field and execute on `q.sys.DownloadBLOBAuthnz`. Describe both checks in the read-blob design. If the helper call is removed, a security fix widens access, and SQL BLOB reads with `blobinfo()` and `blobtext()` lose a check that they depend on
- Test the APIv1 endpoint with raw HTTP requests in the VIT integration tests, as the APIv1-to-APIv2 compatibility test does. Do not add APIv1 read helpers to VIT
- Change the read-blob and read-tblob design documents in a separate pull request to the voedger-internals repository

Assumptions:

- Air roles without the grant on `q.sys.DownloadBLOBAuthnz`, such as `air.UntillPaymentsUser`, do not download BLOBs via APIv1. Air reads their BLOBs on the server with the system token, as the daily report queries do

Out of scope:

- Authorization of BLOB writes

References (internal):

- [BLOB read pipeline wiring](../../../../../pkg/processors/blobber/impl.go)
- [old ACL rules that allow `q.sys.DownloadBLOBAuthnz`](../../../../../pkg/processors/oldacl/acl.go)
- [SQL BLOB functions that read through the blobber read handler](../../../../../pkg/sys/sqlquery/impl_blobfuncs.go)
- [SQL BLOB read decision that relies on `q.sys.DownloadBLOBAuthnz`](../../../../../uspecs/changes/archive/2603/2603071640-vsql-read-blobs/decs.md)
- [router note that the BLOB processor returns 403 without a token](../../../../../pkg/router/impl_validation.go)
- [raw APIv1 requests in the BLOB integration tests](../../../../../pkg/sys/it/impl_blob_test.go)

References (external):

- [read-blob design](https://internals.voedger.io/server/apiv2/read-blob)
- [read-tblob design](https://internals.voedger.io/server/apiv2/read-tblob)
- [air grants of `sys.DownloadBLOBAuthnz` to `air.BOReader` and `air.ResellerSupport`](https://github.com/untillpro/airs-bp3/blob/main/packages/air/restaurant.vsql)
- [air demo location that gives `air.BOReader` to requests without a token](https://github.com/untillpro/airs-bp3/blob/main/packages/air/demo/impl.go)

## Construction

### Tests

- [x] update: [it/impl_blob_test.go](../../../../../pkg/sys/it/impl_blob_test.go)
  - fix: `TestBlobberErrors` "403 forbidden on read without token": put the uploaded BLOB into an `app1pkg.DocWithBLOB` record with `c.sys.CUD`, then read the BLOB by the record ID, not by the BLOB ID
  - add: `TestBLOBReadAuthorization`
    - Upload one persistent BLOB with `vit.UploadBLOB` and one temporary BLOB with `vit.UploadTempBLOB`. APIv1 reads use the same storage keys, so no APIv1 upload is necessary
    - Send APIv1 reads as raw requests to `blob/test1/app1/{wsid}/{blobID|suuid}` with an `httpu` client, and APIv2 reads with `vit.IFederation`, so that each subtest asserts with its own `require`
    - Subtest: an APIv1 read of a persistent BLOB with the owner token returns 200 and the BLOB content
    - Subtest: an APIv1 read of a persistent BLOB without a token returns 403
    - Subtest: an APIv1 read of a persistent BLOB with the token of a user who does not own the workspace returns 403
    - Subtest: an APIv1 read of a temporary BLOB with the owner token returns 200 and the BLOB content
    - Subtest: an APIv1 read of a temporary BLOB without a token returns 403
    - Subtest: an APIv2 read of a temporary BLOB without a token returns 403
    - Subtest: APIv1 and APIv2 reads of an unknown SUUID without a token return 403, not 404

- [x] update: [blobber/impl_read_test.go](../../../../../pkg/processors/blobber/impl_read_test.go)
  - update: `TestBLOBReadLogging` "success" and "error": give the APIv1 read message a request sender that answers `q.sys.DownloadBLOBAuthnz` with an empty successful response

### Implementation

- [x] update: [blobber/consts.go](../../../../../pkg/processors/blobber/consts.go)
  - rename: `downloadPersistentBLOBFuncQName` to `downloadBLOBAuthnzFuncQName`, because all read kinds use it

- [x] update: [blobber/impl_read.go](../../../../../pkg/processors/blobber/impl_read.go)
  - update: `downloadBLOBHelper`: remove the early return for APIv1 reads, so that every read sends the existing APIv2 request

- [x] update: [blobber/impl.go](../../../../../pkg/processors/blobber/impl.go)
  - move: the `downloadBLOBHelper` operator before the `queryBLOBState` operator

### Documentation

- [x] update: [apiv2/read-blob.md](https://github.com/voedger/voedger-internals/blob/main/docs/server/apiv2/read-blob.md) in the voedger-internals repository
  - update: Components: put `downloadBLOBHelper` before `queryBLOBState`
  - update: `downloadBLOBHelper`: say that it runs for APIv1 persistent and temporary reads, APIv2 persistent and temporary reads, and SQL BLOB functions, and that it sends `q.sys.DownloadBLOBAuthnz` to the APIv2 query processor
  - add: an APIv2 persistent read needs read access on the owner field and execute on `q.sys.DownloadBLOBAuthnz`
  - add: the access check runs before the BLOB state query, so a request without a valid token gets 403 also for a BLOB that does not exist

- [x] update: [apiv2/read-tblob.md](https://github.com/voedger/voedger-internals/blob/main/docs/server/apiv2/read-tblob.md) in the voedger-internals repository
  - update: rename "Headers" to "Headers / Cookies" and add the cookie token option, as in read-blob
  - add: the `Content-Length` response header
  - add: Technical design: the blobber executes `q.sys.DownloadBLOBAuthnz` before it reads the BLOB state; a request without a valid token gets 403, also for an unknown SUUID
