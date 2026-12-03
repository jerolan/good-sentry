# Find an organization issue by opt-in short ID

Pinned GlitchTip v7.0.0 selected the issue only after matching its project slug and short number in the authorized organization. Two projects had the same short number. A scoped short-ID hit bypassed conflicting project and environment filters and returned the regular summary and direct-hit header. The disabled option and a miss fell back to normal search and filters. The reference also retained event UUID lookup with the option present. [Pinned organization list](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L450)

GoodSentry baseline a326491b3f74e4d92e2212a1738d37b5fb5db603 returned 422 for the known short ID with the option enabled. Focused candidate sha256:9d5ababe912c167c06902d6ef4e05e74f3adb937f0d27d56bc72154b8e7a5cf3 returned the same prior issue summaries, aliases, and access controls. Both services located an issue created by a new ordinary SDK capture on one unchanged PostgreSQL container, public URL and existing SDK DSNs.

The tracked replay verifies multiple projects, ID normalization, hits despite conflicting filters, disabled fallback and the unrelated organization control.
