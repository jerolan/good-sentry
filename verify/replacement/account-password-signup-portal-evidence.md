# Register with email and password from the browser

Chromium observed the pinned GlitchTip v7.0.0 open and closed modes. The open sign-in page linked to a form with email, password and confirmation. Mismatched passwords prevented signup. Corrected keyboard submission normalized the email, created a session and opened the first-organization form. A signed-in account left the registration page. In closed mode the sign-in link was absent and the direct page explained registration was unavailable. [Pinned browser signup](https://gitlab.com/glitchtip/glitchtip-frontend/-/tree/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/register)

Baseline GoodSentry a58c714a returned HTTP 401 at the direct registration route. The candidate uses the existing registration setting, validation, atomic user and address write, browser session and optional confirmation delivery. It checks the password confirmation before creating data. The form keeps the entered email, clears the password fields and associates errors with the inputs.

The focused replay alternated one PostgreSQL container and public URL. Chromium confirmed the closed state and direct POST refusal. After enabling registration locally, GoodSentry signed in the existing GlitchTip account, validated the new signup and opened its first-organization form. Chromium created the organization. GlitchTip then signed in the GoodSentry-created account with the original password and displayed the same workspace and owner membership.

Go tests, Go vet and independent source review passed.

The final Chromium replay passed with candidate sha256:b5ea2706a5be42394bbe1b32324b367532b87fa7cf3196e01fc21182d2a9898f. It verified the confirmation and password field descriptions and focus after errors. The SMTP replacement regression passed with candidate sha256:eff531fb6eb4a23e92f930594b6b0d8a270aa67a1a7bdcaa9ce1a884bab6e7c4. Native public functional smoke passed. The full replay passed with candidate sha256:792c33f495dfb2cf3a203c6b28ab2650d97ab97a5def6c6ba4aefa579d79b26e over one PostgreSQL container, public URL and SDK DSN.
