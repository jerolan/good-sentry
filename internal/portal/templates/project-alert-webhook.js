const form = document.querySelector("#project-alert-webhook-test");
const button = form.querySelector("button");
const picker = form.querySelector("select");
const status = document.querySelector("#project-alert-webhook-status");

picker?.addEventListener("change", () => { status.textContent = ""; });

form.addEventListener("submit", async event => {
  event.preventDefault();
  if (button.disabled) return;
  const destination = new URL(form.action);
  if (picker) {
    if (!picker.value) return;
    destination.searchParams.set("recipient_id", picker.value);
    picker.disabled = true;
  }
  button.disabled = true;
  status.textContent = "Sending test…";

  try {
    const response = await fetch(destination, {method: "POST", credentials: "same-origin"});
    if (!response.ok) throw new Error("Webhook test request failed");
    const [result] = await response.json();
    if (result?.status === "sent") {
      status.textContent = "Test notification sent successfully.";
    } else if (result?.status === "error") {
      status.textContent = "Test failed. The webhook test request could not be sent.";
    } else {
      status.textContent = "No test was sent. Review the saved recipient.";
    }
  } catch {
    status.textContent = "Failed to send test notification.";
  } finally {
    if (picker) picker.disabled = false;
    button.disabled = false;
  }
});

// Keep the form inert until the submit handler can target one recipient.
button.disabled = false;
