import React, { useState } from 'react';
import { Ionicons } from '@expo/vector-icons';
import { KeyboardAwareScrollViewCompat } from '@/components/KeyboardAwareScrollViewCompat';
import { Callout, Card, PrimaryButton, SecondaryButton, TextField } from '@/components/ui';
import { useAuth } from '@/contexts/AuthContext';
import { GatewayError } from '@/services/gateway';
import colors from '@/constants/colors';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

const palette = colors.light;
const phonePattern = /^\+[1-9]\d{7,14}$/;

export function AuthScreen() {
  const { startLogin, verifyLogin, gatewayUrl, updateGatewayUrl } = useAuth();
  const [phone, setPhone] = useState('');
  const [code, setCode] = useState('');
  const [urlDraft, setUrlDraft] = useState(gatewayUrl);
  const [stage, setStage] = useState<'phone' | 'otp'>('phone');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [message, setMessage] = useState('');
  const [debugCode, setDebugCode] = useState('');

  const saveServer = async () => {
    try {
      const saved = await updateGatewayUrl(urlDraft);
      setUrlDraft(saved);
      setMessage('Gateway address saved on this device.');
      setError('');
    } catch (value) {
      setError(value instanceof Error ? value.message : 'Could not save the gateway address.');
    }
  };

  const sendCode = async () => {
    if (!phonePattern.test(phone.trim())) {
      setError('Enter a phone number in international format, such as +14155550100.');
      return;
    }
    setBusy(true);
    setError('');
    setMessage('');
    try {
      const result = await startLogin(phone);
      if (result.next === 'otp') {
        setStage('otp');
        setDebugCode(result.debugCode ?? '');
        setMessage('Enter the verification code sent to your phone.');
      } else {
        setMessage('Signed in. Loading your RouteRunner profile…');
      }
    } catch (value) {
      setError(value instanceof Error ? value.message : 'Could not start sign-in.');
    } finally {
      setBusy(false);
    }
  };

  const confirmCode = async () => {
    if (!/^\d{6}$/.test(code.trim())) {
      setError('Enter the six-digit verification code.');
      return;
    }
    setBusy(true);
    setError('');
    try {
      await verifyLogin(phone, code);
      setMessage('Verified. Loading your RouteRunner profile…');
    } catch (value) {
      setError(value instanceof Error ? value.message : 'Could not verify the code.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <SafeAreaView style={styles.safe} edges={['top', 'left', 'right']}>
      <KeyboardAwareScrollViewCompat
        contentContainerStyle={styles.page}
        style={styles.scroller}
        keyboardShouldPersistTaps="handled"
      >
      <View style={styles.hero}>
        <View style={styles.brandRow}>
          <View style={styles.brandGlyph}><Ionicons name="navigate" size={23} color={palette.primary} /></View>
          <Text style={styles.brandName}>RouteRunner</Text>
        </View>
        <Text style={styles.heroEyebrow}>LOCAL DELIVERY, IN MOTION</Text>
        <Text style={styles.heroTitle}>One app for{'\n'}every handoff.</Text>
        <Text style={styles.heroCopy}>Place a delivery as a customer, or pick up work as a driver.</Text>
        <View style={styles.routeLine}>
          <View style={styles.routeDot} />
          <View style={styles.routeDash} />
          <Ionicons name="location" size={18} color={palette.primary} />
        </View>
      </View>

      <View style={styles.form}>
        <Text style={styles.sectionEyebrow}>{stage === 'phone' ? 'WELCOME' : 'PHONE VERIFICATION'}</Text>
        <Text style={styles.title}>{stage === 'phone' ? 'Sign in to continue' : 'Check your messages'}</Text>
        <Text style={styles.subtitle}>
          {stage === 'phone'
            ? 'Use the phone number connected to your RouteRunner account.'
            : `We sent a six-digit code to ${phone}.`}
        </Text>

        {stage === 'phone' ? (
          <TextField
            label="Phone number"
            value={phone}
            onChangeText={setPhone}
            placeholder="+1 415 555 0100"
            keyboardType="phone-pad"
            autoCapitalize="none"
            autoComplete="tel"
            textContentType="telephoneNumber"
          />
        ) : (
          <>
            <TextField
              label="Verification code"
              value={code}
              onChangeText={setCode}
              placeholder="000000"
              keyboardType="number-pad"
              maxLength={6}
              autoComplete="one-time-code"
              textContentType="oneTimeCode"
            />
            {debugCode ? (
              <Callout>
                <Text style={styles.calloutText}>Development code: <Text style={styles.code}>{debugCode}</Text></Text>
              </Callout>
            ) : null}
          </>
        )}

        {error ? <Callout tone="error"><Text style={styles.calloutText}>{error}</Text></Callout> : null}
        {message ? <Callout tone="success"><Text style={styles.calloutText}>{message}</Text></Callout> : null}

        <PrimaryButton
          title={stage === 'phone' ? 'Continue with phone' : 'Verify and sign in'}
          onPress={stage === 'phone' ? sendCode : confirmCode}
          loading={busy}
          icon={stage === 'phone' ? 'arrow-forward' : 'shield-checkmark'}
        />
        {stage === 'otp' ? (
          <View style={styles.backLink}>
            <SecondaryButton title="Use another number" onPress={() => { setStage('phone'); setCode(''); setError(''); }} />
          </View>
        ) : null}

        <Card style={styles.connectionCard}>
          <View style={styles.connectionTitleRow}>
            <Ionicons name="globe-outline" size={18} color={palette.foreground} />
            <Text style={styles.connectionTitle}>Gateway connection</Text>
          </View>
          <Text style={styles.connectionCopy}>
            Enter the public HTTPS origin for the RouteRunner Go gateway. For browser previews, allow the preview origin in WEBSOCKET_ALLOWED_ORIGINS.
          </Text>
          <TextField
            label="Gateway URL"
            value={urlDraft}
            onChangeText={(value) => { setUrlDraft(value); setMessage(''); }}
            placeholder="https://your-gateway.example.com"
            autoCapitalize="none"
            autoCorrect={false}
            keyboardType="url"
          />
          <SecondaryButton title="Save address" onPress={saveServer} icon="save-outline" />
        </Card>
        <Text style={styles.privacyNote}>Your access token and device identity stay in secure device storage.</Text>
      </View>
      </KeyboardAwareScrollViewCompat>
    </SafeAreaView>
  );
}

export function RegistrationScreen() {
  const { completeRegistration, signOut } = useAuth();
  const [displayName, setDisplayName] = useState('');
  const [role, setRole] = useState<'customer' | 'driver'>('customer');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const submit = async () => {
    if (displayName.trim().length < 2) {
      setError('Enter a name with at least two characters.');
      return;
    }
    setBusy(true);
    setError('');
    try {
      await completeRegistration({ displayName: displayName.trim(), role });
    } catch (value) {
      setError(value instanceof Error ? value.message : 'Could not save your profile.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <SafeAreaView style={styles.safe} edges={['top', 'left', 'right']}>
      <KeyboardAwareScrollViewCompat contentContainerStyle={styles.registerPage} style={styles.scroller}>
      <View style={styles.registerBrand}><View style={styles.brandGlyph}><Ionicons name="navigate" size={22} color={palette.primary} /></View><Text style={styles.brandName}>RouteRunner</Text></View>
      <Text style={styles.sectionEyebrow}>ONE LAST STEP</Text>
      <Text style={styles.title}>Set up your profile</Text>
      <Text style={styles.subtitle}>Choose how you will use RouteRunner. You can contact support to change roles later.</Text>
      <TextField label="Name" value={displayName} onChangeText={setDisplayName} placeholder="Your name" autoCapitalize="words" autoComplete="name" />
      <Text style={styles.label}>I am joining as</Text>
      <View style={styles.roleRow}>
        <RoleChoice title="Customer" detail="Place deliveries" icon="bag-handle-outline" selected={role === 'customer'} onPress={() => setRole('customer')} />
        <RoleChoice title="Driver" detail="Deliver orders" icon="bicycle-outline" selected={role === 'driver'} onPress={() => setRole('driver')} />
      </View>
      {error ? <Callout tone="error"><Text style={styles.calloutText}>{error}</Text></Callout> : null}
      <PrimaryButton title="Save profile" onPress={submit} loading={busy} icon="checkmark" />
      <View style={{ marginTop: 12 }}><SecondaryButton title="Sign out" onPress={() => void signOut()} icon="log-out-outline" /></View>
      </KeyboardAwareScrollViewCompat>
    </SafeAreaView>
  );
}

function RoleChoice({
  title,
  detail,
  icon,
  selected,
  onPress,
}: {
  title: string;
  detail: string;
  icon: 'bag-handle-outline' | 'bicycle-outline';
  selected: boolean;
  onPress: () => void;
}) {
  return (
    <Pressable
      accessibilityRole="radio"
      accessibilityState={{ selected }}
      onPress={onPress}
      style={[styles.roleChoice, selected && styles.roleSelected]}
    >
      <Ionicons name={icon} size={23} color={selected ? palette.primary : palette.mutedForeground} />
      <Text style={styles.roleTitle}>{title}</Text>
      <Text style={styles.roleDetail}>{detail}</Text>
    </Pressable>
  );
}

export function ProfileIssueScreen() {
  const { profileError, refreshProfile, signOut } = useAuth();
  const [busy, setBusy] = useState(false);
  const retry = async () => {
    setBusy(true);
    try { await refreshProfile(); } finally { setBusy(false); }
  };
  return (
    <SafeAreaView style={styles.issuePage} edges={['top', 'left', 'right', 'bottom']}>
      <View style={styles.brandGlyph}><Ionicons name="navigate" size={23} color={palette.primary} /></View>
      <Text style={styles.title}>Could not load your profile</Text>
      <Text style={styles.subtitle}>{profileError?.message ?? 'Check your gateway connection and try again.'}</Text>
      <PrimaryButton title="Try again" onPress={() => void retry()} loading={busy} icon="refresh" />
      <View style={{ marginTop: 12 }}><SecondaryButton title="Sign out" onPress={() => void signOut()} /></View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  safe: { backgroundColor: palette.background, flex: 1 },
  scroller: { backgroundColor: palette.background, flex: 1 },
  page: { flexGrow: 1 },
  hero: { backgroundColor: palette.navy, borderBottomLeftRadius: 28, borderBottomRightRadius: 28, minHeight: 282, paddingHorizontal: 24, paddingTop: 30, paddingBottom: 22 },
  brandRow: { alignItems: 'center', flexDirection: 'row', gap: 10 },
  brandGlyph: { alignItems: 'center', backgroundColor: '#233D53', borderRadius: 14, height: 42, justifyContent: 'center', width: 42 },
  brandName: { color: '#FFFFFF', fontFamily: 'Inter_700Bold', fontSize: 17, letterSpacing: -0.3 },
  heroEyebrow: { color: '#C1CFD9', fontFamily: 'Inter_600SemiBold', fontSize: 10, letterSpacing: 1.8, marginTop: 32 },
  heroTitle: { color: '#FFFFFF', fontFamily: 'Inter_700Bold', fontSize: 34, letterSpacing: -1.2, lineHeight: 40, marginTop: 8 },
  heroCopy: { color: '#D5DFE6', fontFamily: 'Inter_400Regular', fontSize: 14, lineHeight: 21, marginTop: 9, maxWidth: 310 },
  routeLine: { alignItems: 'center', flexDirection: 'row', marginTop: 17, width: 75 },
  routeDot: { backgroundColor: palette.primary, borderRadius: 4, height: 8, width: 8 },
  routeDash: { borderTopColor: '#708699', borderTopWidth: 1, flex: 1, marginHorizontal: 7 },
  form: { paddingHorizontal: 22, paddingTop: 25, paddingBottom: 32 },
  sectionEyebrow: { color: '#A36524', fontFamily: 'Inter_700Bold', fontSize: 10, letterSpacing: 1.7, marginBottom: 7 },
  title: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 25, letterSpacing: -0.6 },
  subtitle: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 14, lineHeight: 21, marginBottom: 20, marginTop: 7 },
  calloutText: { color: palette.foreground, fontFamily: 'Inter_500Medium', fontSize: 13, lineHeight: 19 },
  code: { fontFamily: 'Inter_700Bold', letterSpacing: 1 },
  backLink: { marginTop: 10 },
  connectionCard: { marginTop: 25 },
  connectionTitleRow: { alignItems: 'center', flexDirection: 'row', gap: 8 },
  connectionTitle: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 14 },
  connectionCopy: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 12, lineHeight: 18, marginBottom: 15, marginTop: 8 },
  privacyNote: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 11, lineHeight: 16, marginTop: 16, textAlign: 'center' },
  registerPage: { flexGrow: 1, padding: 22, paddingTop: 30 },
  registerBrand: { alignItems: 'center', flexDirection: 'row', gap: 10, marginBottom: 42 },
  label: { color: palette.foreground, fontFamily: 'Inter_600SemiBold', fontSize: 13, marginBottom: 8 },
  roleRow: { flexDirection: 'row', gap: 11, marginBottom: 18 },
  roleChoice: { alignItems: 'flex-start', backgroundColor: '#FFFFFF', borderColor: palette.border, borderRadius: 16, borderWidth: 1, flex: 1, minHeight: 118, padding: 14 },
  roleSelected: { backgroundColor: '#FFF8EF', borderColor: palette.primary, borderWidth: 2 },
  roleTitle: { color: palette.foreground, fontFamily: 'Inter_700Bold', fontSize: 15, marginTop: 12 },
  roleDetail: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 12, marginTop: 4 },
  issuePage: { backgroundColor: palette.background, flex: 1, justifyContent: 'center', padding: 24 },
});
