import assert from 'node:assert/strict';
import { test } from 'node:test';
import plugin from './jellytoken/index.js';

const staging = 'https://pre-aiservice.gamenow.club/v1';
const pinnedKeyError = 'This account key requires the Jellytoken staging API. Enter a different key for this endpoint.';

// A staging build hands the plugin its account API (startJellytoolPlugins);
// the key it signs in with stays there, text only.
test('browser credential stays on the staging API after save and reload', async (t) => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    calls.push({ url: String(url), headers: new Headers(init.headers), redirect: init.redirect });
    return Response.json({ data: [{ id: 'fixture', type: 'TEXT' }, { id: 'image', type: 'IMAGE' }] });
  });
  const { auth } = await plugin.server(undefined, { accountAPI: staging });
  const saved = await auth.jellytool(undefined, { action: 'save', accountLogin: true, key: 'fixture-login', baseURL: staging });
  assert.equal(saved.count, 1);
  assert.equal(saved.methodChanged, false);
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
  assert.equal(replacement.methodChanged, true);
  assert.equal((await auth.jellytool(replacement.auth, { action: 'config' })).accountLogin, false);
  assert.equal(replacement.count, 2);
  assert.equal(replacement.baseURL, 'https://custom.invalid/v1');
  assert.equal(calls.at(-1).headers.get('authorization'), 'Bearer fixture-manual');
});

test('a manual key is checked at its own address, not the browser key\'s', async (t) => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url) => {
    calls.push(String(url));
    return Response.json({ data: [{ id: 'fixture', type: 'TEXT' }] });
  });
  const { auth } = await plugin.server();
  const saved = await auth.jellytool(undefined, { action: 'save', accountLogin: true, key: 'login-key', baseURL: staging });
  // No address given: a different key is not the browser's, so it goes to the
  // default API instead of the staging address it was never issued for.
  const prod = await auth.jellytool(saved.auth, { action: 'save', key: 'fixture-prod' });
  assert.equal(prod.baseURL, 'https://aiservice.jellytoken.com/v1');
  assert.equal(prod.auth.metadata.connection.accountLogin, undefined);
  // An address chosen for the key is kept, and the record becomes a manual one.
  const manual = await auth.jellytool(prod.auth, { action: 'save', key: 'fixture-staging', baseURL: staging });
  assert.equal(manual.baseURL, staging);
  assert.equal(manual.auth.metadata.connection.accountLogin, undefined);
  // The browser key itself still stays on the staging pair.
  const again = await auth.jellytool(manual.auth, { action: 'save', key: 'login-key' });
  assert.equal(again.baseURL, staging);
  assert.deepEqual(calls, [staging + '/models', 'https://aiservice.jellytoken.com/v1/models', staging + '/models', staging + '/models']);
});

// A production build hands no account API: its signed-in key reaches every
// protocol and endpoint a key entered by hand does.
test('a production build does not pin a browser credential', async (t) => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url) => {
    calls.push(String(url));
    return Response.json({ data: [{ id: 'fixture', type: 'TEXT' }] });
  });
  const { auth } = await plugin.server();
  const saved = await auth.jellytool(undefined, { action: 'save', accountLogin: true, key: 'fixture-login', baseURL: 'https://aiservice.jellytoken.com/v1' });
  assert.equal(saved.baseURL, 'https://aiservice.jellytoken.com/v1');
  assert.equal(saved.auth.metadata.connection.accountLogin, true);
  // Every protocol, and an address the user chooses for it.
  const gemini = await auth.jellytool(saved.auth, { action: 'save', key: 'fixture-login', baseURL: 'https://custom.invalid/v1', api: 'gemini' });
  assert.equal(gemini.baseURL, 'https://custom.invalid/v1beta');
  // Text and Gemini pass the production key through, where a staging build
  // refuses them off its own address and protocol.
  const wire = 'https://aiservice.jellytoken.com/v1';
  const loader = await auth.loader(async () => saved.auth);
  await loader.fetch(wire + '/responses', { method: 'POST' });
  const detected = await auth.jellytool(saved.auth, { action: 'detect', models: ['fixture'] });
  assert.ok(!detected.results.some(r => r.error === pinnedKeyError));
  assert.ok(calls.includes(wire + '/responses'));
  // Gemini is no longer refused before the request: its probe goes out.
  assert.ok(calls.some(r => r === 'https://aiservice.jellytoken.com/v1beta/models/fixture:generateContent'));
});
