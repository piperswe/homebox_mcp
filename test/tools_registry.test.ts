import assert from "node:assert/strict";
import { test } from "node:test";
import { readFileSync } from "node:fs";
import { allTools } from "../src/tools/index.js";

const ROOT = new URL(".", import.meta.url);
function read(relative: string): string {
  return readFileSync(new URL(relative, ROOT), "utf8");
}

const TOOLS_MD = read("../docs/TOOLS.md");
const README_MD = read("../README.md");

/** One row of the docs/TOOLS.md tool table: `| Read | \`items_list\` | ... |`. */
interface DocToolRow {
  access: "Read" | "Write";
  name: string;
}

function parseDocTools(markdown: string): DocToolRow[] {
  const rows: DocToolRow[] = [];
  for (const line of markdown.split("\n")) {
    const match = line.match(/^\s*\|\s*(Read|Write)\s*\|\s*`([^`]+)`\s*\|/);
    if (match) rows.push({ access: match[1] as DocToolRow["access"], name: match[2] });
  }
  return rows;
}

const docTools = parseDocTools(TOOLS_MD);
const docNames = docTools.map((row) => row.name);

test("every allTools name appears in docs/TOOLS.md exactly once", () => {
  const registryNames = allTools.map((t) => t.name);
  assert.equal(new Set(registryNames).size, registryNames.length, "allTools contains duplicate names");

  for (const name of registryNames) {
    const count = docNames.filter((n) => n === name).length;
    assert.equal(count, 1, `tool ${name} appears ${count} times in docs/TOOLS.md (expected exactly once)`);
  }
});

test("every docs/TOOLS.md table entry names a registered tool", () => {
  const registryNames = new Set(allTools.map((t) => t.name));
  for (const row of docTools) {
    assert.ok(registryNames.has(row.name), `docs/TOOLS.md lists ${row.name} but it is not in allTools`);
  }
});

test("docs/TOOLS.md access level matches each tool's write flag", () => {
  const byName = new Map(allTools.map((t) => [t.name, t]));
  for (const row of docTools) {
    const def = byName.get(row.name);
    assert.ok(def, `tool ${row.name} not in registry`);
    const expected = def.write ? "Write" : "Read";
    assert.equal(row.access, expected, `docs/TOOLS.md marks ${row.name} as ${row.access}, but registry says ${expected}`);
  }
});

test("tool counts match: 69 total, 37 write", () => {
  const total = allTools.length;
  const write = allTools.filter((t) => t.write).length;
  const read = allTools.filter((t) => !t.write).length;
  assert.equal(total, 69, `expected 69 total tools, got ${total}`);
  assert.equal(write, 37, `expected 37 write tools, got ${write}`);
  assert.equal(read, 32, `expected 32 read tools, got ${read}`);
  assert.equal(docTools.length, total, `docs/TOOLS.md has ${docTools.length} rows but registry has ${total} tools`);
});

test('docs/TOOLS.md and README.md state the "69 tools" count', () => {
  const total = allTools.length;
  assert.match(TOOLS_MD, /69 tools/, `docs/TOOLS.md does not state 69 tools (registry has ${total})`);
  assert.match(README_MD, /69 MCP tools/, `README.md does not state 69 MCP tools (registry has ${total})`);
});
