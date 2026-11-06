const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const ts = require('typescript');
const path = require('node:path');

const source = fs.readFileSync(path.join(__dirname, '../services/authStorage.ts'), 'utf8');
const compiled = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.CommonJS },
}).outputText;

function load(platform, secureStore, window) {
  const context = {
    exports: {},
    window,
    require(name) {
      if (name === 'react-native') return { Platform: { OS: platform } };
      if (name === 'expo-secure-store') return secureStore;
      throw new Error(`Unexpected import: ${name}`);
    },
  };
  vm.runInNewContext(compiled, context);
  return context.exports.authStorage;
}

test('web stores and removes credentials without calling native APIs', async () => {
  const values = new Map();
  const sessionStorage = {
    getItem: key => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, value),
    removeItem: key => values.delete(key),
  };
  const store = load('web', {}, { sessionStorage });
  for (const key of ['routerunner.device-id', 'routerunner.access-token']) {
    assert.equal(await store.getItemAsync(key), null);
    await store.setItemAsync(key, 'test-value');
    assert.equal(await store.getItemAsync(key), 'test-value');
    await store.deleteItemAsync(key);
    assert.equal(await store.getItemAsync(key), null);
  }
});

test('native uses SecureStore', async () => {
  const calls = [];
  const store = load('ios', {
    getItemAsync: async key => { calls.push(['get', key]); return 'native-value'; },
    setItemAsync: async (key, value) => { calls.push(['set', key, value]); },
    deleteItemAsync: async key => { calls.push(['delete', key]); },
  });
  assert.equal(await store.getItemAsync('token'), 'native-value');
  await store.setItemAsync('token', 'value');
  await store.deleteItemAsync('token');
  assert.deepEqual(calls, [['get', 'token'], ['set', 'token', 'value'], ['delete', 'token']]);
});

test('web storage errors reject rather than silently losing credentials', async () => {
  const store = load('web', {}, {
    sessionStorage: { setItem() { throw new Error('Storage disabled'); } },
  });
  await assert.rejects(store.setItemAsync('token', 'value'), /Storage disabled/);
});
