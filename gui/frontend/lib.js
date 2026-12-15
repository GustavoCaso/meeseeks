// Pure helpers for the views. No DOM or Wails imports, so node --test can load this file.

export const TEXT_FIELDS = ["name", "command", "interval", "initial_delay", "retry_delay", "deadline",
  "kill_grace", "stdout", "stderr", "buffer_size_limit", "on_success_callback", "on_failure_callback"];
export const LIST_FIELDS = ["args", "env", "on_success_callback_args", "on_failure_callback_args"];

function splitLines(v) {
  return String(v ?? "").split("\n").map((s) => s.trim()).filter((s) => s !== "");
}

// formToProgram converts form values to a ProgramConfig object with every key.
// original is the program the form was filled from. A list field whose text is
// unchanged keeps original's values exactly: one line per item cannot represent
// empty items, surrounding spaces or embedded newlines, and an unrelated edit
// must not rewrite them.
export function formToProgram(values, original = {}) {
  const program = {};
  for (const key of TEXT_FIELDS) program[key] = String(values[key] ?? "").trim();
  for (const key of LIST_FIELDS) {
    const before = original?.[key] ?? [];
    const text = String(values[key] ?? "");
    program[key] = text === before.join("\n") ? [...before] : splitLines(text);
  }
  const retries = Number.parseInt(String(values.retry_count ?? "").trim(), 10);
  program.retry_count = Number.isNaN(retries) ? 0 : retries;
  program.keep_stdin_open = values.keep_stdin_open === true;
  return program;
}

// programToForm converts a ProgramConfig object to form values.
export function programToForm(program) {
  const values = {};
  for (const key of TEXT_FIELDS) values[key] = program?.[key] ?? "";
  for (const key of LIST_FIELDS) values[key] = (program?.[key] ?? []).join("\n");
  values.retry_count = program?.retry_count ? String(program.retry_count) : "";
  values.keep_stdin_open = program?.keep_stdin_open === true;
  return values;
}

const round2 = (n) => Math.round(n * 100) / 100;

// sparklinePoints scales values to an SVG polyline "points" string.
export function sparklinePoints(values, width, height) {
  if (!values || values.length === 0) return "";
  const max = Math.max(...values);
  const scale = max > 0 ? max : 1;
  const y = (v) => round2(height - (v / scale) * height);
  if (values.length === 1) return `0,${y(values[0])} ${width},${y(values[0])}`;
  const last = values.length - 1;
  return values.map((v, i) => `${round2((i * width) / last)},${y(v)}`).join(" ");
}

// stateClass turns a program state into a CSS class name.
export function stateClass(state) {
  return String(state ?? "").trim().toLowerCase().replace(/\s+/g, "-");
}

// errorText turns a Wails error into a string.
export function errorText(error) {
  if (!error) return "";
  return String(error.message ?? error);
}

// daemonSummary describes the daemon for the sidebar.
export function daemonSummary(snapshot) {
  if (snapshot?.online !== true) return { label: "Offline", detail: "" };
  const count = snapshot.programs?.length ?? 0;
  return {
    label: `Online · ${count} program${count === 1 ? "" : "s"}`,
    detail: snapshot.pid > 0 ? `PID ${snapshot.pid}` : "",
  };
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const WEEKDAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const pad = (n) => String(n).padStart(2, "0");
const clock = (d) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;
const startOfDay = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

function parseTime(iso) {
  if (!iso) return null;
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? null : date;
}

// formatWhen shows a timestamp for people: relative when it is close ("5m ago",
// "in 30s"), otherwise a local day and time ("yesterday at 14:03"). It returns ""
// for a missing or invalid timestamp.
export function formatWhen(iso, now = new Date()) {
  const date = parseTime(iso);
  if (!date) return "";

  const seconds = Math.round((date.getTime() - now.getTime()) / 1000);
  const abs = Math.abs(seconds);
  const future = seconds > 0;
  const relative = (value, unit) => (future ? `in ${value}${unit}` : `${value}${unit} ago`);
  if (abs < 60) return future ? `in ${abs}s` : "just now";
  if (abs < 3600) return relative(Math.floor(abs / 60), "m");
  if (abs < 6 * 3600) return relative(Math.floor(abs / 3600), "h");

  const days = Math.round((startOfDay(date) - startOfDay(now)) / 86400000);
  if (days === 0) return `today at ${clock(date)}`;
  if (days === -1) return `yesterday at ${clock(date)}`;
  if (days === 1) return `tomorrow at ${clock(date)}`;
  if (Math.abs(days) < 7) return `${WEEKDAYS[date.getDay()]} at ${clock(date)}`;
  const year = date.getFullYear() === now.getFullYear() ? "" : `, ${date.getFullYear()}`;
  return `${MONTHS[date.getMonth()]} ${date.getDate()}${year} at ${clock(date)}`;
}

// formatFull shows a timestamp as local "YYYY-MM-DD HH:MM:SS", for tooltips.
export function formatFull(iso) {
  const date = parseTime(iso);
  if (!date) return "";
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ` +
    `${clock(date)}:${pad(date.getSeconds())}`;
}

// nextRunText describes when a program runs next. A time in the past means the run is due.
export function nextRunText(iso, now = new Date()) {
  const date = parseTime(iso);
  if (!date) return "";
  return date.getTime() <= now.getTime() ? "any moment" : formatWhen(iso, now);
}

// statusSummary is the headline of a program's overview: what happened last, and
// what happens next. tone is the state class used to colour it.
export function statusSummary(program, now = new Date()) {
  if (!program) return { headline: "", detail: "", tone: "" };

  const tone = stateClass(program.state);
  const next = nextRunText(program.nextRunAt, now);
  const exit = program.lastExit;
  const when = formatWhen(exit?.endedAt || program.lastRunAt, now);
  const outcome = exit ? `exit ${exit.exitCode} after ${exit.duration}` : "";
  const label = { finished: "Finished", error: "Failed", cancelled: "Cancelled" }[program.state];

  if (program.state === "running") {
    const pid = program.process?.pid ? `PID ${program.process.pid}` : "";
    return { headline: "Running", detail: pid, tone };
  }

  const parts = [];
  let headline;
  if (label) {
    headline = when ? `${label} ${when}` : label;
    if (outcome) parts.push(outcome);
  } else {
    headline = "Not started yet";
    parts.push(program.interval ? `runs every ${program.interval}` : "waiting to be started");
  }
  if (next) parts.push(`next run ${next}`);
  return { headline, detail: parts.join(" · "), tone };
}
