# Sort the monitor catalog by name, project and status

Pinned GlitchTip v7.0.0 and GoodSentry accepted ascending and descending
name, project and status ordering on the existing scoped monitor collection.
The replay included a duplicate monitor name, a name prefix, two named
projects and unassociated monitors, and the down, unknown and up states.
The shared PostgreSQL collation orders the cursor position. Each text
position carries the reference-compatible monitor ID suffix.

Both services followed the other service's text cursors. The replay
traversed all six sort directions forward and backward. GoodSentry added a
heartbeat through its original endpoint, and returning GlitchTip read the
same new check alongside the existing monitor records. All stages used
one PostgreSQL, public origin and existing organization credentials.

The creation-date orders and the 60-check collection projection remain
covered by the creation-ordered monitor catalog replay.

The previous revision b71d710643a44dc090b57fb2359dd42aa73767b8 rejected the name sort. The corrected candidate
passed both catalog replays and native smoke with local binary SHA-256 7c661de0078254e7de71b1f708804ddf51f7fc3a1feec42bf91e2edff8268d1d.
Standard CI runs the normal Docker build.
