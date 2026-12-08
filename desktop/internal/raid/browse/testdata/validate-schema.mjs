// Compare the Go mirror with the real, externally supplied site schemas. No
// validator implementation or third-party dependency is copied into this repo.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
// The optional second argument names a JSON file {siteOnly, appOnly} written by
// TestSiteSchemaMirror: siteOnly lists siteFieldsBeyondMirror (site fields
// schema.json does not carry; each must exist and be optional on the site),
// appOnly the validated new-optional-fields.json declarations (app fields the
// site lacks).
// Every other field list must match exactly.
const [root, differencesPath] = process.argv.slice(2);
const differences = differencesPath ? JSON.parse(readFileSync(differencesPath)) : { siteOnly: [], appOnly: [] };
const siteOnly = new Set(differences.siteOnly), appOnly = new Set(differences.appOnly);
const load = (name) => import(pathToFileURL(resolve(root, 'src/lib/companion', name)).href);
const { BrowseNightSchema, BrowseFightSchema } = await load('browsePack.ts');
const { PackManifestSchema } = await load('raidLogManifest.ts');
const rules = JSON.parse(readFileSync(new URL('../schema.json', import.meta.url)));
let numeric = 0;
const seenSiteOnly = new Set(); // listed site-only paths the live reader has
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
    const appKeys = Object.keys(rule.fields).filter((key) => !appOnly.has(`${path}.${key}`)).sort();
    const siteKeys = Object.keys(schema.shape).filter((key) => !siteOnly.has(`${path}.${key}`)).sort();
    assert.deepEqual(appKeys, siteKeys, `${path} fields`);
    for (const key of Object.keys(schema.shape)) {
      if (!siteOnly.has(`${path}.${key}`)) continue;
      seenSiteOnly.add(`${path}.${key}`);
      assert.equal(schema.shape[key].safeParse(undefined).success, true, `${path}.${key} site-only field optional`);
    }
    for (const key of appKeys) walk(rule.fields[key], schema.shape[key], `${path}.${key}`);
  } else if (rule.kind === 'array') {
    walk(rule.items, schema.element, `${path}[]`);
  } else if (rule.enum) {
    assert.deepEqual([...rule.enum].sort(), [...(schema.options ?? schema.values)].sort(), `${path} enum`);
  }
}
for (const [name, schema] of [['browse', BrowseNightSchema], ['fight', BrowseFightSchema], ['manifest', PackManifestSchema]]) {
  walk(rules[name], schema.options[1], name);
}
// Like the snapshot comparison, a listed site-only path the reader lacks fails.
const absent = [...siteOnly].filter((path) => !seenSiteOnly.has(path)).sort();
assert.deepEqual(absent, [], 'siteFieldsBeyondMirror entries absent from the live site reader');
assert.equal(numeric, 65);
console.log(`real site schemas agree on ${numeric} numeric paths, exact fields (${siteOnly.size} site-only, ${appOnly.size} declared app-only paths excused) and enums`);
