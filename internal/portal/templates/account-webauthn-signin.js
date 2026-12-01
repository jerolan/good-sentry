{
  const useKey = document.getElementById("use-security-key");
  const error = document.getElementById("security-key-error");
  const endpoint = "/_allauth/browser/v1/auth/webauthn/authenticate";
  const baseOptions = {cache: "no-store", credentials: "same-origin"};

  function fromBase64URL(text) {
    return Uint8Array.from(atob(text.replaceAll("-", "+").replaceAll("_", "/")), value => value.charCodeAt(0));
  }

  function toBase64URL(buffer) {
    let text = "";
    for (const value of new Uint8Array(buffer)) text += String.fromCharCode(value);
    return btoa(text).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
  }

  function requestOptions(data) {
    if (typeof PublicKeyCredential.parseRequestOptionsFromJSON === "function") {
      return PublicKeyCredential.parseRequestOptionsFromJSON(data);
    }
    return {
      ...data,
      challenge: fromBase64URL(data.challenge),
      allowCredentials: data.allowCredentials.map(item => ({...item, id: fromBase64URL(item.id)})),
    };
  }

  function assertionData(credential) {
    if (typeof credential.toJSON === "function") return credential.toJSON();
    const result = credential.response;
    return {
      id: credential.id,
      rawId: toBase64URL(credential.rawId),
      type: credential.type,
      response: {
        clientDataJSON: toBase64URL(result.clientDataJSON),
        authenticatorData: toBase64URL(result.authenticatorData),
        signature: toBase64URL(result.signature),
        userHandle: result.userHandle === null ? null : toBase64URL(result.userHandle),
      },
      clientExtensionResults: credential.getClientExtensionResults(),
    };
  }

  if (!window.PublicKeyCredential || !navigator.credentials) {
    error.textContent = "This browser cannot use a security key for this site.";
  } else {
    useKey.hidden = false;
    useKey.addEventListener("click", async () => {
      useKey.disabled = true;
      error.textContent = "";
      try {
        const options = await fetch(endpoint, baseOptions);
        if (!options.ok) throw new Error("Security key request failed");
        const {data} = await options.json();
        const credential = await navigator.credentials.get({publicKey: requestOptions(data.request_options.publicKey)});
        if (credential === null) throw new Error("Security key request cancelled");
        const response = await fetch(endpoint, {
          ...baseOptions,
          method: "POST",
          headers: {"Content-Type": "application/json"},
          body: JSON.stringify({credential: assertionData(credential)}),
        });
        if (!response.ok) throw new Error("Security key verification failed");
        location.assign(response.headers.get("Location") || "/");
        return;
      } catch (failure) {
        error.textContent = failure.name === "NotAllowedError"
          ? "The browser did not complete security key verification. Try again."
          : "Could not verify your security key. Try again or return to sign in.";
      }
      useKey.disabled = false;
      useKey.focus();
    });
  }
}
