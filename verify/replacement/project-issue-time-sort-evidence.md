# Sort active project issues by first or latest occurrence over REST

Pinned GlitchTip v7.0.0 returned each of four explicit first-seen and last-seen orders with forward and backward cursors. A new occurrence changed the latest order and preserved the first order and the status filter. [Pinned ordering](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L221)

GoodSentry baseline a37177fc85a7e1c0e101206c4729e92b53fae417 returned 422 to the authorized first-occurrence sort. Focused candidate sha256:44d9b64f1f30332b31cbe0d2399e88d06a6f1d41fbe4b5a4eab65bff3790049a matched all four orders and continued the pinned links. A new capture on the original SDK DSN changed the latest-occurrence order and preserved the first-occurrence order and IDs. Returning GlitchTip followed the candidate links and read the same old and new captures on one unchanged PostgreSQL container and public URL.

The candidate validates the four sort names and uses the selected timestamp for paging and cursor positions. The evidence covers distinct occurrence times. Other sort fields and tied-timestamp cursor interchange remain separate.
