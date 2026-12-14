import { Call } from "/wails/runtime.js";

const CONFIRM_WINDOW_MS = 4000;
const BANNER_MS = 4000;

export const el = (id) => document.getElementById(id);

export const call = (service, method, ...args) => Call.ByName(`main.${service}.${method}`, ...args);

// confirmClick makes a button need two clicks within CONFIRM_WINDOW_MS. The first
// click shows confirmLabel; the second runs action.
export function confirmClick(button, confirmLabel, action) {
  let timer = null;
  let label = "";

  const restore = () => {
    clearTimeout(timer);
    timer = null;
    button.textContent = label;
    button.classList.remove("confirming");
  };

  button.addEventListener("click", () => {
    if (timer !== null) {
      restore();
      action();
      return;
    }
    label = button.textContent;
    button.textContent = confirmLabel;
    button.classList.add("confirming");
    timer = setTimeout(restore, CONFIRM_WINDOW_MS);
  });
}

let bannerTimer = null;

// showBanner shows a message strip. kind is info, warning or error; info hides itself.
export function showBanner(text, kind = "info") {
  const banner = el("banner");
  banner.textContent = text;
  banner.className = `banner ${kind}`;
  banner.hidden = false;
  clearTimeout(bannerTimer);
  bannerTimer = null;
  if (kind === "info") {
    bannerTimer = setTimeout(() => {
      banner.hidden = true;
    }, BANNER_MS);
  }
}
