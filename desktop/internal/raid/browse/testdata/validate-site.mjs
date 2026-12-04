import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { createHash } from 'node:crypto';
import { gunzipSync } from 'node:zlib';
const [root, dir] = process.argv.slice(2);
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
console.log(`validated format=${manifest.formatVersion} objects=${objects.length} fights=${manifest.fights.length}`);
