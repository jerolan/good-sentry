{
  const setup = document.getElementById("security-key-setup");
  const start = setup.querySelector("[data-key-setup-start]");
  const nameStep = setup.querySelector("[data-key-setup-name]");
  const form = nameStep.querySelector("form");
  const nameField = form.elements["security-key-name"];
  const register = form.querySelector("button[type=submit]");
  const refresh = setup.querySelector("[data-key-setup-refresh]");
  const status = setup.querySelector("[data-key-setup-status]");
  const endpoint = "/_allauth/browser/v1/account/authenticators/webauthn";
  const request = {cache: "no-store", credentials: "same-origin"};
  let credential;

  function fromBase64URL(text) {
    return Uint8Array.from(atob(text.replaceAll("-", "+").replaceAll("_", "/")), value => value.charCodeAt(0));
  }

  function toBase64URL(buffer) {
    let text = "";
    for (const value of new Uint8Array(buffer)) text += String.fromCharCode(value);
    return btoa(text).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
  }

  function creationOptions(options) {
    if (typeof PublicKeyCredential.parseCreationOptionsFromJSON === "function") {
      return PublicKeyCredential.parseCreationOptionsFromJSON(options);
    }
    return {
      ...options,
      challenge: fromBase64URL(options.challenge),
      user: {...options.user, id: fromBase64URL(options.user.id)},
      excludeCredentials: (options.excludeCredentials ?? []).map(key => ({...key, id: fromBase64URL(key.id)})),
    };
  }

  function registrationData(key) {
    if (typeof key.toJSON === "function") return key.toJSON();
    return {
      id: key.id,
      rawId: toBase64URL(key.rawId),
      type: key.type,
      authenticatorAttachment: key.authenticatorAttachment,
      response: {
        clientDataJSON: toBase64URL(key.response.clientDataJSON),
        attestationObject: toBase64URL(key.response.attestationObject),
        transports: key.response.getTransports?.() ?? [],
      },
      clientExtensionResults: key.getClientExtensionResults(),
    };
  }

  if (!window.PublicKeyCredential || typeof navigator.credentials?.create !== "function") {
    status.textContent = "This browser cannot add a security key for this site.";
  } else {
    start.hidden = false;
    start.addEventListener("click", async () => {
      start.disabled = true;
      status.textContent = "";
      try {
        const response = await fetch(endpoint, request);
        if (!response.ok) throw new Error("Could not start key setup");
        const {data} = await response.json();
        credential = await navigator.credentials.create({publicKey: creationOptions(data.creation_options.publicKey)});
        if (!credential) throw new Error("The browser returned no security key");
        nameStep.hidden = false;
        start.hidden = true;
        nameField.focus();
      } catch {
        start.disabled = false;
        status.textContent = "Could not start security key setup. Try again.";
        start.focus();
      }
    });

    form.addEventListener("submit", async event => {
      event.preventDefault();
      const name = nameField.value.trim();
      if (!name) {
        status.textContent = "Enter a name for the key.";
        nameField.focus();
        return;
      }
      if (!credential || register.disabled) return;
      register.disabled = true;
      status.textContent = "";
      let response;
      try {
        response = await fetch(endpoint, {
          ...request,
          method: "POST",
          headers: {"Content-Type": "application/json"},
          body: JSON.stringify({name, credential: registrationData(credential)}),
        });
      } catch {
        // The server may have saved the key before the connection closed.
      }
      credential = undefined;
      if (response?.ok) {
        location.reload();
        return;
      }
      nameStep.hidden = true;
      if (!response || response.status >= 500) {
        status.textContent = "Could not confirm whether the security key was saved. Refresh the list before trying again.";
        refresh.hidden = false;
        refresh.focus();
        return;
      }
      register.disabled = false;
      start.disabled = false;
      start.hidden = false;
      status.textContent = "Could not save the security key. Start setup again.";
      start.focus();
    });
  }
}
