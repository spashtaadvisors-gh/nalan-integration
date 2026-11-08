import AsyncStorage from '@react-native-async-storage/async-storage';
import { Ionicons } from '@expo/vector-icons';
import * as Haptics from 'expo-haptics';
import * as Location from 'expo-location';
import React, { useCallback, useEffect, useRef, useState } from 'react';
import { BrandMark, Callout, Card, Pill, PrimaryButton, SecondaryButton } from '@/components/ui';
import { useGatewaySocket, SocketMessage } from '@/hooks/useGatewaySocket';
import { DeliverySnapshot, gatewayApi, OfferSnapshot } from '@/services/gateway';
import { useAuth } from '@/contexts/AuthContext';
import colors from '@/constants/colors';
import { Platform, Pressable, StyleSheet, Text, View } from 'react-native';
import { KeyboardAwareScrollViewCompat } from '@/components/KeyboardAwareScrollViewCompat';
import { SafeAreaView } from 'react-native-safe-area-context';
import { DriverAvailability } from '@/components/DriverAvailability';

const palette = colors.light;
interface OfferRecord {
  offerId: string;
  deliveryId: string;
  expiresAt?: string;
}
interface ActiveDelivery {
  id: string;
  status: string;
  arrivedPickup?: boolean;
  arrivedDropoff?: boolean;
}

type Milestone = 'delivery.arrived_pickup' | 'delivery.pickedup' | 'delivery.arrived_dropoff' | 'delivery.delivered';

function nextMilestone(delivery: ActiveDelivery): { type: Milestone; title: string } | null {
  if (delivery.status === 'ASSIGNED') return delivery.arrivedPickup
    ? { type: 'delivery.pickedup', title: 'Confirm pickup' }
    : { type: 'delivery.arrived_pickup', title: 'Arrived at pickup' };
  if (delivery.status === 'PICKED_UP') return delivery.arrivedDropoff
    ? { type: 'delivery.delivered', title: 'Confirm delivery' }
    : { type: 'delivery.arrived_dropoff', title: 'Arrived at dropoff' };
  return null;
}

function messageText(message: SocketMessage, ...keys: string[]) {
  for (const key of keys) {
    const value = message[key];
    if (typeof value === 'string' && value) return value;
  }
  return '';
}

function isOfferCurrent(offer: OfferRecord) {
  return !offer.expiresAt || Date.parse(offer.expiresAt) > Date.now();
}

function isTerminalDeliveryStatus(status: string) {
  return ['DELIVERED', 'CANCELLED', 'FAILED'].includes(status.toUpperCase());
}

export function DriverDashboard() {
  const { token, profile, signOut } = useAuth();
  const [tab, setTab] = useState<'offers' | 'active'>('offers');
  const [offers, setOffers] = useState<OfferRecord[]>([]);
  const [activeDeliveries, setActiveDeliveries] = useState<ActiveDelivery[]>([]);
  const [recordsReady, setRecordsReady] = useState(false);
  const [offersReady, setOffersReady] = useState(false);
  const [accepting, setAccepting] = useState('');
  const [working, setWorking] = useState('');
  const [error, setError] = useState('');
  const [locationSharing, setLocationSharing] = useState(false);
  const [locationMessage, setLocationMessage] = useState('');
  const locationSubscription = useRef<Location.LocationSubscription | null>(null);
  const webWatchId = useRef<number | null>(null);

  const persistActive = useCallback((next: ActiveDelivery[]) => {
    setActiveDeliveries(next);
    if (profile?.userId) void AsyncStorage.setItem(`routerunner.active.${profile.userId}`, JSON.stringify(next));
  }, [profile?.userId]);

  useEffect(() => {
    setActiveDeliveries([]);
    setOffers([]);
    setRecordsReady(false);
    setOffersReady(false);
  }, [profile?.userId]);

  useEffect(() => {
    const timer = setInterval(() => {
      setOffers((current) => {
        const next = current.filter(isOfferCurrent);
        return next.length === current.length ? current : next;
      });
    }, 1000);
    return () => clearInterval(timer);
  }, []);

  const onSocketMessage = useCallback((message: SocketMessage) => {
    const event = messageText(message, 'eventType', 'event_type', 'type');
    if (event === 'OfferSentToPartner' || event === 'offer.sent') {
      const offerId = messageText(message, 'offerId', 'offer_id');
      const deliveryId = messageText(message, 'deliveryId', 'delivery_id');
      if (!offerId || !deliveryId) return;
      setOffersReady(true);
      setOffers((current) => {
        const offer = { offerId, deliveryId, expiresAt: messageText(message, 'expiresAt', 'expires_at') || undefined };
        return isOfferCurrent(offer)
          ? [offer, ...current.filter((item) => item.offerId !== offerId)]
          : current.filter((item) => item.offerId !== offerId);
      });
      void Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success);
      return;
    }
    const deliveryId = messageText(message, 'delivery_id', 'deliveryId');
    const status = event === 'PartnerArrivedAtPickup' ? 'ASSIGNED'
      : event === 'PartnerArrivedAtDropoff' ? 'PICKED_UP'
      : event === 'ItemPickedUp' ? 'PICKED_UP'
      : event === 'ItemDelivered' ? 'DELIVERED'
        : event === 'DeliveryAssigned' ? 'ASSIGNED'
          : event === 'delivery.milestone.updated' ? messageText(message, 'status')
            : '';
    if (!deliveryId || !status) return;
    setActiveDeliveries((current) => {
      const next = isTerminalDeliveryStatus(status)
        ? current.filter((record) => record.id !== deliveryId)
        : current.map((record) => record.id === deliveryId ? {
          ...record, status,
          arrivedPickup: record.arrivedPickup || event === 'PartnerArrivedAtPickup',
          arrivedDropoff: record.arrivedDropoff || event === 'PartnerArrivedAtDropoff',
        } : record);
      if (next.length !== current.length || next.some((record, index) => record !== current[index])) {
        if (profile?.userId) void AsyncStorage.setItem(`routerunner.active.${profile.userId}`, JSON.stringify(next));
      }
      return next;
    });
  }, [profile?.userId]);

  const onSnapshot = useCallback((deliveries: DeliverySnapshot[]) => {
    persistActive(deliveries.filter((delivery) => !isTerminalDeliveryStatus(delivery.status)));
    setRecordsReady(true);
  }, [persistActive]);
  const onOfferSnapshot = useCallback((snapshot: OfferSnapshot[]) => {
    setOffers(snapshot.filter(isOfferCurrent));
    setOffersReady(true);
  }, []);
  const socket = useGatewaySocket(token, onSocketMessage, onSnapshot, onOfferSnapshot);
  useEffect(() => {
    if (socket.recoveryError) setOffersReady(true);
  }, [socket.recoveryError]);

  const stopLocationSharing = useCallback(() => {
    locationSubscription.current?.remove();
    locationSubscription.current = null;
    if (webWatchId.current !== null && typeof navigator !== 'undefined' && navigator.geolocation) {
      navigator.geolocation.clearWatch(webWatchId.current);
      webWatchId.current = null;
    }
    setLocationSharing(false);
    setLocationMessage('Location sharing stopped.');
  }, []);

  const acceptOffer = async (offer: OfferRecord) => {
    if (!token) return;
    if (offer.expiresAt && Date.parse(offer.expiresAt) <= Date.now()) {
      setError('This offer has expired. Wait for a current offer.');
      setOffers((current) => current.filter((item) => item.offerId !== offer.offerId));
      return;
    }
    setAccepting(offer.offerId);
    setError('');
    try {
      const response = await gatewayApi.acceptOffer(token, offer.offerId);
      socket.refresh();
      const deliveryId = response.delivery_id || offer.deliveryId;
      const next = [{ id: deliveryId, status: response.status || 'ASSIGNED' }, ...activeDeliveries.filter((item) => item.id !== deliveryId)];
      persistActive(next);
      setOffers((current) => current.filter((item) => item.offerId !== offer.offerId));
      setTab('active');
      await Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success);
    } catch (value) {
      setError(value instanceof Error ? value.message : 'Could not accept this offer.');
    } finally {
      setAccepting('');
    }
  };

  const updateMilestone = async (delivery: ActiveDelivery, type: Milestone) => {
    setWorking(`${delivery.id}:${type}`);
    setError('');
    try {
      const response = await socket.sendCommand(
        { type, delivery_id: delivery.id },
        (message) => message.type === 'delivery.milestone.updated' && message.delivery_id === delivery.id,
      );
      const status = messageText(response, 'status');
      if (!status) throw new Error('The gateway did not confirm the delivery status.');
      persistActive(activeDeliveries.map((record) => record.id === delivery.id ? {
        ...record, status,
        arrivedPickup: record.arrivedPickup || type === 'delivery.arrived_pickup',
        arrivedDropoff: record.arrivedDropoff || type === 'delivery.arrived_dropoff',
      } : record).filter((record) => !isTerminalDeliveryStatus(record.status)));
      if (type === 'delivery.delivered') {
        stopLocationSharing();
      }
      await Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success);
    } catch (value) {
      setError(value instanceof Error ? value.message : 'Could not update this delivery.');
    } finally {
      setWorking('');
      socket.refresh();
    }
  };

  const sendLocation = useCallback(async (latitude: number, longitude: number) => {
    if (!token) return;
    try {
      await gatewayApi.updateLocation(token, latitude, longitude);
      setLocationMessage(`Location shared · ${new Date().toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}`);
    } catch (value) {
      setLocationMessage(value instanceof Error ? value.message : 'Location update failed.');
    }
  }, [token]);

  const startLocationSharing = async () => {
    if (!token) return;
    setError('');
    try {
      if (Platform.OS === 'web') {
        if (!navigator.geolocation) throw new Error('Location sharing is not available in this browser.');
        webWatchId.current = navigator.geolocation.watchPosition(
          (position) => void sendLocation(position.coords.latitude, position.coords.longitude),
          () => setLocationMessage('Location permission was not granted.'),
          { enableHighAccuracy: true, maximumAge: 10000 },
        );
      } else {
        const permission = await Location.requestForegroundPermissionsAsync();
        if (permission.status !== 'granted') throw new Error('Allow location access to share your route with dispatch.');
        locationSubscription.current = await Location.watchPositionAsync(
          { accuracy: Location.Accuracy.Balanced, timeInterval: 15000, distanceInterval: 25 },
          (position) => void sendLocation(position.coords.latitude, position.coords.longitude),
        );
      }
      setLocationSharing(true);
      setLocationMessage('Sharing your location while this delivery is active.');
    } catch (value) {
      setError(value instanceof Error ? value.message : 'Could not start location sharing.');
    }
  };

  useEffect(() => () => {
    locationSubscription.current?.remove();
    if (webWatchId.current !== null && typeof navigator !== 'undefined' && navigator.geolocation) {
      navigator.geolocation.clearWatch(webWatchId.current);
    }
  }, []);

  return (
    <SafeAreaView style={styles.page} edges={['top', 'left', 'right']}>
      <KeyboardAwareScrollViewCompat contentContainerStyle={styles.content} style={{ flex: 1 }}>
        <View style={styles.header}>
          <View style={styles.brandLockup}><BrandMark size={42} /><View><Text style={styles.brand}>RouteRunner</Text><Text style={styles.roleLabel}>DRIVER</Text></View></View>
          <Pressable accessibilityRole="button" accessibilityLabel="Sign out" onPress={() => void signOut()} style={styles.iconButton}>
            <Ionicons name="log-out-outline" size={20} color={palette.foreground} />
          </Pressable>
        </View>

        <View style={styles.welcome}>
          <Text style={styles.eyebrow}>DRIVER WORKSPACE</Text>
          <Text style={styles.pageTitle}>Ready when you are.</Text>
          <Text style={styles.pageSubtitle}>Offers are sent by dispatch in real time.</Text>
          {token && profile?.userId ? <DriverAvailability key={profile.userId} token={token} userId={profile.userId} connectionState={socket.state} /> : null}
          <SecondaryButton title={locationSharing ? 'Stop sharing location' : 'Share location for matching'} onPress={() => locationSharing ? stopLocationSharing() : void startLocationSharing()} />
        </View>

        <View style={styles.connectionRow}>
          <View style={[styles.connectionDot, socket.state === 'connected' && styles.connectionOnline]} />
          <Text style={styles.connectionText}>
            {socket.state === 'connected' ? 'Live connection active' :
              socket.state === 'unsupported' ? 'Open the native app for live offers' :
                socket.state === 'reconnecting' ? 'Reconnecting to dispatch…' : 'Connecting to dispatch…'}
          </Text>
          {socket.state === 'connected' ? <Pill label="LIVE" tone="success" /> : null}
        </View>

        <View style={styles.switcher}>
          <DriverTab active={tab === 'offers'} title={`Offers${offers.length ? ` · ${offers.length}` : ''}`} onPress={() => setTab('offers')} />
          <DriverTab active={tab === 'active'} title={`Active${activeDeliveries.length ? ` · ${activeDeliveries.length}` : ''}`} onPress={() => setTab('active')} />
        </View>

        {error ? <Callout tone="error"><Text style={styles.calloutText}>{error}</Text></Callout> : null}
        {socket.socketError ? <Callout><Text style={styles.calloutText}>{socket.socketError}</Text></Callout> : null}
        {socket.recoveryError ? <Callout tone="error"><Text style={styles.calloutText}>Driver data could not be restored. {socket.recoveryError}</Text><SecondaryButton title="Retry recovery" onPress={socket.refresh} /></Callout> : null}

        {tab === 'offers' ? (
          <View style={styles.list}>
            {!offersReady ? <Text style={styles.emptyCopy}>Loading current offers…</Text> : offers.length === 0 ? (
              <Card style={styles.emptyCard}>
                <View style={styles.emptyIcon}><Ionicons name="radio-outline" size={25} color={palette.primary} /></View>
                <Text style={styles.emptyTitle}>No new offers</Text>
                <Text style={styles.emptyCopy}>This screen will show genuine offers sent to your driver account. Keep the app open while connected.</Text>
              </Card>
            ) : offers.map((offer) => (
              <Card key={offer.offerId} style={styles.offerCard}>
                <View style={styles.offerTop}>
                  <View style={styles.offerIcon}><Ionicons name="cube-outline" size={20} color={palette.primary} /></View>
                  <View style={{ flex: 1 }}>
                    <Text style={styles.offerTitle}>Delivery offer</Text>
                    <Text style={styles.offerId}>Offer {shortId(offer.offerId)}</Text>
                  </View>
                  <Pill label="NEW" tone="warning" />
                </View>
                <View style={styles.offerDetail}><Text style={styles.detailLabel}>DELIVERY</Text><Text style={styles.detailValue}>{shortId(offer.deliveryId)}</Text></View>
                {offer.expiresAt ? <Text style={styles.expires}>Offer expires {new Date(offer.expiresAt).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}</Text> : null}
                <PrimaryButton title="Accept offer" onPress={() => void acceptOffer(offer)} loading={accepting === offer.offerId} icon="checkmark" />
              </Card>
            ))}
          </View>
        ) : (
          <View style={styles.list}>
            {!recordsReady ? <Text style={styles.emptyCopy}>Loading deliveries…</Text> : activeDeliveries.length === 0 ? (
              <Card style={styles.emptyCard}>
                <View style={styles.emptyIcon}><Ionicons name="bicycle-outline" size={25} color={palette.primary} /></View>
                <Text style={styles.emptyTitle}>No active deliveries</Text>
                <Text style={styles.emptyCopy}>Accept an offer to see its pickup and delivery steps here.</Text>
                <SecondaryButton title="View offers" onPress={() => setTab('offers')} icon="arrow-back" />
              </Card>
            ) : activeDeliveries.map((delivery) => (
              <Card key={delivery.id} style={styles.activeCard}>
                <View style={styles.activeTop}>
                  <View><Text style={styles.smallLabel}>DELIVERY {shortId(delivery.id)}</Text><Text style={styles.activeTitle}>Delivery progress</Text></View>
                  <Pill label={prettyStatus(delivery.status)} tone={delivery.status === 'DELIVERED' ? 'success' : 'warning'} />
                </View>
                <View style={styles.steps}>
                  <Step label="Offer accepted" complete />
                  <Step label="Picked up" complete={['PICKED_UP', 'DELIVERED'].includes(delivery.status)} />
                  <Step label="Delivered" complete={delivery.status === 'DELIVERED'} last />
                </View>
                {delivery.status !== 'DELIVERED' ? (
                  <>
                    <View style={styles.locationCard}>
                      <View style={styles.locationHead}>
                        <View style={{ flex: 1 }}>
                          <Text style={styles.locationTitle}>Share live location</Text>
                          <Text style={styles.locationCopy}>Send GPS updates while this delivery is active.</Text>
                        </View>
                        <Pressable
                          accessibilityRole="switch"
                          accessibilityState={{ checked: locationSharing }}
                          onPress={() => locationSharing ? stopLocationSharing() : void startLocationSharing()}
                          style={[styles.switch, locationSharing && styles.switchOn]}
                        >
                          <View style={[styles.switchKnob, locationSharing && styles.switchKnobOn]} />
                        </Pressable>
                      </View>
                      {locationMessage ? <Text style={styles.locationStatus}>{locationMessage}</Text> : null}
                    </View>
                    {nextMilestone(delivery) ? (
                      <PrimaryButton
                        title={nextMilestone(delivery)!.title}
                        onPress={() => void updateMilestone(delivery, nextMilestone(delivery)!.type)}
                        loading={working.startsWith(`${delivery.id}:`)}
                        disabled={socket.state !== 'connected' || socket.recovering || !!socket.recoveryError}
                        icon="bag-check-outline"
                      />
                    ) : null}
                    {socket.state !== 'connected' ? <Text style={styles.formHint}>Reconnect to dispatch to send delivery updates.</Text> : null}
                  </>
                ) : (
                  <Callout tone="success"><Text style={styles.calloutText}>Delivery completed and confirmed.</Text></Callout>
                )}
              </Card>
            ))}
          </View>
        )}
      </KeyboardAwareScrollViewCompat>
    </SafeAreaView>
  );

}

function DriverTab({ active, title, onPress }: { active: boolean; title: string; onPress: () => void }) {
  return (
    <Pressable accessibilityRole="tab" accessibilityState={{ selected: active }} onPress={onPress} style={[styles.tab, active && styles.activeTab]}>
      <Text style={[styles.tabText, active && styles.activeTabText]}>{title}</Text>
    </Pressable>
  );
}

function Step({ label, complete, last = false }: { label: string; complete: boolean; last?: boolean }) {
  return (
    <View style={styles.stepRow}>
      <View style={[styles.stepDot, complete && styles.stepDone]}><Ionicons name={complete ? 'checkmark' : 'ellipse'} size={complete ? 11 : 5} color={complete ? '#FFFFFF' : palette.mutedForeground} /></View>
      <Text style={[styles.stepText, complete && styles.stepTextDone]}>{label}</Text>
      {!last ? <View style={[styles.stepLine, complete && styles.stepLineDone]} /> : null}
    </View>
  );
}

function prettyStatus(status: string) {
  return status.replaceAll('_', ' ').toLowerCase().replace(/\b\w/g, (character) => character.toUpperCase());
}

function shortId(value: string) {
  return value.length > 12 ? `${value.slice(0, 8)}…${value.slice(-3)}` : value;
}

const styles = StyleSheet.create({
  page: { backgroundColor: palette.background, flex: 1 },
  content: { flexGrow: 1, paddingHorizontal: 20, paddingBottom: 24 },
  header: { alignItems: 'center', flexDirection: 'row', justifyContent: 'space-between', paddingTop: 14 },
  brandLockup: { alignItems: 'center', flexDirection: 'row', gap: 10 },
  brand: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 16 },
  roleLabel: { color: palette.mutedForeground, fontFamily: 'Inter_700Bold', fontSize: 9, letterSpacing: 1.2, marginTop: 3 },
  iconButton: { alignItems: 'center', backgroundColor: '#FFFFFF', borderColor: palette.border, borderRadius: 13, borderWidth: 1, height: 42, justifyContent: 'center', width: 42 },
  welcome: { paddingTop: 27 },
  eyebrow: { color: '#A36524', fontFamily: 'Inter_700Bold', fontSize: 10, letterSpacing: 1.5 },
  pageTitle: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 27, letterSpacing: -0.8, marginTop: 7 },
  pageSubtitle: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 14, marginTop: 5 },
  connectionRow: { alignItems: 'center', flexDirection: 'row', gap: 8, marginTop: 19 },
  connectionDot: { backgroundColor: '#C7BFB1', borderRadius: 5, height: 9, width: 9 },
  connectionOnline: { backgroundColor: '#2B875C' },
  connectionText: { color: palette.mutedForeground, flex: 1, fontFamily: 'Inter_500Medium', fontSize: 12 },
  switcher: { backgroundColor: '#EAE7E0', borderRadius: 14, flexDirection: 'row', marginTop: 14, padding: 4 },
  tab: { alignItems: 'center', borderRadius: 11, flex: 1, minHeight: 40, justifyContent: 'center' },
  activeTab: { backgroundColor: '#FFFFFF' },
  tabText: { color: palette.mutedForeground, fontFamily: 'Inter_600SemiBold', fontSize: 13 },
  activeTabText: { color: palette.foreground },
  list: { flex: 1, gap: 12, paddingTop: 15 },
  emptyCard: { alignItems: 'center', marginTop: 4, padding: 23 },
  emptyIcon: { alignItems: 'center', backgroundColor: palette.accent, borderRadius: 18, height: 54, justifyContent: 'center', width: 54 },
  emptyTitle: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 17, marginTop: 14 },
  emptyCopy: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 13, lineHeight: 19, marginBottom: 17, marginTop: 6, maxWidth: 270, textAlign: 'center' },
  offerCard: { gap: 13 },
  offerTop: { alignItems: 'center', flexDirection: 'row', gap: 11 },
  offerIcon: { alignItems: 'center', backgroundColor: palette.accent, borderRadius: 13, height: 42, justifyContent: 'center', width: 42 },
  offerTitle: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 15 },
  offerId: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 11, marginTop: 3 },
  offerDetail: { backgroundColor: '#F7F6F2', borderRadius: 12, padding: 12 },
  detailLabel: { color: palette.mutedForeground, fontFamily: 'Inter_700Bold', fontSize: 9, letterSpacing: 1.1 },
  detailValue: { color: palette.foreground, fontFamily: 'Inter_600SemiBold', fontSize: 14, marginTop: 4 },
  expires: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 11 },
  activeCard: { gap: 15 },
  activeTop: { alignItems: 'center', flexDirection: 'row', justifyContent: 'space-between' },
  smallLabel: { color: palette.mutedForeground, fontFamily: 'Inter_700Bold', fontSize: 9, letterSpacing: 1.2 },
  activeTitle: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 16, marginTop: 5 },
  steps: { backgroundColor: '#F7F6F2', borderRadius: 13, flexDirection: 'row', justifyContent: 'space-between', paddingHorizontal: 13, paddingVertical: 15 },
  stepRow: { alignItems: 'center', flex: 1 },
  stepDot: { alignItems: 'center', backgroundColor: '#E1DED7', borderRadius: 10, height: 20, justifyContent: 'center', width: 20 },
  stepDone: { backgroundColor: '#287454' },
  stepText: { color: palette.mutedForeground, fontFamily: 'Inter_500Medium', fontSize: 9, marginTop: 6, textAlign: 'center' },
  stepTextDone: { color: palette.foreground },
  stepLine: { backgroundColor: '#E1DED7', height: 1, left: '60%', position: 'absolute', right: '-40%', top: 9, zIndex: -1 },
  stepLineDone: { backgroundColor: '#71A88B' },
  locationCard: { backgroundColor: '#F7F6F2', borderRadius: 14, padding: 13 },
  locationHead: { alignItems: 'center', flexDirection: 'row', gap: 10 },
  locationTitle: { color: palette.foreground, fontFamily: 'Inter_600SemiBold', fontSize: 13 },
  locationCopy: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 11, lineHeight: 16, marginTop: 3 },
  locationStatus: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 10, marginTop: 8 },
  switch: { backgroundColor: '#D5D2CA', borderRadius: 12, height: 24, justifyContent: 'center', padding: 2, width: 42 },
  switchOn: { backgroundColor: '#287454' },
  switchKnob: { backgroundColor: '#FFFFFF', borderRadius: 10, height: 20, width: 20 },
  switchKnobOn: { alignSelf: 'flex-end' },
  formHint: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 11, textAlign: 'center' },
  calloutText: { color: palette.foreground, fontFamily: 'Inter_500Medium', fontSize: 13, lineHeight: 19 },
});
