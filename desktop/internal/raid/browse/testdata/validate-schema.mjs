// Compare the Go mirror with the real, externally supplied site schemas. No
// validator implementation or third-party dependency is copied into this repo.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
const [root] = process.argv.slice(2);
const load = (name) => import(pathToFileURL(resolve(root, 'src/lib/companion', name)).href);
const { BrowseNightSchema, BrowseFightSchema } = await load('browsePack.ts');
const { PackManifestSchema } = await load('raidLogManifest.ts');
const rules = JSON.parse(readFileSync(new URL('../schema.json', import.meta.url)));
let numeric = 0;
const unwrap = (schema) => {
  while (['nullable', 'optional'].includes(schema.def.type)) schema = schema.unwrap();
  return schema;
};
function walk(rule, schema, path) {
  if (rule.nullable) assert.equal(schema.safeParse(null).success, true, `${path} nullable`);
  if (rule.optional) assert.equal(schema.safeParse(undefined).success, true, `${path} optional`);
  if (rule.ref) return walk(rules[rule.ref], schema, path);
  schema = unwrap(schema);
  if (rule.kind === 'integer') {
    const min = rule.min ?? 0, max = rule.max ?? Number.MAX_SAFE_INTEGER;
    for (const n of [min, max]) assert.equal(schema.safeParse(n).success, true, `${path} accepts ${n}`);
    for (const n of [min - 1, max + 1, 0.5, '0']) assert.equal(schema.safeParse(n).success, false, `${path} rejects ${n}`);
    numeric++;
  } else if (rule.kind === 'object') {
    assert.deepEqual(Object.keys(rule.fields).sort(), Object.keys(schema.shape).sort(), `${path} fields`);
    for (const [key, child] of Object.entries(rule.fields)) walk(child, schema.shape[key], `${path}.${key}`);
  } else if (rule.kind === 'array') {
    walk(rule.items, schema.element, `${path}[]`);
  } else if (rule.enum) {
    assert.deepEqual([...rule.enum].sort(), [...(schema.options ?? schema.values)].sort(), `${path} enum`);
  }
}
for (const [name, schema] of [['browse', BrowseNightSchema], ['fight', BrowseFightSchema], ['manifest', PackManifestSchema]]) {
  walk(rules[name], schema.options[1], name);
}
assert.equal(numeric, 65);
console.log(`real site schemas agree on ${numeric} numeric paths, exact fields and enums`);
