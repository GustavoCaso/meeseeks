import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";

// The generated bindings import /wails/runtime.js, which node cannot load, so these tests
// read the source text instead of importing the modules.

const FRONTEND = new URL("../frontend/", import.meta.url);
const SOURCES = ["app.js", "settings.js"];
const SERVICES = {
  Service: "bindings/github.com/GustavoCaso/meeseeks/gui/service.js",
  ConfigEditor: "bindings/github.com/GustavoCaso/meeseeks/gui/configeditor.js",
};

const read = (path) => readFileSync(new URL(path, FRONTEND), "utf8");

// exportedFunctions lists the functions a generated service module exports.
function exportedFunctions(path) {
  return new Set([...read(path).matchAll(/^export function (\w+)\(/gm)].map((match) => match[1]));
}

test("every Service and ConfigEditor method the frontend uses has a generated binding", () => {
  const bound = Object.fromEntries(
    Object.entries(SERVICES).map(([service, path]) => [service, exportedFunctions(path)]),
  );
  const used = [];
  for (const file of SOURCES) {
    for (const [, service, method] of read(file).matchAll(/\b(Service|ConfigEditor)\.(\w+)/g)) {
      used.push(`${service}.${method}`);
      assert.ok(bound[service].has(method), `${file} uses ${service}.${method}, which has no binding`);
    }
  }
  assert.ok(used.includes("Service.Snapshot"), "app.js no longer calls Service.Snapshot");
  assert.ok(used.includes("ConfigEditor.Load"), "settings.js no longer calls ConfigEditor.Load");
});

test("every /bindings/ import in the frontend points at a generated file", () => {
  for (const file of SOURCES) {
    const imports = [...read(file).matchAll(/from "\/(bindings\/[^"]+)"/g)].map((match) => match[1]);
    assert.ok(imports.length > 0, `${file} imports no bindings`);
    for (const path of imports) {
      assert.ok(existsSync(new URL(path, FRONTEND)), `${file} imports /${path}, which does not exist`);
    }
  }
});
