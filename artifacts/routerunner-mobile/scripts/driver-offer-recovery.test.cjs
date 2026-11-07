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
  let cursor = 0, onMessage, resolveStorage, rejectStorage;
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
  const storage = new Promise((resolve, reject) => { resolveStorage = resolve; rejectStorage = reject; });
  const ui = new Proxy({}, { get: (_, name) => name });
  const context = {
    exports: {},
    require(name) {
      if (name === 'react') return { __esModule: true, ...react, default: react };
      if (name === 'react-native') return {
        Platform: { OS: 'web' }, StyleSheet: { create: value => value },
        Text: 'Text', View: 'View', Pressable: 'Pressable',
      };
      if (name === '@react-native-async-storage/async-storage') return {
        __esModule: true,
        default: { getItem: () => storage, setItem: async () => {} },
      };
      if (name === '@/contexts/AuthContext') return {
        useAuth: () => ({ token: 'token', profile: { userId: 'driver' }, signOut() {} }),
      };
      if (name === '@/hooks/useGatewaySocket') return {
        useGatewaySocket: (_, callback) => {
          onMessage = callback;
          return { state: 'connected', recoveryError: 'Snapshot unavailable', refresh() {} };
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
  return { render, resolveStorage, rejectStorage, incoming: () => onMessage({
    eventType: 'OfferSentToPartner', offerId: 'live-offer', deliveryId: 'delivery',
  }) };
}
const tick = () => new Promise(resolve => setImmediate(resolve));

test('incoming offer renders while delivery snapshot and storage are unavailable', async () => {
  const h = dashboard();
  h.incoming();
  assert.match(h.render(), /Accept offer/);
  assert.doesNotMatch(h.render(), /Loading saved offers/);
  assert.doesNotMatch(h.render(), /Snapshot unavailable/);
  h.rejectStorage(new Error('Storage unavailable'));
  await tick();
  assert.match(h.render(), /Accept offer/);
});

test('cached offers render independently of failed delivery recovery', async () => {
  const h = dashboard();
  h.resolveStorage(JSON.stringify([{ offerId: 'cached', deliveryId: 'delivery' }]));
  await tick();
  assert.match(h.render(), /Accept offer/);
  assert.doesNotMatch(h.render(), /Loading saved offers/);
});
