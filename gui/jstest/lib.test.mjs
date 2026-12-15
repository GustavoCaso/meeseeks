import { test } from "node:test";
import assert from "node:assert/strict";
import {
  formToProgram, programToForm, sparklinePoints, stateClass, errorText, daemonSummary, TEXT_FIELDS,
  formatWhen, formatFull, nextRunText, statusSummary,
} from "../frontend/lib.js";

test("formToProgram trims text, splits lists and parses numbers", () => {
  const program = formToProgram({
    name: " web ", command: "python", args: "-m\n\n http.server \n", env: "",
    retry_count: "3", keep_stdin_open: true,
  });
  assert.equal(program.name, "web");
  assert.deepEqual(program.args, ["-m", "http.server"]);
  assert.deepEqual(program.env, []);
  assert.equal(program.retry_count, 3);
  assert.equal(program.keep_stdin_open, true);
  for (const key of TEXT_FIELDS) assert.equal(typeof program[key], "string");
  assert.equal(program.interval, "");
});

test("formToProgram treats a non-numeric retry count as zero", () => {
  assert.equal(formToProgram({ retry_count: "abc" }).retry_count, 0);
  assert.equal(formToProgram({ retry_count: "" }).retry_count, 0);
  assert.equal(formToProgram({}).keep_stdin_open, false);
});

test("programToForm round-trips through formToProgram", () => {
  const program = { name: "web", command: "python", args: ["-m", "http.server"], retry_count: 2 };
  const values = programToForm(program);
  assert.equal(values.args, "-m\nhttp.server");
  assert.equal(values.retry_count, "2");
  assert.equal(values.env, "");
  assert.equal(values.interval, "");
  assert.equal(values.keep_stdin_open, false);
  const back = formToProgram(values);
  assert.deepEqual(back.args, ["-m", "http.server"]);
  assert.equal(back.retry_count, 2);
  assert.equal(programToForm(undefined).name, "");
});

test("formToProgram keeps unchanged list values exactly", () => {
  const original = {
    name: "web", command: "sh", args: ["", " padded ", "two\nlines"], env: ["A= 1 "],
  };
  const values = programToForm(original);
  values.interval = "5m";
  const back = formToProgram(values, original);
  assert.deepEqual(back.args, original.args);
  assert.deepEqual(back.env, original.env);
  assert.notEqual(back.args, original.args);
  assert.equal(back.interval, "5m");

  values.args = "-c\n echo hi ";
  assert.deepEqual(formToProgram(values, original).args, ["-c", "echo hi"]);
});

test("sparklinePoints scales to the largest value", () => {
  assert.equal(sparklinePoints([], 100, 40), "");
  assert.equal(sparklinePoints([5], 100, 40), "0,0 100,0");
  assert.equal(sparklinePoints([0, 5, 10], 100, 40), "0,40 50,20 100,0");
  assert.equal(sparklinePoints([0, 0], 10, 10), "0,10 10,10");
});

test("stateClass and errorText", () => {
  assert.equal(stateClass("not started"), "not-started");
  assert.equal(stateClass("running"), "running");
  assert.equal(stateClass(undefined), "");
  assert.equal(errorText({ message: "boom" }), "boom");
  assert.equal(errorText("plain"), "plain");
  assert.equal(errorText(null), "");
});

test("daemonSummary", () => {
  assert.deepEqual(daemonSummary(undefined), { label: "Offline", detail: "" });
  assert.deepEqual(daemonSummary({ online: false, programs: [], pid: 0 }), { label: "Offline", detail: "" });
  assert.deepEqual(
    daemonSummary({ online: true, programs: [{}], pid: 42 }),
    { label: "Online · 1 program", detail: "PID 42" },
  );
  assert.deepEqual(
    daemonSummary({ online: true, programs: [{}, {}], pid: 0 }),
    { label: "Online · 2 programs", detail: "" },
  );
});

const NOW = new Date(2026, 0, 15, 12, 0, 0);
const at = (offsetSeconds) => new Date(NOW.getTime() + offsetSeconds * 1000).toISOString();
const local = (...parts) => new Date(...parts).toISOString();

test("formatWhen is relative when close and a local day otherwise", () => {
  assert.equal(formatWhen("", NOW), "");
  assert.equal(formatWhen("garbage", NOW), "");
  assert.equal(formatWhen(at(-20), NOW), "just now");
  assert.equal(formatWhen(at(-150), NOW), "2m ago");
  assert.equal(formatWhen(at(30), NOW), "in 30s");
  assert.equal(formatWhen(at(10 * 60), NOW), "in 10m");
  assert.equal(formatWhen(at(-2 * 3600 - 60), NOW), "2h ago");
  assert.equal(formatWhen(local(2026, 0, 15, 5, 3), NOW), "today at 05:03");
  assert.equal(formatWhen(local(2026, 0, 14, 14, 3), NOW), "yesterday at 14:03");
  assert.equal(formatWhen(local(2026, 0, 16, 9, 0), NOW), "tomorrow at 09:00");
  assert.equal(formatWhen(local(2026, 0, 12, 8, 30), NOW), "Mon at 08:30");
  assert.equal(formatWhen(local(2026, 0, 2, 8, 30), NOW), "Jan 2 at 08:30");
  assert.equal(formatWhen(local(2025, 11, 25, 8, 30), NOW), "Dec 25, 2025 at 08:30");
});

test("formatFull and nextRunText", () => {
  assert.equal(formatFull(local(2026, 0, 2, 3, 4, 5)), "2026-01-02 03:04:05");
  assert.equal(formatFull(""), "");
  assert.equal(nextRunText("", NOW), "");
  assert.equal(nextRunText(at(-5), NOW), "any moment");
  assert.equal(nextRunText(at(90), NOW), "in 1m");
});

test("statusSummary describes what happened and what is next", () => {
  assert.deepEqual(statusSummary(null, NOW), { headline: "", detail: "", tone: "" });
  assert.deepEqual(
    statusSummary({ state: "running", process: { pid: 42 } }, NOW),
    { headline: "Running", detail: "PID 42", tone: "running" },
  );
  assert.deepEqual(
    statusSummary({
      state: "finished", interval: "30s", nextRunAt: at(20),
      lastExit: { exitCode: 0, duration: "3s", endedAt: at(-120) },
    }, NOW),
    { headline: "Finished 2m ago", detail: "exit 0 after 3s · next run in 20s", tone: "finished" },
  );
  assert.deepEqual(
    statusSummary({ state: "error", lastRunAt: at(-60), lastExit: { exitCode: 1, duration: "1s" } }, NOW),
    { headline: "Failed 1m ago", detail: "exit 1 after 1s", tone: "error" },
  );
  assert.deepEqual(
    statusSummary({ state: "not started", interval: "30s" }, NOW),
    { headline: "Not started yet", detail: "runs every 30s", tone: "not-started" },
  );
  assert.deepEqual(
    statusSummary({ state: "not started" }, NOW),
    { headline: "Not started yet", detail: "waiting to be started", tone: "not-started" },
  );
});
