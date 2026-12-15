import { ConfigEditor } from "/bindings/github.com/GustavoCaso/meeseeks/gui/index.js";
import { el, confirmClick, showBanner } from "/dom.js";
import { formToProgram, programToForm, errorText } from "/lib.js";

let doc = null;
let deps = null;
let listenersAttached = false;

// initSettings stores the app callbacks and attaches the configuration view listeners.
export function initSettings(d) {
  deps = d;
  if (listenersAttached) return;
  listenersAttached = true;

  el("config-save").addEventListener("click", saveConfig);
  el("config-revert").addEventListener("click", () => showConfig());
}

async function load() {
  try {
    doc = await ConfigEditor.Load();
    return doc;
  } catch (error) {
    showBanner(errorText(error), "error");
    return null;
  }
}

function savedBanner(result, text) {
  if (result.warning) showBanner(result.warning, "warning");
  else showBanner(text);
}

function renderConfig() {
  el("config-path").textContent = doc.exists ? doc.path : `${doc.path} (will be created on save)`;

  const text = el("config-text");
  text.value = doc.raw;
  text.placeholder = "programs:\n  - name: web\n    command: python\n";

  const message = el("config-message");
  if (doc.error) {
    message.textContent = `The file on disk is invalid: ${doc.error}`;
    message.className = "message warning";
    message.hidden = false;
  } else {
    message.hidden = true;
  }
}

async function saveConfig() {
  const message = el("config-message");
  try {
    const result = await ConfigEditor.SaveRaw(el("config-text").value, doc.revision);
    doc = result.document;
    renderConfig();
    savedBanner(result, "Saved and applied.");
  } catch (error) {
    message.textContent = errorText(error);
    message.className = "message";
    message.hidden = false;
  }
}

// showConfig loads config.yaml into the YAML editor.
export async function showConfig() {
  if (!(await load())) return;
  renderConfig();
}

function showFormError(form, text) {
  const box = form.querySelector(".form-error");
  box.textContent = text;
  box.hidden = text === "";
}

function collect(form, original) {
  const values = {};
  for (const control of form.elements) {
    if (!control.name) continue;
    values[control.name] = control.type === "checkbox" ? control.checked : control.value;
  }
  return formToProgram(values, original);
}

function mountForm(host, { program, isNew }) {
  const template = el("program-form-template");
  const form = template.content.firstElementChild.cloneNode(true);

  const values = programToForm(program);
  for (const control of form.elements) {
    if (!control.name) continue;
    if (control.type === "checkbox") control.checked = values[control.name] === true;
    else control.value = values[control.name] ?? "";
  }

  const deleteButton = form.querySelector("[data-action=delete]");
  const revertButton = form.querySelector("[data-action=revert]");
  if (isNew) {
    deleteButton.hidden = true;
    revertButton.textContent = "Reset";
  }

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const collected = collect(form, program);
    if (collected.name === "" || collected.command === "") {
      showFormError(form, "Name and command are required.");
      return;
    }
    try {
      const result = await ConfigEditor.SaveProgram(isNew ? "" : program.name, collected, doc.revision);
      doc = result.document;
      savedBanner(result, "Saved and applied.");
      deps.navigate({ kind: "program", name: collected.name, tab: isNew ? "overview" : "settings" });
    } catch (error) {
      showFormError(form, errorText(error));
    }
  });

  confirmClick(deleteButton, "Confirm delete", async () => {
    try {
      const result = await ConfigEditor.DeleteProgram(program.name, doc.revision);
      doc = result.document;
      savedBanner(result, `Deleted ${program.name}.`);
      const next = deps.firstProgramName(program.name);
      if (next === null) deps.navigate({ kind: "config" });
      else deps.navigate({ kind: "program", name: next, tab: "overview" });
    } catch (error) {
      showFormError(form, errorText(error));
    }
  });

  revertButton.addEventListener("click", () => {
    if (isNew) showNew();
    else showSettings(program.name);
  });

  host.replaceChildren(form);
  return form;
}

function invalidConfigBlock(host) {
  const message = document.createElement("p");
  const open = document.createElement("button");

  message.className = "message";
  message.textContent = `Fix config.yaml before editing programs here: ${doc.error}`;
  open.type = "button";
  open.textContent = "Open configuration";
  open.addEventListener("click", () => deps.navigate({ kind: "config" }));
  host.replaceChildren(message, open);
}

// showSettings shows the form for the program called name.
export async function showSettings(name) {
  if (!(await load())) return;

  const host = el("settings-host");
  if (doc.error) {
    invalidConfigBlock(host);
    return;
  }

  const program = doc.programs.find((item) => item.name === name);
  if (!program) {
    const note = document.createElement("p");
    note.className = "muted";
    note.textContent = `${name} is not in ${doc.path}.`;
    host.replaceChildren(note);
    return;
  }
  mountForm(host, { program, isNew: false });
}

// showNew shows the form for a new program.
export async function showNew() {
  if (!(await load())) return;

  const host = el("new-host");
  if (doc.error) {
    invalidConfigBlock(host);
    return;
  }
  const form = mountForm(host, { program: {}, isNew: true });
  form.querySelector("[name=name]").focus();
}
