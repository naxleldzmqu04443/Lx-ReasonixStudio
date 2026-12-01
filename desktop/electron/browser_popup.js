"use strict";

const bridge = window.reasonixPopup;
const address = document.getElementById("address");
const error = document.getElementById("error");
const errorText = document.getElementById("error-text");
const continueCertificate = document.getElementById("continue-certificate");

const normalize = (raw) => {
  const value = String(raw || "").trim();
  if (!value) return "about:blank";
  if (/^[a-z][a-z\d+.-]*:/i.test(value)) return value;
  if (/^(localhost|127\.0\.0\.1|\[::1\]|\d{1,3}(\.\d{1,3}){3})(:\d+)?(\/|$)/i.test(value)) return `http://${value}`;
  return `https://${value}`;
};

const fail = (reason) => {
  errorText.textContent = reason instanceof Error ? reason.message : String(reason);
  continueCertificate.hidden = true;
  error.dataset.show = "";
};

const update = (tabs) => {
  const tab = tabs.find((item) => item.target === bridge.target);
  if (!tab) return;
  const label = `(${tab.number || 1}) ${tab.title || tab.url || "新标签页"}`;
  document.title = label;
  if (document.activeElement !== address) address.value = tab.url || "about:blank";
  if (tab.certificateError) {
    address.value = tab.certificateError.url;
    errorText.textContent = `${tab.certificateError.code}: ${tab.certificateError.url}`;
    continueCertificate.hidden = false;
    error.dataset.show = "";
  } else if (!continueCertificate.hidden) {
    continueCertificate.hidden = true;
    error.removeAttribute("data-show");
  }
};

const run = (action) => void action().catch(fail);
document.getElementById("back").addEventListener("click", () => run(bridge.back));
document.getElementById("forward").addEventListener("click", () => run(bridge.forward));
document.getElementById("reload").addEventListener("click", () => run(bridge.reload));
document.getElementById("reset-viewport").addEventListener("click", () => run(bridge.resetViewport));
document.getElementById("devtools").addEventListener("click", () => run(bridge.devtools));
continueCertificate.addEventListener("click", () => run(bridge.trustCertificate));
document.getElementById("address-form").addEventListener("submit", (event) => {
  event.preventDefault();
  run(() => bridge.navigate(normalize(address.value)));
});

bridge.list().then(update).catch(fail);
bridge.onState(update);
bridge.onTheme((theme) => {
  const root = document.documentElement;
  root.dataset.theme = theme?.scheme === "light" ? "light" : "dark";
  const variables = { background: "--bg", raised: "--raised", text: "--text", muted: "--muted", border: "--border", accent: "--accent" };
  for (const [key, variable] of Object.entries(variables)) {
    const value = String(theme?.[key] || "").trim();
    if (value) root.style.setProperty(variable, value);
  }
});
