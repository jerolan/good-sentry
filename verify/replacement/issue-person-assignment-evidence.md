# Assign an issue to an existing organization member

GlitchTip v7.0.0 accepts an existing organization member as the issue assignee, by account ID or email. It stores the organization membership on the issue and returns the associated global user ID. Assigning a person clears the previous team assignment. [Pinned assignee resolution](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py) · [Pinned actor schema](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/schema.py)

GoodSentry's shared portal lists joined accounts in the issue's organization and uses the same identities. The mapped installation operator can select a person or explicitly clear the assignment. The scope and target checks are part of the update.

On 2026-11-30 UTC, the [replacement runner](replacement.sh) read a GlitchTip person's assignment and a team's assignment in GoodSentry image `sha256:f504955de4824a745d706a675e25c9b84074eb98aded3fd2c3dc9925b248844d`. The operator changed the assigned person and assigned a person in place of the team. An actual account from another organization was absent from the list and rejected on submission. The existing explicit clear remained available and a scoped read session could not assign anyone.

After the switch back, GlitchTip resolved both assignments to the expected global user IDs and read the original issue states and events. The SDK DSN, public URL, and PostgreSQL container stayed the same with one active writer. The native smoke also passed.
