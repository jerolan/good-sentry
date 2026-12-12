const form = document.querySelector("#project-alert-webhook-test");
const button = form.querySelector("button");
const status = document.querySelector("#project-alert-webhook-status");

form.addEventListener("submit", async event => {
  event.preventDefault();
  if (button.disabled) return;
  button.disabled = true;
  status.textContent = "Sending test…";

  try {
    const response = await fetch(form.action, {method: "POST", credentials: "same-origin"});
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
    button.disabled = false;
  }
});
