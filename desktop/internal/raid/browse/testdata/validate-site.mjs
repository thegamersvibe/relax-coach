import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { createHash } from 'node:crypto';
import { gunzipSync } from 'node:zlib';
const [root, dir, extraKind] = process.argv.slice(2);
const load = (name) => import(pathToFileURL(resolve(root, 'src/lib/companion', name)).href);
const { PackManifestSchema, packObjects } = await load('raidLogManifest.ts');
const { parseBrowse, parseFight } = await load('browsePack.ts');
const read = (name) => readFileSync(resolve(dir, name));
const manifest = PackManifestSchema.parse(JSON.parse(read('manifest.json')));
const browseJSON = JSON.parse(read('000.json'));
const night = parseBrowse(browseJSON, browseJSON.nightId, manifest.revision, manifest);
const objects = packObjects(night.nightId, manifest);
assert.deepEqual(objects.map((p) => p.path), JSON.parse(read('paths.json')));
for (let i = 0; i < objects.length; i++) {
  const name = String(i).padStart(3, '0') + '.json';
  const raw = read(name), compressed = read(name + '.gz');
  assert.deepEqual(gunzipSync(compressed), raw);
  assert.equal(compressed.length, objects[i].bytes);
  assert.equal(createHash('sha256').update(compressed).digest('hex'), objects[i].sha256);
  if (i > 0 && i <= manifest.fights.length) parseFight(JSON.parse(raw), night, manifest.fights[i - 1].id);
}
if (extraKind === 'gear') {
  const { parseGear, GearSchema } = await load('extras/gear.ts');
  const extras = manifest.extras.filter((e) => e.kind === 'gear');
  assert.equal(extras.length, 1);
  const part = manifest.fights.length + 1 + manifest.extras.indexOf(extras[0]);
  const value = JSON.parse(read(String(part).padStart(3, '0') + '.json'));
  parseGear(value, night);
  // Site #20 admits the optional flag; the schema stays strict for other keys.
  GearSchema.parse({ ...value, truncated: true });
  assert.throws(() => GearSchema.parse({ ...value, unexpected: true }));
  console.log(`validated gear; truncated=${value.truncated === true}`);
}
console.log(`validated format=${manifest.formatVersion} objects=${objects.length} fights=${manifest.fights.length}`);
