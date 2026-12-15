import { Events } from "/wails/runtime.js";
import { Service, Snapshot } from "/bindings/github.com/GustavoCaso/meeseeks/gui/index.js";
import { el, confirmClick, showBanner } from "/dom.js";
import {
  sparklinePoints, stateClass, errorText, daemonSummary, formatWhen, formatFull, nextRunText,
  statusSummary,
} from "/lib.js";
import { initSettings, showConfig, showSettings, showNew } from "/settings.js";

const MAX_LOG_LINES = 5000;
const BOTTOM_THRESHOLD = 24;
const RELATIVE_TIME_REFRESH_MS = 15000;
const SVG_NS = "http://www.w3.org/2000/svg";

const ui = {
  offlineView: el("offline-view"),
  offlineError: el("offline-error"),
  programView: el("program-view"),
  newProgramView: el("new-program-view"),
  configView: el("config-view"),
  programs: el("programs"),
  noPrograms: el("no-programs"),
  openConfig: el("open-config"),
  name: el("name"),
  state: el("state"),
  message: el("message"),
  logs: el("logs"),
  start: el("start"),
  restart: el("restart"),
  stop: el("stop"),
  notLoaded: el("not-loaded"),
  statusPanel: el("status-panel"),
  statusHeadline: el("status-headline"),
  statusDetail: el("status-detail"),
  cards: el("cards"),
  processSection: el("process-section"),
  processRows: el("process-rows"),
  daemonDot: el("daemon-dot"),
  daemonLabel: el("daemon-label"),
  daemonDetail: el("daemon-detail"),
  daemonReload: el("daemon-reload"),
  daemonRestart: el("daemon-restart"),
  daemonStop: el("daemon-stop"),
  daemonStart: el("daemon-start"),
  offlineStart: el("offline-start"),
};

let snapshot = new Snapshot();
let view = { kind: "program", name: null, tab: "overview" };
let pendingAction = false;
let pendingDaemon = false;
let stream = 0;
let streamLive = false;

const hooks = { showConfig, showNew, showSettings };

function selectedProgram() {
  return snapshot.programs.find((program) => program.name === view.name) ?? null;
}

function firstProgramName(exclude) {
  return snapshot.programs.find((program) => program.name !== exclude)?.name ?? null;
}

function showMessage(error) {
  const text = errorText(error);
  ui.message.textContent = text;
  ui.message.hidden = text === "";
}

function navigate(next) {
  const previous = view.name;
  view = { ...view, ...next };
  if (view.kind === "program" && view.name !== previous) {
    showMessage(null);
    stream += 1;
    streamLive = false;
    ui.logs.replaceChildren();
    if (snapshot.online && selectedProgram()) follow(view.name);
  }
  render();
  if (view.kind === "config") hooks.showConfig();
  if (view.kind === "new") hooks.showNew();
  if (view.kind === "program" && view.tab === "settings") hooks.showSettings(view.name);
}

function render() {
  if (snapshot.online && view.kind === "program" && view.name === null) {
    view.name = firstProgramName();
    streamLive = false;
    ui.logs.replaceChildren();
  }

  ui.offlineView.hidden = !(view.kind === "program" && !snapshot.online);
  ui.programView.hidden = !(view.kind === "program" && snapshot.online);
  ui.newProgramView.hidden = view.kind !== "new";
  ui.configView.hidden = view.kind !== "config";

  if (!snapshot.online) {
    if (streamLive) {
      stream += 1;
      streamLive = false;
      stopLogs();
    }
    ui.offlineError.textContent = snapshot.error;
  } else {
    const program = selectedProgram();
    if (
      view.kind === "program" && program && !streamLive &&
      (program.state === "running" || ui.logs.childElementCount === 0)
    ) {
      follow(program.name);
    }
  }

  renderList();
  renderDaemon();
  renderProgram();
}

function stopLogs() {
  Service.StopLogs().catch(() => {});
}

function renderDaemon() {
  const summary = daemonSummary(snapshot);
  ui.daemonDot.className = snapshot.online ? "dot running" : "dot";
  ui.daemonLabel.textContent = summary.label;
  ui.daemonDetail.textContent = summary.detail;
  ui.daemonDetail.hidden = summary.detail === "";

  for (const button of [ui.daemonReload, ui.daemonRestart, ui.daemonStop]) {
    button.hidden = !snapshot.online;
  }
  ui.daemonStart.hidden = snapshot.online;
  for (const button of [
    ui.daemonReload, ui.daemonRestart, ui.daemonStop, ui.daemonStart, ui.offlineStart,
  ]) {
    button.disabled = pendingDaemon;
  }
}

function renderList() {
  // Rebuilding the list replaces the buttons, so remember which one had focus.
  const focused = ui.programs.contains(document.activeElement)
    ? document.activeElement.dataset.program
    : undefined;

  const rows = snapshot.programs.map((program) => {
    const row = document.createElement("li");
    const button = document.createElement("button");
    const dot = document.createElement("span");
    const name = document.createElement("span");
    const state = document.createElement("span");

    button.type = "button";
    button.dataset.program = program.name;
    button.setAttribute("aria-current", String(view.kind === "program" && program.name === view.name));
    button.addEventListener("click", () => navigate({ kind: "program", name: program.name, tab: view.tab }));
    dot.className = `dot ${stateClass(program.state)}`;
    name.className = "program-name";
    name.textContent = program.name;
    state.className = "program-state";
    state.textContent = program.process?.sampled ? program.process.cpu : program.state;

    button.append(dot, name, state);
    row.append(button);
    return row;
  });
  ui.programs.replaceChildren(...rows);
  if (focused !== undefined) {
    const button = [...ui.programs.querySelectorAll("button")]
      .find((item) => item.dataset.program === focused);
    button?.focus();
  }

  ui.openConfig.setAttribute("aria-current", String(view.kind === "config"));
  ui.noPrograms.hidden = snapshot.online && snapshot.programs.length > 0;
  ui.noPrograms.textContent = snapshot.online ? "No programs loaded." : "Daemon offline.";
}

function renderProgram() {
  if (ui.programView.hidden) return;

  const program = selectedProgram();
  const running = program?.state === "running";

  ui.name.textContent = view.name ?? "No program selected";
  ui.state.textContent = program?.state ?? "not loaded";
  ui.state.className = `badge ${stateClass(program?.state)}`;
  ui.start.textContent = program?.interval ? "Run now" : "Start";
  ui.start.disabled = !program || running || pendingAction;
  // Stop cancels an interval program's schedule and Start runs it only once, so a
  // restart would silently drop every future scheduled run.
  ui.restart.disabled = !running || Boolean(program?.interval) || pendingAction;
  ui.restart.title = program?.interval
    ? "Restart is unavailable for scheduled programs: it would cancel the schedule."
    : "";
  // Stop also cancels supervision: a pending initial_delay or the schedule between
  // runs. So it stays available for any loaded program, not only a running one.
  ui.stop.disabled = !program || pendingAction;
  ui.start.hidden = running;

  for (const tab of document.querySelectorAll("[data-tab]")) {
    const selected = tab.dataset.tab === view.tab;
    tab.setAttribute("aria-selected", String(selected));
    el(`tab-${tab.dataset.tab}`).hidden = !selected;
  }

  renderOverview(program);
}

function sparkline(values, label) {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("class", "sparkline");
  svg.setAttribute("viewBox", "0 -2 100 36");
  svg.setAttribute("preserveAspectRatio", "none");
  svg.setAttribute("role", "img");
  svg.setAttribute("aria-label", label);

  const line = document.createElementNS(SVG_NS, "polyline");
  line.setAttribute("points", sparklinePoints(values, 100, 32));
  line.setAttribute("vector-effect", "non-scaling-stroke");
  svg.append(line);
  return svg;
}

// card builds an overview card. rows are [label, text, tooltip] lines under the value.
function card(title, value, { detail = "", danger = false, chart = null, rows = [] } = {}) {
  const box = document.createElement("div");
  const heading = document.createElement("h3");
  const main = document.createElement("div");

  box.className = "card";
  heading.textContent = title;
  main.className = danger ? "card-value danger" : "card-value";
  main.textContent = value;
  box.append(heading, main);

  if (detail) {
    const sub = document.createElement("div");
    sub.className = "card-detail";
    sub.textContent = detail;
    box.append(sub);
  }
  if (chart) box.append(chart);

  const visible = rows.filter(([, text]) => text !== "");
  if (visible.length > 0) {
    const list = document.createElement("dl");
    list.className = "card-rows";
    for (const [label, text, tooltip] of visible) {
      const row = document.createElement("div");
      const term = document.createElement("dt");
      const description = document.createElement("dd");
      term.textContent = label;
      description.textContent = text;
      if (tooltip) description.title = tooltip;
      row.append(term, description);
      list.append(row);
    }
    box.append(list);
  }
  return box;
}

function renderStatus(program) {
  const summary = statusSummary(program);
  ui.statusPanel.hidden = false;
  ui.statusPanel.className = `status-panel ${summary.tone}`;
  ui.statusHeadline.textContent = summary.headline;
  ui.statusDetail.textContent = summary.detail;
  ui.statusDetail.hidden = summary.detail === "";
}

function renderOverview(program) {
  if (!program) {
    ui.notLoaded.textContent =
      `${view.name} is not loaded by the daemon. Edit it in Settings or reload the configuration.`;
    ui.notLoaded.hidden = false;
    ui.statusPanel.hidden = true;
    ui.cards.replaceChildren();
    ui.processSection.hidden = true;
    return;
  }
  ui.notLoaded.hidden = true;
  renderStatus(program);

  const cards = [];
  const process = program.process;
  if (process) {
    cards.push(
      card("CPU", process.cpu || "–", {
        detail: process.sampled ? `total ${process.cpuTime}` : "",
        chart: sparkline(program.cpuHistory, "CPU history"),
      }),
      card("Memory", process.memory || "–", {
        detail: process.sampled ? `peak ${process.peakMemory}` : "",
        chart: sparkline(program.memoryHistory, "Memory history"),
      }),
      card("Process", `PID ${process.pid}`, {
        detail: process.sampled
          ? `${process.processes.length} processes · ${process.threads} threads`
          : "",
      }),
    );
  }

  const exit = program.lastExit;
  if (exit) {
    cards.push(card("Last run", `exit ${exit.exitCode}`, {
      danger: exit.exitCode !== 0,
      rows: [
        ["Started", formatWhen(exit.startedAt), formatFull(exit.startedAt)],
        ["Ended", formatWhen(exit.endedAt), formatFull(exit.endedAt)],
        ["Duration", exit.duration],
        ["CPU time", exit.cpuTime],
        ["Average CPU", exit.averageCpu],
        ["Peak memory", exit.peakMemory],
        ["Peak processes", exit.peakProcesses > 0 ? String(exit.peakProcesses) : ""],
      ],
    }));
  }

  cards.push(card("Schedule", program.interval ? `every ${program.interval}` : "run once", {
    rows: [
      ["Last run", formatWhen(program.lastRunAt) || "never", formatFull(program.lastRunAt)],
      ["Next run", nextRunText(program.nextRunAt), formatFull(program.nextRunAt)],
    ],
  }));

  cards.push(card("Runs", `${program.successful} succeeded`, {
    rows: [
      ["Failed", String(program.failed)],
      ["Retries", String(program.retries)],
    ],
  }));
  ui.cards.replaceChildren(...cards);

  const processes = process?.processes ?? [];
  ui.processSection.hidden = !(processes.length > 1);
  ui.processRows.replaceChildren(...processes.map((row) => {
    const tr = document.createElement("tr");
    for (const text of [row.pid, row.cpu, row.memory, row.threads, row.name]) {
      const td = document.createElement("td");
      td.textContent = String(text);
      tr.append(td);
    }
    tr.lastElementChild.style.paddingLeft = `calc(${row.depth} * 14px + 8px)`;
    return tr;
  }));
}

async function follow(name) {
  stream += 1;
  const id = stream;
  streamLive = true;
  ui.logs.replaceChildren();

  try {
    await Service.FollowLogs(name, id);
  } catch (error) {
    if (id === stream) {
      streamLive = false;
      showMessage(error);
    }
  }
}

function appendLogs(lines) {
  const atBottom =
    ui.logs.scrollHeight - ui.logs.scrollTop - ui.logs.clientHeight < BOTTOM_THRESHOLD;

  const fragment = document.createDocumentFragment();
  for (const line of lines) {
    const row = document.createElement("div");
    row.textContent = line.message;
    if (line.isError) row.className = "stderr";
    fragment.append(row);
  }
  ui.logs.append(fragment);

  while (ui.logs.childElementCount > MAX_LOG_LINES) ui.logs.firstElementChild.remove();
  if (atBottom) ui.logs.scrollTop = ui.logs.scrollHeight;
}

async function runAction(action) {
  if (!view.name || pendingAction) return;
  const name = view.name;
  pendingAction = true;
  showMessage(null);
  renderProgram();

  try {
    await action(name);
  } catch (error) {
    showMessage(error);
  } finally {
    pendingAction = false;
    renderProgram();
  }
}

async function daemonAction(action, startText, doneText) {
  if (pendingDaemon) return;
  pendingDaemon = true;
  renderDaemon();
  if (startText) showBanner(startText);

  try {
    await action();
    showBanner(doneText);
  } catch (error) {
    showBanner(errorText(error), "error");
  } finally {
    pendingDaemon = false;
    renderDaemon();
  }
}

ui.start.addEventListener("click", () => runAction(Service.Start));
ui.restart.addEventListener("click", () => runAction(Service.Restart));
ui.stop.addEventListener("click", () => runAction(Service.Stop));

for (const tab of document.querySelectorAll("[data-tab]")) {
  tab.addEventListener("click", () => navigate({ tab: tab.dataset.tab }));
}

ui.daemonReload.addEventListener("click", () =>
  daemonAction(Service.Reload, "", "Configuration reloaded."));
confirmClick(ui.daemonRestart, "Confirm restart", () =>
  daemonAction(Service.RestartDaemon, "Restarting daemon…", "Daemon restarted."));
confirmClick(ui.daemonStop, "Confirm stop", () =>
  daemonAction(Service.StopDaemon, "Stopping daemon…", "Daemon stopped."));
for (const button of [ui.daemonStart, ui.offlineStart]) {
  button.addEventListener("click", () =>
    daemonAction(Service.StartDaemon, "Starting daemon…", "Daemon started."));
}
for (const button of [el("offline-config"), ui.openConfig]) {
  button.addEventListener("click", () => navigate({ kind: "config" }));
}
el("add-program").addEventListener("click", () => navigate({ kind: "new" }));

Events.On("state", (event) => {
  snapshot = event.data;
  render();
});

Events.On("logs", (event) => {
  if (event.data.stream === stream) appendLogs(event.data.lines ?? []);
});

Events.On("logs:end", (event) => {
  if (event.data.stream === stream) streamLive = false;
});

// A reload replaces changed programs, and a log stream stays attached to the
// instance it subscribed to, so follow the selected program again.
Events.On("reloaded", () => {
  if (snapshot.online && view.kind === "program" && selectedProgram()) follow(view.name);
});

Events.On("window:shown", async () => {
  try {
    snapshot = await Service.Snapshot();
    streamLive = false;
    ui.logs.replaceChildren();
    render();
    if (snapshot.online && view.kind === "program" && selectedProgram() && !streamLive) {
      follow(view.name);
    }
  } catch (error) {
    showMessage(error);
  }
});

initSettings({ navigate, firstProgramName });

// Relative times such as "2m ago" go stale between daemon updates.
setInterval(renderProgram, RELATIVE_TIME_REFRESH_MS);

Service.Snapshot()
  .then((initial) => {
    snapshot = initial;
    render();
  })
  .catch(showMessage);
