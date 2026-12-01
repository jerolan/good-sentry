# Prepare and confirm backup codes during MFA setup

Pinned GlitchTip v7.0.0 used a single current preview across two sessions of the same owner. A successful GET produced ten codes, replaced the previous preview and preserved the authenticator catalog. POST rejected an incorrect code and left the preview available. Confirming a current code saved all ten as unused and removed the preview. The local PostgreSQL cache kept the preview for five minutes. [Pinned public setup handlers](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/users/api.py#L258)

Baseline GoodSentry `749e328b` authenticated the owner against the same database but returned HTTP 403 when confirming a preview prepared by GlitchTip. The candidate implements the browser-owned setup route through the existing session and account lock. It validates the fixed cache value used by the pinned PostgreSQL setup and commits the enrollment and removal of the preview in one transaction.

The focused replay used the same PostgreSQL container, public URL and SDK DSN. GlitchTip prepared the first owner's preview. GoodSentry confirmed it, read the original set and prepared a second owner's preview across two sessions. GlitchTip then read the original set confirmed by GoodSentry and confirmed the second owner's preview unchanged. The full suite also prepares and confirms a set through the GoodSentry route and checks that a repeated confirmation requires a new preview.

The focused replay passed with candidate sha256:14418c3c77b48bad8fd965823eb123b3e820fbfcb9acb622e645123b658ac26d. Go tests, Go vet and the Python syntax check passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:a3098db9ffabba7557143cca38c4849f0c3cc2135ab383011478b43f2d031500 and kept the same PostgreSQL container, public URL and SDK DSN.

A second focused replay used sha256:0a46c8396964f63b24a74e9e878b91da4cad28ebf2c03dbb084859321a391e2c and completed TOTP in GoodSentry using the same confirmed set. GlitchTip required MFA after the return, accepted an original backup code, showed its consumption and confirmed the other owner’s pending preview.
