# Rename an existing security key over REST

Pinned GlitchTip v7.0.0 trimmed a submitted label and returned the same key ID, creation time and last-use metadata. Repeating the name succeeded. The reference rejected missing and unknown IDs, missing and blank names, and labels over 100 characters. The original device authenticated the same owner after the change. [Pinned public schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry 40b327d read the label already set by GlitchTip and returned HTTP 403 when the owner tried to rename it. The candidate updates the name on the selected owner's WebAuthn row under the shared account lock. It returns the same public metadata as the authenticator catalog.

Chromium opened two independent sessions with the original key. The owner supplied a padded label, repeated it and tried the measured invalid inputs. Both sessions, the timestamps, the original backup codes and the key ID remained intact. A fresh login accepted the same device. GlitchTip read the new label on the same PostgreSQL and URL and accepted that key for the same owner.

The focused replay passed with candidate sha256:abf34349e93993cc0ca9a3a09940bf048c5ff961bec5dc4ebc2ff28d38095ff7. Go tests, Go vet and independent source review passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:bc0c93589db4eaf0db3f3fd5e19f78644b81c838ce1d2bbd32a47bd127718aaf and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
