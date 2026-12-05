const assert = require("node:assert/strict");
const { test } = require("node:test");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const source = fs.readFileSync(path.join(__dirname, "../assets/jellytool.js"), "utf8");
const defaults = require("../assets/model-recommendations.json");
const context = vm.createContext({ window: { jellytoolModelConfig: defaults } });
vm.runInContext(source.slice(source.indexOf("  // Recommendations follow the published table"), source.indexOf("  const modelLabel")) + "\nglobalThis.tiers = recommendationTiers;", context);
const infoStart = source.indexOf("  const modelBasicInfo =");
const infoEnd = source.indexOf("  const modelPurpose", infoStart);
const modelBasicInfo = vm.runInNewContext("(" + source.slice(infoStart + "  const modelBasicInfo = ".length, infoEnd).trim().replace(/;$/, "") + ")");
const tiers = (models, config = defaults) => JSON.parse(JSON.stringify(context.tiers(models.map((id) => typeof id === "string" ? { id, outputs: ["text"] } : id), config)));
const ids = (data, tier) => data[tier].map((m) => m.id);
// Every text model the owner's Jellytoken account listed on 2026-12-05.
const account = ["MiniMax-M3.1-Flash", "MiniMax-M4", "claude-fable-5", "claude-fable-5-1", "claude-haiku-5-5", "claude-opus-4-6", "claude-opus-4-8", "claude-opus-5", "claude-opus-5-5", "claude-sonnet-4-6", "claude-sonnet-5-5", "deepseek-v4-flash-0731", "deepseek-v4-pro", "deepseek-v4-pro-0813", "deepseek-v4.1-flash", "deepseek-v4.1-flash-1017", "doubao-seed-2-1-pro", "doubao-seed-2-1-turbo", "doubao-seed-2.0-lite", "doubao-seed-2.0-mini", "doubao-seed-2.0-pro", "doubao-seed-2.1-lite", "gemini-3-pro-preview", "gemini-3.1-pro-preview", "gemini-3.7-flash", "gemini-3.8-flash", "gemini-3.8-flash_tianti", "gemini-4-argon", "gemini-4-hydrogen", "gemini-4-neon", "glm-4.7", "glm-4.7-flashx", "glm-5", "glm-5-turbo", "glm-5.1", "glm-5.2", "glm-5.3", "glm-5.3-flash", "glm-5.3-flashx", "glm-5.3-prime", "glm-5.4", "glm-5v-turbo", "gpt-5.3-codex", "gpt-5.5", "gpt-5.6-luna", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-6-astra", "gpt-6-luna", "gpt-6-sol", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6.2-astra", "gpt-6.2-sol", "hunyuan-role-latest", "hy-mt2-lite", "hy-mt2-plus", "hy-mt2-pro", "hy-role", "hy-vision-2.0-instruct", "hy3", "kimi-k2.6", "kimi-k2.7-code", "kimi-k3", "kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "qwen-flash", "qwen-max", "qwen-mt-plus", "qwen-plus", "qwen-plus-latest", "qwen3.5-plus", "qwen3.6-plus", "qwen3.7-flash", "qwen3.7-flash-2026-07-15", "qwen3.7-max", "qwen3.7-plus", "qwen3.8-flash", "qwen3.8-max", "qwen3.8-max-0902", "qwen4-max", "qwen4-max-preview"];

test("the owner's account gets one card per group and tier, in group order", () => {
  const data = tiers(account);
  assert.deepEqual(ids(data, "complex"), ["gpt-6.2-astra", "deepseek-v4-pro-0813", "glm-5.4", "kimi-k3.1-pro", "qwen4-max", "doubao-seed-2-1-pro", "MiniMax-M4"]);
  assert.deepEqual(ids(data, "daily"), ["gpt-6.2-sol", "deepseek-v4.1-flash-1017", "glm-5.3-flash", "kimi-k2.7-code", "qwen3.7-plus", "doubao-seed-2.1-lite", "MiniMax-M3.1-Flash"]);
  assert.deepEqual(ids(data, "simple"), ["gpt-6.1-terra", "qwen3.8-flash", "doubao-seed-2.0-mini"]);
  assert(!Object.values(data).flat().some((m) => /^(claude|gemini|hy|hunyuan)/i.test(m.id)), "only the table's groups are recommended");
});

test("a key without GPT gets no GPT card, and the next group leads each tier", () => {
  const data = tiers(account.filter((id) => !id.startsWith("gpt-")));
  assert(!Object.values(data).flat().some((m) => m.id.startsWith("gpt-")));
  assert.equal(data.complex[0].id, "deepseek-v4-pro-0813");
  assert.equal(data.simple[0].id, "qwen3.8-flash");
});

test("nothing the key lacks is shown, and a tier with nothing is empty", () => {
  assert.deepEqual(tiers([]), { complex: [], daily: [], simple: [] });
  const data = tiers(["deepseek-v4-pro", "deepseek-v4.1-flash"]);
  assert.deepEqual(ids(data, "complex"), ["deepseek-v4-pro"]);
  assert.deepEqual(ids(data, "daily"), ["deepseek-v4.1-flash"]);
  assert.deepEqual(data.simple, []);
});

test("a group falls back along its candidates, and never shows two of them", () => {
  assert.deepEqual(ids(tiers(["glm-5.3", "glm-5.4"]), "complex"), ["glm-5.4"], "with glm-5.4 listed, glm-5.3 is not recommended");
  assert.deepEqual(ids(tiers(["glm-5.3"]), "complex"), ["glm-5.3"]);
  assert.deepEqual(ids(tiers(["gpt-6-sol", "gpt-6.1-sol"]), "daily"), ["gpt-6.1-sol"]);
});

test("only each tier's first card carries the Recommended mark", () => {
  for (const list of Object.values(tiers(account))) {
    assert.equal(list[0].recommended, true);
    assert(list.slice(1).every((m) => !m.recommended));
  }
  const data = tiers(["qwen4-max", "kimi-k3"]);
  assert.deepEqual(ids(data, "complex"), ["kimi-k3", "qwen4-max"]);
  assert.equal(data.complex[0].recommended, true);
});

test("non-text and unknown models are ignored, and the catalog objects are not changed", () => {
  const models = [{ id: "glm-5.4", outputs: ["image"] }, { id: "glm-5.3", outputs: ["text"], name: "GLM 5.3" }];
  const before = JSON.stringify(models);
  const data = tiers(models);
  assert.deepEqual(ids(data, "complex"), ["glm-5.3"]);
  assert.equal(data.complex[0].name, "GLM 5.3");
  assert.equal(JSON.stringify(models), before);
});

test("a configuration error or a table without groups recommends nothing", () => {
  assert.deepEqual(tiers(account, { version: 2, tiers: {} }), { complex: [], daily: [], simple: [] });
  context.window.jellytoolModelConfigError = "bad";
  try { assert.deepEqual(tiers(account), { complex: [], daily: [], simple: [] }); }
  finally { delete context.window.jellytoolModelConfigError; }
});

test("every model the shipped table can show has its own task summary within a tier", () => {
  for (const tier of ["complex", "daily", "simple"]) {
    const candidates = defaults.groups.flatMap((g) => g[tier] || []);
    for (const id of candidates) assert(modelBasicInfo[id.toLowerCase()], `${id} has no task summary`);
    const firsts = defaults.groups.flatMap((g) => g[tier]?.length ? [modelBasicInfo[g[tier][0].toLowerCase()]] : []);
    assert.equal(new Set(firsts).size, firsts.length, `${tier} repeats a task summary`);
  }
  assert.match(modelBasicInfo["gpt-6.2-astra"], /flagship/i);
});
