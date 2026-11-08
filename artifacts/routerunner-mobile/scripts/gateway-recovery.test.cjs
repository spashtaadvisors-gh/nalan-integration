const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const ts = require('typescript');
const path = require('node:path');

const source = ts.transpileModule(fs.readFileSync(
  path.join(__dirname, '../hooks/useGatewaySocket.ts'), 'utf8',
), { compilerOptions: { module: ts.ModuleKind.CommonJS } }).outputText;

function harness(includeOffers = false) {
  const effects = [], cleanups = [], snapshots = [], requests = [], offerSnapshots = [], offerRequests = [];
  let foreground;
  const socket = { close() {}, readyState: 1 };
  const context = {
    exports: {}, AbortController, setTimeout, clearTimeout,
    setInterval: () => 1, clearInterval() {},
    require(name) {
      if (name === 'react') return {
        useCallback: fn => fn, useRef: value => ({ current: value }),
        useState: value => [value, () => {}], useEffect: fn => effects.push(fn),
      };
      if (name === 'react-native') return {
        AppState: { addEventListener: (_, fn) => { foreground = fn; return { remove() {} }; } },
      };
      if (name === '@/services/gateway') return {
        GatewayError: Error, createGatewaySocket: async () => socket,
        gatewayApi: {
          getDeliveries: () => new Promise((resolve, reject) => requests.push({ resolve, reject })),
          getOffers: () => new Promise((resolve, reject) => offerRequests.push({ resolve, reject })),
        },
      };
      throw new Error(name);
    },
  };
  vm.runInNewContext(source, context);
  context.exports.useGatewaySocket(
    'token',
    () => {},
    value => snapshots.push(value),
    includeOffers ? value => offerSnapshots.push(value) : undefined,
  );
  effects.forEach(fn => { const cleanup = fn(); if (cleanup) cleanups.push(cleanup); });
  return {
    socket, snapshots, requests, offerSnapshots, offerRequests,
    foreground: () => foreground('active'),
    close: () => cleanups.forEach(fn => fn()),
  };
}
const tick = () => new Promise(resolve => setImmediate(resolve));

test('cold start restores deliveries with no locally received event', async () => {
  const h = harness();
  const records = [{ id: 'owned', status: 'PICKED_UP', arrivedDropoff: true }];
  h.requests[0].resolve({ deliveries: records });
  await tick();
  assert.deepEqual(h.snapshots, [records]);
  h.close();
});

test('connection acknowledgement and foreground recover missed terminal state', async () => {
  const h = harness();
  h.requests[0].resolve({ deliveries: [{ id: 'owned', status: 'ASSIGNED' }] });
  await tick();
  h.socket.onmessage({ data: JSON.stringify({ type: 'connection.established' }) });
  h.requests[1].resolve({ deliveries: [{ id: 'owned', status: 'DELIVERED' }] });
  await tick();
  assert.equal(h.snapshots.at(-1)[0].status, 'DELIVERED');
  h.foreground();
  h.requests[2].resolve({ deliveries: [] });
  await tick();
  assert.deepEqual(h.snapshots.at(-1), []);
  h.close();
});

test('notification during recovery discards stale result and reads again', async () => {
  const h = harness();
  await tick();
  h.socket.onmessage({ data: JSON.stringify({ eventType: 'ItemPickedUp' }) });
  h.requests[0].resolve({ deliveries: [{ status: 'ASSIGNED' }] });
  await tick();
  assert.equal(h.snapshots.length, 0);
  h.requests[1].resolve({ deliveries: [{ status: 'PICKED_UP' }] });
  await tick();
  assert.equal(h.snapshots[0][0].status, 'PICKED_UP');
  h.close();
});

test('failed recovery does not clear records and cleanup rejects late results', async () => {
  const h = harness();
  h.requests[0].reject(new Error('unavailable'));
  await tick();
  assert.equal(h.snapshots.length, 0);
  h.foreground();
  h.close();
  h.requests[1].resolve({ deliveries: [{ id: 'previous-account' }] });
  await tick();
  assert.equal(h.snapshots.length, 0);
});

test('driver offer recovery replaces offers after reconnect and notifications', async () => {
  const h = harness(true);
  h.requests[0].resolve({ deliveries: [] });
  h.offerRequests[0].resolve({ offers: [{ offerId: 'old', deliveryId: 'old-delivery' }] });
  await tick();
  assert.equal(h.offerSnapshots[0][0].offerId, 'old');

  h.socket.onmessage({ data: JSON.stringify({ type: 'connection.established' }) });
  h.requests[1].resolve({ deliveries: [] });
  h.offerRequests[1].resolve({ offers: [{ offerId: 'current', deliveryId: 'current-delivery' }] });
  await tick();
  assert.deepEqual(h.offerSnapshots.at(-1), [{ offerId: 'current', deliveryId: 'current-delivery' }]);

  h.socket.onmessage({ data: JSON.stringify({ eventType: 'OfferSentToPartner' }) });
  h.requests[2].resolve({ deliveries: [] });
  h.offerRequests[2].resolve({ offers: [] });
  await tick();
  assert.deepEqual(h.offerSnapshots.at(-1), []);
  h.close();
});
