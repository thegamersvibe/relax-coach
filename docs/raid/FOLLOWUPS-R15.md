# R15 follow-ups

## Deferred: associate a night added after raw upload starts

Group every known night ID before the first raw start. A night added mid-upload
can be published independently, but is not associated with that existing raw
upload in this PR.

This is deferred because the site's raw manifest is immutable on resume, and
`POST /api/raid-logs/upload/finish` accepts only `{rawHash}`. The client cannot
append a night ID through either existing control without changing the site
contract. Abandoning and re-uploading verified parts is not an acceptable
association workaround.

A site-supported, authenticated, idempotent association-update control (or an
explicitly extended finish contract) could accept `{rawHash, nightIds}` for the
current authorized upload. It must validate night ownership/admission, add IDs
without replacing existing associations, preserve the immutable byte/part
manifest and verification state, and apply the site's night-readiness rules.
After that contract is implemented and deployed, wire the desktop's latest
same-raw night set to it and test a held mid-upload addition, retry, and reopen
with no repeated PUT/confirm or lost prior association.
