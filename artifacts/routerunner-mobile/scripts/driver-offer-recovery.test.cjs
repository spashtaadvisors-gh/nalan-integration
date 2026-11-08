const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const ts = require('typescript');

// Exercise the dashboard's actual state and rendered element tree without a
// native runtime. Delivery recovery stays failed for the entire scenario.
function dashboard() {
  const states = [], effects = [], deps = [];
  let cursor = 0, onMessage, onOfferSnapshot, expireOffers, now = Date.now();
  const react = {
    createElement: (type, props, ...children) => ({ type, props: { ...props, children } }),
    useState(value) {
      const id = cursor++;
      if (!(id in states)) states[id] = typeof value === 'function' ? value() : value;
      return [states[id], next => { states[id] = typeof next === 'function' ? next(states[id]) : next; }];
    },
    useRef(value) { return react.useState({ current: value })[0]; },
    useCallback(fn) { return fn; },
    useEffect(fn, values) {
      const id = cursor++;
      if (!deps[id] || values.some((value, i) => deps[id][i] !== value)) effects.push(fn);
      deps[id] = values;
    },
  };
  const ui = new Proxy({}, { get: (_, name) => name });
  const context = {
    exports: {},
    Date: class MockDate extends Date { static now() { return now; } },
    setInterval: callback => { expireOffers = callback; return 1; },
    clearInterval() {},
    require(name) {
      if (name === 'react') return { __esModule: true, ...react, default: react };
      if (name === 'react-native') return {
        Platform: { OS: 'web' }, StyleSheet: { create: value => value },
        Text: 'Text', View: 'View', Pressable: 'Pressable',
      };
      if (name === '@react-native-async-storage/async-storage') return {
        __esModule: true,
        default: { getItem: async () => null, setItem: async () => {} },
      };
      if (name === '@/contexts/AuthContext') return {
        useAuth: () => ({ token: 'token', profile: { userId: 'driver' }, signOut() {} }),
      };
      if (name === '@/hooks/useGatewaySocket') return {
        useGatewaySocket: (_, callback, _onSnapshot, offersCallback) => {
          onMessage = callback;
          onOfferSnapshot = offersCallback;
          return { state: 'connected', recoveryError: '', refresh() {} };
        },
      };
      if (name === '@/constants/colors') return { __esModule: true, default: { light: {} } };
      if (name === 'expo-haptics') return { notificationAsync: async () => {}, NotificationFeedbackType: { Success: 'success' } };
      if (name === '@/services/gateway') return { gatewayApi: {} };
      if (name === 'expo-location') return {};
      return ui;
    },
  };
  const source = fs.readFileSync(path.join(__dirname, '../components/DriverDashboard.tsx'), 'utf8');
  vm.runInNewContext(ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.React },
  }).outputText, context);
  const render = () => {
    cursor = 0;
    const tree = context.exports.DriverDashboard();
    effects.splice(0).forEach(fn => fn());
    return JSON.stringify(tree);
  };
  render();
  return { render, incoming: () => onMessage({
    eventType: 'OfferSentToPartner', offerId: 'live-offer', deliveryId: 'delivery',
  }), reconcile: offers => onOfferSnapshot(offers),
  expiresAt: offset => new Date(now + offset).toISOString(),
  advance: offset => { now += offset; expireOffers(); } };
}
const tick = () => new Promise(resolve => setImmediate(resolve));

test('incoming offer renders before recovery completes', async () => {
  const h = dashboard();
  h.incoming();
  assert.match(h.render(), /Accept offer/);
  assert.doesNotMatch(h.render(), /Loading current offers/);
});

test('offer snapshot replaces live offers and excludes expired offers', () => {
  const h = dashboard();
  h.incoming();
  h.reconcile([
    { offerId: 'current-offer', deliveryId: 'current-delivery', expiresAt: '2099-01-01T00:00:00Z' },
    { offerId: 'expired-offer', deliveryId: 'expired-delivery', expiresAt: '2000-01-01T00:00:00Z' },
  ]);
  const rendered = h.render();
  assert.match(rendered, /current-offer/);
  assert.doesNotMatch(rendered, /live-offer/);
  assert.doesNotMatch(rendered, /expired-offer/);
  assert.doesNotMatch(rendered, /Loading current offers/);
});

test('empty offer snapshot removes offers accepted while offline', () => {
  const h = dashboard();
  h.incoming();
  h.reconcile([]);
  const rendered = h.render();
  assert.doesNotMatch(rendered, /live-offer/);
  assert.match(rendered, /No new offers/);
});

test('offer disappears when its expiration passes without another snapshot', () => {
  const h = dashboard();
  h.reconcile([
    { offerId: 'expiring-offer', deliveryId: 'delivery', expiresAt: h.expiresAt(100) },
  ]);
  assert.match(h.render(), /expiring-offer/);
  h.advance(101);
  assert.doesNotMatch(h.render(), /expiring-offer/);
});
