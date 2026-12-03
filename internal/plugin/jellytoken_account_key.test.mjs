import assert from 'node:assert/strict';
import { test } from 'node:test';
import plugin from './jellytoken/index.js';

const staging = 'https://pre-aiservice.gamenow.club/v1';

test('browser credential stays on the staging API after save and reload', async (t) => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    calls.push({ url: String(url), headers: new Headers(init.headers), redirect: init.redirect });
    return Response.json({ data: [{ id: 'fixture', type: 'TEXT' }, { id: 'image', type: 'IMAGE' }] });
  });
  const { auth } = await plugin.server();
  const saved = await auth.jellytool(undefined, { action: 'save', accountLogin: true, key: 'fixture-login', baseURL: staging });
  assert.equal(saved.count, 1);
  const stored = JSON.parse(JSON.stringify(saved.auth));
  for (const action of ['detect', 'save']) {
    for (const key of ['', ' fixture-login ']) {
      await assert.rejects(auth.jellytool(stored, { action, key, baseURL: 'https://custom.invalid/v1' }));
    }
  }
  assert.equal((await auth.jellytool(stored, { action: 'config' })).accountLogin, true);
  const loader = await auth.loader(async () => stored);
  await loader.fetch(staging + '/responses', { method: 'POST' });
  await assert.rejects(loader.fetch(staging + '/images/generations', { method: 'POST', body: JSON.stringify({model: 'fixture', prompt: 'fixture'}) }));
  const detected = await auth.jellytool(stored, { action: 'detect', models: ['fixture'] });
  assert.equal(detected.results.find(r => r.protocol === 'gemini').ok, false);
  assert.ok(calls.every(r => r.url.startsWith(staging + '/') && r.redirect === 'manual'));
  assert.ok(calls.some(r => r.url === staging + '/responses' && r.headers.get('authorization') === 'Bearer fixture-login'));
  const replacement = await auth.jellytool(stored, { action: 'save', key: 'fixture-manual', baseURL: 'https://custom.invalid/v1' });
  assert.equal((await auth.jellytool(replacement.auth, { action: 'config' })).accountLogin, false);
  assert.equal(replacement.count, 2);
  assert.equal(replacement.baseURL, 'https://custom.invalid/v1');
  assert.equal(calls.at(-1).headers.get('authorization'), 'Bearer fixture-manual');
});
