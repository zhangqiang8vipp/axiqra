// Single source of truth: integrations/plugins/axiqra-knowledge/skills/axiqra-knowledge/SKILL.md
// Run from repo root: node integrations/plugins/sync-skills.mjs
import { copyFileSync, mkdirSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const source = resolve(here, "axiqra-knowledge/skills/axiqra-knowledge/SKILL.md");
const targets = [
  resolve(here, "adapters/claude/skills/axiqra-knowledge/SKILL.md"),
  resolve(here, "adapters/codex/skills/axiqra-knowledge/SKILL.md"),
  resolve(here, "adapters/doubao/skills/axiqra-knowledge/SKILL.md"),
];

for (const target of targets) {
  mkdirSync(dirname(target), { recursive: true });
  copyFileSync(source, target);
  console.log(`synced ${target}`);
}