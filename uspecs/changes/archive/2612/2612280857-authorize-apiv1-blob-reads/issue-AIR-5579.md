# authorize BLOB reads via APIv1

- URL: https://untill.atlassian.net/jira/browse/AIR-5579
- ID: AIR-5579
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Linked issues: [AIR-1640](https://untill.atlassian.net/browse/AIR-1640) (parent)

## Why

The APIv1 BLOB read endpoint `GET|POST /blob/{owner}/{app}/{wsid}/{blobID|suuid}` returns persistent and temporary BLOBs without a token. Anyone who knows a workspace ID and a BLOB ID can download the BLOB. Persistent BLOB IDs are record IDs, so they are easy to guess.

The fault came in with #3563 (commit e499990b, "APIv2: handle /blobs"). That change added `if !isAPIv2 { return nil }` to `downloadBLOBHelper` in `pkg/processors/blobber/impl_read.go`. Since then, APIv1 reads skip `q.sys.DownloadBLOBAuthnz`, and nothing else checks the token on this path. The design (https://internals.voedger.io/server/apiv2/read-blob) says the opposite: "downloadBLOBHelper: for APIv1: verifies token by executing q.sys.DownloadBLOBAuthnz". CI did not catch it because no test reads a BLOB via APIv1.

Reproduced on main (fe6dc17b) with an integration test:

- APIv1, persistent BLOB, no token: 200 and the BLOB content
- APIv1, temporary BLOB, no token: 200 and the BLOB content
- APIv2, temporary BLOB, no token: 403 (correct)

## What

- Execute `q.sys.DownloadBLOBAuthnz` for APIv1 BLOB reads, persistent and temporary
- Keep `q.sys.DownloadBLOBAuthnz` for APIv2 temporary BLOB reads. It is the only access check for them
- Make code and design agree for APIv2 persistent reads. Today they need read access on the owner field and execute on `q.sys.DownloadBLOBAuthnz` (`WorkspaceOwnerFuncTag`, `WorkspaceOwner` only). The design describes only the owner field check. Either skip the helper for this case, or describe both checks in the design
- Check authorization before `queryBLOBState`. Today a request without a token gets 404 for an unknown SUUID and 403 for an existing one
- Add integration tests that expect 403 without a token:
- APIv1 read of a persistent BLOB
- APIv1 read of a temporary BLOB
- APIv2 read of a temporary BLOB
- Fix the "403 forbidden on read without token" case in `TestBlobberErrors`. It passes the BLOB ID where the owner record ID goes
- Update the voedger-internals docs:
- read-blob: say which reads `downloadBLOBHelper` covers
- read-tblob: describe the access check, add the cookie token option and the `Content-Length` response header
