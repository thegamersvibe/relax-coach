// Generate limits from the site's real Zod schemas, never from schema.json.
// Only git show reads source; the supplied checkout is not modified.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdtempSync, writeFileSync, mkdirSync, symlinkSync, rmSync } from 'node:fs';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const [checkout, revision = 'HEAD'] = process.argv.slice(2);
assert.ok(checkout, 'usage: node snapshot-site-schema.mjs SITE_CHECKOUT [COMMIT]');
const root = resolve(checkout);
const git = (...args) => execFileSync('git', ['-C', root, ...args]);
const commit = git('rev-parse', `${revision}^{commit}`).toString().trim();
const source = (path) => git('show', `${commit}:${path}`);
const require = createRequire(join(root, 'package.json'));
const { z } = require('zod');
const zodVersion = require('zod/package.json').version;
const lock = JSON.parse(source('package-lock.json'));
assert.equal(zodVersion, lock.packages['node_modules/zod'].version, 'install the site locked Zod version first');
const dir = mkdtempSync(join(tmpdir(), 'browse-site-schema-'));
try {
  writeFileSync(join(dir, 'package.json'), '{"type":"module"}\n');
  mkdirSync(join(dir, 'node_modules'));
  symlinkSync(resolve(require.resolve('zod/package.json'), '..'), join(dir, 'node_modules/zod'), 'dir');
  const sourceSHA256 = {};
  // Later site commits import scoreCoverage.ts from browsePack.ts; copy it when present.
  const optional = git('ls-tree', '--name-only', commit, 'src/lib/companion/scoreCoverage.ts').toString().trim() ? ['scoreCoverage.ts'] : [];
  for (const name of ['browsePack.ts', 'raidLogManifest.ts', 'nightVocabulary.ts', ...optional]) {
    const path = `src/lib/companion/${name}`, raw = source(path);
    sourceSHA256[path] = createHash('sha256').update(raw).digest('hex');
    writeFileSync(join(dir, name), raw);
  }
  sourceSHA256['package-lock.json'] = createHash('sha256').update(source('package-lock.json')).digest('hex');
  const { BrowseNightSchema, BrowseFightSchema } = await import(pathToFileURL(join(dir, 'browsePack.ts')));
  const { PackManifestSchema } = await import(pathToFileURL(join(dir, 'raidLogManifest.ts')));
  const rules = {};
  function walk(schema, path, optional = false) {
    const rule = {};
    if (schema.anyOf) {
      assert.equal(schema.anyOf.length, 2, `${path}: unexpected union`);
      assert.equal(schema.anyOf[1].type, 'null', `${path}: unexpected union`);
      rule.nullable = true;
      schema = schema.anyOf[0];
    }
    if (optional) rule.optional = true;
    rule.kind = schema.type;
    if (Object.hasOwn(schema, 'const')) {
      if (typeof schema.const === 'number') {
        rule.kind = 'integer';
        rule.min = rule.max = schema.const;
      } else rule.enum = [schema.const];
    } else if (schema.type === 'integer') {
      rule.min = schema.minimum;
      rule.max = schema.maximum;
    } else if (schema.type === 'string') {
      if (schema.enum) rule.enum = [...schema.enum].sort();
      if (schema.pattern) rule.pattern = schema.pattern;
      if (schema.minLength !== undefined) rule.min = schema.minLength;
      if (schema.maxLength !== undefined) rule.max = schema.maxLength;
    } else if (schema.type === 'array') {
      rule.min = schema.minItems ?? 0;
      if (schema.maxItems !== undefined) rule.max = schema.maxItems;
      walk(schema.items, `${path}[]`);
    } else if (schema.type === 'object') {
      assert.equal(schema.additionalProperties, false, `${path}: non-strict object`);
      rule.fields = Object.keys(schema.properties).sort();
      for (const key of rule.fields) walk(schema.properties[key], `${path}.${key}`, !schema.required.includes(key));
    } else assert.equal(schema.type, 'boolean', `${path}: unsupported schema type`);
    rules[path] = rule;
  }
  for (const [name, union] of [['browse', BrowseNightSchema], ['fight', BrowseFightSchema], ['manifest', PackManifestSchema]]) {
    const schema = union.options.find((s) => s.shape.formatVersion.value === 2);
    assert.ok(schema, `${name}: missing format 2`);
    // JSON Schema captures primitive limits/shape, not custom refinements or
    // parseBrowse/parseFight callbacks. The optional live tests retain those.
    walk(z.toJSONSchema(schema), name);
  }
  // These small Zod schemas are the actual count/scalar projections used by
  // the extra readers. No React or app-side mirror is imported by the generator.
  const projections = git('ls-tree', '-r', '--name-only', commit, 'src/lib/companion/extras').toString().trim().split('\n').filter((p) => p.endsWith('Limits.ts'));
  for (const path of projections) {
    const raw = source(path), filename = path.split('/').at(-1), name = filename.slice(0, -3);
    sourceSHA256[path] = createHash('sha256').update(raw).digest('hex');
    writeFileSync(join(dir, filename), raw);
    const module = await import(pathToFileURL(join(dir, filename)));
    const schema = module[`${name[0].toUpperCase()}${name.slice(1)}Schema`];
    assert.ok(schema, `${path}: missing count projection`);
    walk(z.toJSONSchema(schema), name);
  }
  const metadata = JSON.stringify({ sourceCommit: commit, zodVersion, sourceSHA256 }, null, 2);
  const rows = Object.keys(rules).sort().map((path) => `    ${JSON.stringify(path)}: ${JSON.stringify(rules[path])}`);
  process.stdout.write(`${metadata.slice(0, -2)},\n  "rules": {\n${rows.join(',\n')}\n  }\n}\n`);
} finally {
  rmSync(dir, { recursive: true, force: true });
}
