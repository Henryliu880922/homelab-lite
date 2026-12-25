// Every Chinese text of homelab-lite needs an English one, also those its Go program sends to the page.
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { test } from "node:test";
import ts from "typescript";
import { EN, EN_SHARED } from "../lite/en.ts";

const root = new URL("../", import.meta.url);
const read = (name) => readFileSync(new URL(name, root), "utf8");
const HAN = /\p{Script=Han}/u;
const holes = (text) => [...new Set(text.match(/\{\d+\}/g) ?? [])].sort().join();
// Not page text: the rules that guess an icon, the name of the other language, the dictionaries.
const SKIP = new Set(["DeviceGlyph.tsx", "en.ts", "i18n.ts"]);

test("lite: every text on the page has an English one", () => {
  const missing = [];
  for (const file of readdirSync(new URL("lite/", root)).filter((f) => /\.tsx?$/.test(f) && !SKIP.has(f))) {
    const source = ts.createSourceFile(file, read(`lite/${file}`), ts.ScriptTarget.Latest, true, file.endsWith("x") ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
    const visit = (node) => {
      const at = () => `${file}:${source.getLineAndCharacterOfPosition(node.getStart()).line + 1}`;
      if ((ts.isJsxText(node) || ts.isTemplateExpression(node)) && HAN.test(node.getText().replace(/\$\{[^}]*\}/g, ""))) missing.push(`${at()} not translated: ${node.getText().trim()}`);
      else if (ts.isStringLiteralLike(node) && (HAN.test(node.text) || /^[、，]$/.test(node.text)) && node.text !== "中文" && !(node.text in EN)) missing.push(`${at()} ${node.text}`);
      ts.forEachChild(node, visit);
    };
    visit(source);
  }
  assert.deepEqual(missing, []);
});

test("lite: messages from the router program have an English text", () => {
  const notes = [...read("agent/cmd/lite/sample.go").matchAll(/"([^"\n]*)"/g)].map((m) => m[1]);
  const problems = read("agent/cmd/lite/switchread.go").match(/func switchProblem[\s\S]*?\n}/)[0];
  const sent = [...notes, ...[...problems.matchAll(/"([^"\n]*)"/g)].map((m) => m[1])].filter((s) => HAN.test(s));
  assert.equal(sent.length, 5);
  assert.deepEqual(sent.filter((s) => !(s in EN)), []);
});

test("lite: English texts keep the placeholders and hold no Chinese", () => {
  for (const [zh, en] of [...Object.entries(EN), ...Object.entries(EN_SHARED)]) {
    for (const text of [en].flat()) {
      assert.equal(holes(text), holes(zh), zh);
      assert.doesNotMatch(text, HAN);
    }
  }
});
