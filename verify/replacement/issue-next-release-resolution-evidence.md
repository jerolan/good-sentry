# Resolve an issue until the next release

GlitchTip v7.0.0 accepts `resolvedInNextRelease`. It records the most recently created release attached to the issue's project. Selection follows registration order. In the observed fixture, a newer registration with a lower version number was chosen. An issue with no release and no existing resolution reference is resolved without a reference. [Pinned issue update](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py)

GoodSentry exposes this as **Resolve until the next release**. An anchored resolution survives occurrences in the same release or without a release, and a different release reopens the issue. Without an anchor, a new occurrence reopens the normally resolved issue. The status change preserves the original issue, its assigned team and events. GoodSentry uses release ID to break ties if the registration timestamps are equal. The pinned query orders by timestamp alone.

On 2026-11-30 UTC, the [replacement runner](replacement.sh) compared GlitchTip and GoodSentry image `sha256:cdf90f0cb4bdeb1113c53f17934a894442813d8ca3e7a67628742d990ab70f3f`. GoodSentry selected the newly registered release despite its lower version label. It also resolved an issue with an empty catalog. The scoped browser account could not make a change.

GlitchTip read both GoodSentry resolutions on the original issues with the same assigned team and event IDs. A different SDK release reopened each issue. The switch used one PostgreSQL container, the same public URL and DSN, and one active service writer.

The native smoke covered both empty and populated catalogs and read the saved resolution after restart. This change uses the existing native schema.
