# Deliver the confirmation for password signup

Pinned GlitchTip v7.0.0 opened an authenticated session while the new primary email remained unverified. Its disposable console transport received one message to the new address. The preview identified the existing account. Redeeming the link verified that address, and the original password still opened the same account. [Pinned email policy](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/glitchtip/settings.py#L1465)

Baseline GoodSentry 81b9066a created the account and session but sent no message when the local SMTP receiver was configured. The candidate uses the primary address ID from the signup write to sign its confirmation. It releases the password worker after the account and session are ready, then uses the existing configured SMTP transport. A relay rejection leaves the signed-in account and unverified primary address available for fresh sign-in and profile resend.

The focused local replay used a disposable SMTP receiver. GoodSentry signed in the original GlitchTip account and redeemed the link from GlitchTip's message. It then delivered one confirmation for a new GoodSentry account. After switching back over one PostgreSQL and public URL, GlitchTip signed in that account, previewed and redeemed GoodSentry's link, and confirmed the same primary address. Both systems also reopened the same account whose message the local relay rejected. Its address remained unverified.

The SMTP replay passed with candidate sha256:0b50a5d692b89822025ed1ca6222619152a10d512d9641e31d0a0a9aa9cae8ed. Go tests, Go vet and independent source review passed.

The no-relay regression passed with candidate sha256:84c39948a91e3352ba9a0ba410ff174bcd9ac786ecbaf1691c8aef2d6a1dcfcc, including the default closed mode. Native public functional smoke passed. The full replay passed with candidate sha256:c3cf423256051d70f12a765cec97378dbbeea88f0a468947908886ae91b92a89 and confirmed delivery through the local SMTP fixture and link inspection over one unchanged PostgreSQL container, public URL and SDK DSN.
