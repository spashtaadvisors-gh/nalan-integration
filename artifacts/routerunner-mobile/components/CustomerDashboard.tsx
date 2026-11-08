import { Ionicons } from '@expo/vector-icons';
import * as Haptics from 'expo-haptics';
import * as Location from 'expo-location';
import React, { useCallback, useEffect, useRef, useState } from 'react';
import { KeyboardAwareScrollViewCompat } from '@/components/KeyboardAwareScrollViewCompat';
import { BrandMark, Callout, Card, Pill, PrimaryButton, SecondaryButton, TextField } from '@/components/ui';
import { useGatewaySocket, SocketMessage } from '@/hooks/useGatewaySocket';
import { DeliveryRequest, DeliverySnapshot, DeliveryStop, gatewayApi } from '@/services/gateway';
import { useAuth } from '@/contexts/AuthContext';
import colors from '@/constants/colors';
import {
  ActivityIndicator,
  Pressable,
  Platform,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

const palette = colors.light;
type Screen = 'new' | 'history';
interface DeliveryRecord {
  id: string;
  status: string;
  createdAt: string;
  pickup: DeliveryStop;
  dropoff: DeliveryStop;
}
type StopDraft = {
  contactName: string;
  contactPhone: string;
  line1: string;
  line2: string;
  city: string;
  state: string;
  postalCode: string;
  country: string;
  latitude: string;
  longitude: string;
};

const blankStop = (name = '', phone = ''): StopDraft => ({
  contactName: name, contactPhone: phone, line1: '', line2: '', city: '',
  state: '', postalCode: '', country: '', latitude: '', longitude: '',
});
const statusNames: Record<string, string> = {
  REQUESTED: 'Requested',
  ASSIGNED: 'Driver assigned',
  PICKED_UP: 'Picked up',
  DELIVERED: 'Delivered',
  CANCELLED: 'Cancelled',
  FAILED: 'Delivery failed',
};
const eventStatuses: Record<string, string> = {
  DeliveryAssigned: 'ASSIGNED',
  ItemPickedUp: 'PICKED_UP',
  PartnerArrivedAtPickup: 'AT_PICKUP',
  PartnerArrivedAtDropoff: 'AT_DROPOFF',
  ItemDelivered: 'DELIVERED',
  DeliveryCancelled: 'CANCELLED',
  DeliveryFailed: 'FAILED',
};

function readText(message: SocketMessage, ...keys: string[]) {
  for (const key of keys) {
    const value = message[key];
    if (typeof value === 'string' && value) return value;
  }
  return '';
}

export function CustomerDashboard() {
  const { token, profile, signOut } = useAuth();
  const [screen, setScreen] = useState<Screen>('new');
  const [records, setRecords] = useState<DeliveryRecord[]>([]);
  const [historyReady, setHistoryReady] = useState(false);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyError, setHistoryError] = useState('');
  const [nextHistoryCursor, setNextHistoryCursor] = useState<string | null>(null);
  const historyRequest = useRef(0);
  const historyLoaded = useRef(false);
  const [pickup, setPickup] = useState(() => blankStop(profile?.displayName, profile?.phone));
  const [dropoff, setDropoff] = useState(() => blankStop());
  const [busy, setBusy] = useState(false);
  const [locating, setLocating] = useState(false);
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');

  const loadHistoryPage = useCallback(async (cursor: string | undefined) => {
    if (!token) return;
    const requestId = ++historyRequest.current;
    setHistoryLoading(true);
    setHistoryError('');
    try {
      const page = await gatewayApi.getDeliveryHistory(token, { cursor, limit: 25 });
      if (historyRequest.current !== requestId) return;
      setRecords((current) => mergeRecords(current, page.deliveries));
      setNextHistoryCursor(page.nextCursor);
      historyLoaded.current = true;
    } catch (value) {
      if (historyRequest.current !== requestId) return;
      setHistoryError(value instanceof Error ? value.message : 'Could not load delivery history.');
    } finally {
      if (historyRequest.current === requestId) {
        setHistoryReady(true);
        setHistoryLoading(false);
      }
    }
  }, [token]);

  useEffect(() => {
    historyRequest.current += 1;
    historyLoaded.current = false;
    setRecords([]);
    setHistoryReady(false);
    setHistoryError('');
    setNextHistoryCursor(null);
    void loadHistoryPage(undefined);
  }, [loadHistoryPage, profile?.userId]);

  const onSocketMessage = useCallback((message: SocketMessage) => {
    const type = readText(message, 'eventType', 'type');
    const id = readText(message, 'delivery_id', 'deliveryId');
    const status = eventStatuses[type] ??
      (type === 'delivery.milestone.updated' ? readText(message, 'status') : '');
    if (!id || !status) return;
    setRecords((current) => {
      return current.map((record) => record.id === id ? { ...record, status } : record);
    });
  }, []);

  const onSnapshot = useCallback((deliveries: DeliverySnapshot[]) => {
    const activeRecords = deliveries.map((delivery) => ({
      ...delivery,
      status: delivery.status === 'ASSIGNED' && delivery.arrivedPickup ? 'AT_PICKUP'
        : delivery.status === 'PICKED_UP' && delivery.arrivedDropoff ? 'AT_DROPOFF' : delivery.status,
    }));
    setRecords((current) => mergeRecords(current, activeRecords));
    if (historyLoaded.current) void loadHistoryPage(undefined);
  }, [loadHistoryPage]);
  const socket = useGatewaySocket(token, onSocketMessage, onSnapshot);

  const getCurrentPosition = async () => {
    setLocating(true);
    setError('');
    try {
      let latitude: number;
      let longitude: number;
      if (Platform.OS === 'web') {
        if (!navigator.geolocation) throw new Error('Location access is not available in this browser.');
        const result = await new Promise<GeolocationPosition>((resolve, reject) =>
          navigator.geolocation.getCurrentPosition(resolve, reject, { enableHighAccuracy: true, timeout: 15000 }),
        );
        latitude = result.coords.latitude;
        longitude = result.coords.longitude;
      } else {
        const permission = await Location.requestForegroundPermissionsAsync();
        if (permission.status !== 'granted') throw new Error('Allow location access to use your pickup position.');
        const result = await Location.getCurrentPositionAsync({ accuracy: Location.Accuracy.Balanced });
        latitude = result.coords.latitude;
        longitude = result.coords.longitude;
      }
      setPickup((current) => ({ ...current, latitude: String(latitude), longitude: String(longitude) }));
    } catch (value) {
      const message = value instanceof Error ? value.message : 'Could not get your current location.';
      setError(message);
    } finally {
      setLocating(false);
    }
  };

  const submitDelivery = async () => {
    if (!token) return;
    setError('');
    setSuccess('');
    const payload = toRequest(pickup, dropoff);
    if (!payload) {
      setError('Complete both contact details, addresses, and valid map coordinates before placing the order.');
      return;
    }
    setBusy(true);
    try {
      const response = await gatewayApi.createDelivery(token, payload);
      socket.refresh();
      if (!response.delivery_id) throw new Error('The gateway did not return a delivery ID.');
      const record: DeliveryRecord = {
        id: response.delivery_id,
        status: response.status || 'REQUESTED',
        createdAt: new Date().toISOString(),
        pickup: payload.pickup,
        dropoff: payload.dropoff,
      };
      setRecords((current) => mergeRecords(current, [record]));
      void loadHistoryPage(undefined);
      setSuccess(`Delivery ${shortId(record.id)} was created.`);
      setScreen('history');
      await Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success);
    } catch (value) {
      setError(value instanceof Error ? value.message : 'Could not place this delivery.');
    } finally {
      setBusy(false);
    }
  };

  const updateStop = (which: 'pickup' | 'dropoff', key: keyof StopDraft, value: string) => {
    const setter = which === 'pickup' ? setPickup : setDropoff;
    setter((current) => ({ ...current, [key]: value }));
  };

  return (
    <SafeAreaView style={styles.page} edges={['top', 'left', 'right']}>
      <KeyboardAwareScrollViewCompat contentContainerStyle={styles.content} style={{ flex: 1 }}>
        <View style={styles.header}>
          <View style={styles.brandLockup}><BrandMark size={42} /><View><Text style={styles.brand}>RouteRunner</Text><Text style={styles.roleLabel}>CUSTOMER</Text></View></View>
          <Pressable accessibilityRole="button" accessibilityLabel="Sign out" onPress={() => void signOut()} style={styles.iconButton}>
            <Ionicons name="log-out-outline" size={20} color={palette.foreground} />
          </Pressable>
        </View>

        <View style={styles.welcome}>
          <Text style={styles.eyebrow}>GOOD TO SEE YOU, {profile?.displayName?.split(' ')[0]?.toUpperCase() || 'THERE'}</Text>
          <Text style={styles.pageTitle}>{screen === 'new' ? 'Where to today?' : 'Your deliveries'}</Text>
          <Text style={styles.pageSubtitle}>{screen === 'new' ? 'Share the details. We’ll take it from here.' : 'Follow every handoff from pickup to drop-off.'}</Text>
        </View>

        <View style={styles.switcher}>
          <TabButton active={screen === 'new'} title="New delivery" onPress={() => setScreen('new')} />
          <TabButton active={screen === 'history'} title="My deliveries" onPress={() => setScreen('history')} />
        </View>

        {socket.state === 'reconnecting' || socket.state === 'error' ? (
          <Callout><Text style={styles.calloutText}>Reconnecting to live delivery updates…</Text></Callout>
        ) : null}
        {socket.recoveryError ? <Callout tone="error"><Text style={styles.calloutText}>Delivery status could not be restored. {socket.recoveryError}</Text><SecondaryButton title="Retry recovery" onPress={socket.refresh} /></Callout> : null}

        {screen === 'new' ? (
          <View style={styles.form}>
            <StopEditor
              title="Pickup"
              subtitle="Where the driver should collect the order"
              value={pickup}
              onChange={(key, value) => updateStop('pickup', key, value)}
              onUseLocation={getCurrentPosition}
              locating={locating}
            />
            <StopEditor
              title="Drop-off"
              subtitle="Where the order should be delivered"
              value={dropoff}
              onChange={(key, value) => updateStop('dropoff', key, value)}
            />
            {error ? <Callout tone="error"><Text style={styles.calloutText}>{error}</Text></Callout> : null}
            <PrimaryButton title="Place delivery order" onPress={() => void submitDelivery()} loading={busy} icon="arrow-forward" />
            <Text style={styles.formHint}>You’ll see the request status as soon as the gateway confirms it.</Text>
          </View>
        ) : (
          <View style={styles.history}>
            {success ? <Callout tone="success"><Text style={styles.calloutText}>{success}</Text></Callout> : null}
            {historyError ? <Callout tone="error"><Text style={styles.calloutText}>{historyError}</Text><SecondaryButton title="Retry history" onPress={() => void loadHistoryPage(undefined)} /></Callout> : null}
            {!historyReady ? <ActivityIndicator color={palette.primary} style={{ marginTop: 24 }} /> : records.length === 0 ? (
              <Card style={styles.emptyCard}>
                <View style={styles.emptyIcon}><Ionicons name="cube-outline" size={26} color={palette.primary} /></View>
                <Text style={styles.emptyTitle}>No deliveries yet</Text>
                <Text style={styles.emptyCopy}>Your real orders will appear here after you place one.</Text>
                <SecondaryButton title="Place a delivery" onPress={() => setScreen('new')} icon="add" />
              </Card>
            ) : records.map((record) => (
              <Card key={record.id} style={styles.deliveryCard}>
                <View style={styles.deliveryTop}>
                  <View>
                    <Text style={styles.smallLabel}>DELIVERY {shortId(record.id)}</Text>
                    <Text style={styles.deliveryTime}>{new Date(record.createdAt).toLocaleString()}</Text>
                  </View>
                  <Pill label={statusNames[record.status] ?? record.status.replaceAll('_', ' ')} tone={record.status === 'DELIVERED' ? 'success' : record.status === 'CANCELLED' || record.status === 'FAILED' ? 'danger' : 'warning'} />
                </View>
                <AddressRow icon="radio-button-on-outline" label="PICKUP" stop={record.pickup} />
                <AddressRow icon="location-outline" label="DROP-OFF" stop={record.dropoff} last />
              </Card>
            ))}
            {historyReady && records.length > 0 && nextHistoryCursor ? (
              <SecondaryButton
                title={historyLoading ? 'Loading history…' : 'Load older deliveries'}
                onPress={() => {
                  if (!historyLoading) void loadHistoryPage(nextHistoryCursor);
                }}
              />
            ) : null}
          </View>
        )}
      </KeyboardAwareScrollViewCompat>
    </SafeAreaView>
  );
}

function StopEditor({
  title,
  subtitle,
  value,
  onChange,
  onUseLocation,
  locating = false,
}: {
  title: string;
  subtitle: string;
  value: StopDraft;
  onChange(key: keyof StopDraft, value: string): void;
  onUseLocation?: () => void;
  locating?: boolean;
}) {
  return (
    <Card style={styles.stopCard}>
      <View style={styles.stopTitleRow}>
        <View style={styles.stopIcon}><Ionicons name={title === 'Pickup' ? 'radio-button-on-outline' : 'location-outline'} size={18} color={palette.primary} /></View>
        <View style={{ flex: 1 }}><Text style={styles.stopTitle}>{title}</Text><Text style={styles.stopSubtitle}>{subtitle}</Text></View>
      </View>
      <TextField label="Contact name" value={value.contactName} onChangeText={(text) => onChange('contactName', text)} placeholder="Name at this address" autoCapitalize="words" />
      <TextField label="Contact phone" value={value.contactPhone} onChangeText={(text) => onChange('contactPhone', text)} placeholder="+14155550100" keyboardType="phone-pad" autoCapitalize="none" />
      <TextField label="Street address" value={value.line1} onChangeText={(text) => onChange('line1', text)} placeholder="Street and number" autoCapitalize="words" />
      <TextField label="Apartment or suite (optional)" value={value.line2} onChangeText={(text) => onChange('line2', text)} placeholder="Unit, floor, or suite" autoCapitalize="words" />
      <View style={styles.fieldRow}>
        <View style={{ flex: 1.25 }}><TextField label="City" value={value.city} onChangeText={(text) => onChange('city', text)} placeholder="City" autoCapitalize="words" /></View>
        <View style={{ flex: 0.8 }}><TextField label="State (optional)" value={value.state} onChangeText={(text) => onChange('state', text)} placeholder="State" autoCapitalize="words" /></View>
      </View>
      <View style={styles.fieldRow}>
        <View style={{ flex: 1 }}><TextField label="Postal code" value={value.postalCode} onChangeText={(text) => onChange('postalCode', text)} placeholder="Postal code" autoCapitalize="characters" /></View>
        <View style={{ flex: 1 }}><TextField label="Country code" value={value.country} onChangeText={(text) => onChange('country', text)} placeholder="US" autoCapitalize="characters" /></View>
      </View>
      {onUseLocation ? (
        <SecondaryButton title={locating ? 'Getting location…' : 'Use my current location'} onPress={onUseLocation} icon="navigate-outline" />
      ) : null}
      <View style={styles.fieldRow}>
        <View style={{ flex: 1 }}><TextField label="Latitude" value={value.latitude} onChangeText={(text) => onChange('latitude', text)} placeholder="37.7749" keyboardType="decimal-pad" /></View>
        <View style={{ flex: 1 }}><TextField label="Longitude" value={value.longitude} onChangeText={(text) => onChange('longitude', text)} placeholder="-122.4194" keyboardType="decimal-pad" /></View>
      </View>
    </Card>
  );
}

function TabButton({ active, title, onPress }: { active: boolean; title: string; onPress: () => void }) {
  return (
    <Pressable accessibilityRole="tab" accessibilityState={{ selected: active }} onPress={onPress} style={[styles.tab, active && styles.activeTab]}>
      <Text style={[styles.tabText, active && styles.activeTabText]}>{title}</Text>
    </Pressable>
  );
}

function AddressRow({ icon, label, stop, last = false }: { icon: 'radio-button-on-outline' | 'location-outline'; label: string; stop: DeliveryStop; last?: boolean }) {
  return (
    <View style={styles.addressRow}>
      <View style={styles.addressTimeline}><Ionicons name={icon} size={16} color={palette.primary} />{!last ? <View style={styles.timelineLine} /> : null}</View>
      <View style={{ flex: 1 }}><Text style={styles.smallLabel}>{label}</Text><Text style={styles.addressText}>{stop.address.line1}, {stop.address.city}</Text><Text style={styles.addressContact}>{stop.contactName} · {stop.contactPhone}</Text></View>
    </View>
  );
}

function toRequest(pickup: StopDraft, dropoff: StopDraft): DeliveryRequest | null {
  const build = (stop: StopDraft): DeliveryStop | null => {
    const latitude = Number(stop.latitude);
    const longitude = Number(stop.longitude);
    if (
      !stop.contactName.trim() || !/^\+[1-9]\d{7,14}$/.test(stop.contactPhone.trim()) ||
      !stop.line1.trim() || !stop.city.trim() || !stop.postalCode.trim() || !stop.country.trim() ||
      !Number.isFinite(latitude) || latitude < -90 || latitude > 90 ||
      !Number.isFinite(longitude) || longitude < -180 || longitude > 180
    ) return null;
    return {
      contactName: stop.contactName.trim(),
      contactPhone: stop.contactPhone.trim(),
      address: {
        line1: stop.line1.trim(),
        ...(stop.line2.trim() ? { line2: stop.line2.trim() } : {}),
        city: stop.city.trim(),
        ...(stop.state.trim() ? { state: stop.state.trim() } : {}),
        postalCode: stop.postalCode.trim(),
        country: stop.country.trim().toUpperCase(),
        latitude,
        longitude,
      },
    };
  };
  const pickupValue = build(pickup);
  const dropoffValue = build(dropoff);
  return pickupValue && dropoffValue ? { pickup: pickupValue, dropoff: dropoffValue } : null;
}

function shortId(value: string) {
  return value.length > 12 ? `${value.slice(0, 8)}…${value.slice(-3)}` : value;
}

function mergeRecords(current: DeliveryRecord[], incoming: DeliveryRecord[]) {
  const recordsById = new Map(current.map((record) => [record.id, record]));
  for (const record of incoming) recordsById.set(record.id, record);
  return [...recordsById.values()].sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
}

const styles = StyleSheet.create({
  page: { backgroundColor: palette.background, flex: 1 },
  content: { paddingBottom: 30, paddingHorizontal: 20 },
  header: { alignItems: 'center', flexDirection: 'row', justifyContent: 'space-between', paddingTop: 14 },
  brandLockup: { alignItems: 'center', flexDirection: 'row', gap: 10 },
  brand: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 16 },
  roleLabel: { color: palette.mutedForeground, fontFamily: 'Inter_700Bold', fontSize: 9, letterSpacing: 1.2, marginTop: 3 },
  iconButton: { alignItems: 'center', backgroundColor: '#FFFFFF', borderColor: palette.border, borderRadius: 13, borderWidth: 1, height: 42, justifyContent: 'center', width: 42 },
  welcome: { paddingTop: 27 },
  eyebrow: { color: '#A36524', fontFamily: 'Inter_700Bold', fontSize: 10, letterSpacing: 1.5 },
  pageTitle: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 27, letterSpacing: -0.8, marginTop: 7 },
  pageSubtitle: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 14, marginTop: 5 },
  switcher: { backgroundColor: '#EAE7E0', borderRadius: 14, flexDirection: 'row', marginTop: 21, padding: 4 },
  tab: { alignItems: 'center', borderRadius: 11, flex: 1, minHeight: 40, justifyContent: 'center' },
  activeTab: { backgroundColor: '#FFFFFF', shadowColor: '#10263B', shadowOpacity: 0.07, shadowRadius: 5, shadowOffset: { width: 0, height: 2 } },
  tabText: { color: palette.mutedForeground, fontFamily: 'Inter_600SemiBold', fontSize: 13 },
  activeTabText: { color: palette.foreground },
  form: { gap: 13, paddingTop: 17 },
  stopCard: { padding: 15 },
  stopTitleRow: { alignItems: 'center', flexDirection: 'row', gap: 11, marginBottom: 17 },
  stopIcon: { alignItems: 'center', backgroundColor: palette.accent, borderRadius: 12, height: 38, justifyContent: 'center', width: 38 },
  stopTitle: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 16 },
  stopSubtitle: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 11, marginTop: 3 },
  fieldRow: { flexDirection: 'row', gap: 10 },
  calloutText: { color: palette.foreground, fontFamily: 'Inter_500Medium', fontSize: 13, lineHeight: 19 },
  formHint: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 11, lineHeight: 16, textAlign: 'center' },
  history: { paddingTop: 16 },
  emptyCard: { alignItems: 'center', marginTop: 9, paddingVertical: 30 },
  emptyIcon: { alignItems: 'center', backgroundColor: palette.accent, borderRadius: 18, height: 52, justifyContent: 'center', width: 52 },
  emptyTitle: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 17, marginTop: 15 },
  emptyCopy: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 13, lineHeight: 19, marginBottom: 18, marginTop: 6, maxWidth: 250, textAlign: 'center' },
  deliveryCard: { marginBottom: 12, padding: 15 },
  deliveryTop: { alignItems: 'flex-start', flexDirection: 'row', justifyContent: 'space-between', marginBottom: 16 },
  smallLabel: { color: palette.mutedForeground, fontFamily: 'Inter_700Bold', fontSize: 9, letterSpacing: 1.2 },
  deliveryTime: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 11, marginTop: 5 },
  addressRow: { flexDirection: 'row', gap: 11, minHeight: 60 },
  addressTimeline: { alignItems: 'center', width: 18 },
  timelineLine: { backgroundColor: palette.border, flex: 1, marginVertical: 4, width: 1 },
  addressText: { color: palette.foreground, fontFamily: 'Inter_600SemiBold', fontSize: 13, marginTop: 4 },
  addressContact: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 11, marginTop: 4 },
});
