import { Ionicons } from '@expo/vector-icons';
import React from 'react';
import {
  ActivityIndicator,
  Image,
  Pressable,
  StyleSheet,
  Text,
  TextInput,
  TextInputProps,
  View,
} from 'react-native';
import colors from '@/constants/colors';

const palette = colors.light;

export function BrandMark({ size = 44 }: { size?: number }) {
  return (
    <Image
      source={require('../assets/images/icon.png')}
      style={{ width: size, height: size, borderRadius: size * 0.24 }}
      accessibilityLabel="RouteRunner"
    />
  );
}

export function TextField({
  label,
  helper,
  ...props
}: TextInputProps & { label: string; helper?: string }) {
  return (
    <View style={styles.fieldWrap}>
      <Text style={styles.label}>{label}</Text>
      <TextInput
        placeholderTextColor={palette.mutedForeground}
        style={[styles.input, props.multiline && styles.multiline]}
        {...props}
      />
      {helper ? <Text style={styles.helper}>{helper}</Text> : null}
    </View>
  );
}

export function PrimaryButton({
  title,
  onPress,
  loading = false,
  disabled = false,
  icon,
}: {
  title: string;
  onPress: () => void;
  loading?: boolean;
  disabled?: boolean;
  icon?: keyof typeof Ionicons.glyphMap;
}) {
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ disabled: disabled || loading, busy: loading }}
      disabled={disabled || loading}
      onPress={onPress}
      style={({ pressed }) => [
        styles.primaryButton,
        (disabled || loading) && styles.buttonDisabled,
        pressed && !disabled && styles.buttonPressed,
      ]}
    >
      {loading ? (
        <ActivityIndicator color={palette.primaryForeground} />
      ) : (
        <>
          {icon ? <Ionicons name={icon} size={19} color={palette.primaryForeground} /> : null}
          <Text style={styles.primaryText}>{title}</Text>
        </>
      )}
    </Pressable>
  );
}

export function SecondaryButton({
  title,
  onPress,
  icon,
}: {
  title: string;
  onPress: () => void;
  icon?: keyof typeof Ionicons.glyphMap;
}) {
  return (
    <Pressable
      accessibilityRole="button"
      onPress={onPress}
      style={({ pressed }) => [styles.secondaryButton, pressed && styles.buttonPressed]}
    >
      {icon ? <Ionicons name={icon} size={18} color={palette.foreground} /> : null}
      <Text style={styles.secondaryText}>{title}</Text>
    </Pressable>
  );
}

export function Card({ children, style }: React.PropsWithChildren<{ style?: object }>) {
  return <View style={[styles.card, style]}>{children}</View>;
}

export function Pill({
  label,
  tone = 'neutral',
}: {
  label: string;
  tone?: 'neutral' | 'success' | 'warning' | 'danger';
}) {
  return (
    <View style={[styles.pill, tone === 'success' && styles.pillSuccess, tone === 'warning' && styles.pillWarning, tone === 'danger' && styles.pillDanger]}>
      <Text style={[styles.pillText, tone === 'success' && styles.pillSuccessText, tone === 'warning' && styles.pillWarningText, tone === 'danger' && styles.pillDangerText]}>
        {label}
      </Text>
    </View>
  );
}

export function Callout({
  children,
  tone = 'info',
}: React.PropsWithChildren<{ tone?: 'info' | 'error' | 'success' }>) {
  return (
    <View style={[styles.callout, tone === 'error' && styles.calloutError, tone === 'success' && styles.calloutSuccess]}>
      {children}
    </View>
  );
}

export function LoadingScreen({ label = 'Connecting securely…' }: { label?: string }) {
  return (
    <View style={styles.loadingScreen}>
      <BrandMark size={58} />
      <ActivityIndicator color={palette.primary} style={{ marginTop: 18 }} />
      <Text style={styles.loadingText}>{label}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  fieldWrap: { marginBottom: 15 },
  label: { color: palette.foreground, fontFamily: 'Inter_600SemiBold', fontSize: 13, marginBottom: 7 },
  input: {
    backgroundColor: '#FFFFFF',
    borderColor: palette.input,
    borderRadius: 12,
    borderWidth: 1,
    color: palette.foreground,
    fontFamily: 'Inter_400Regular',
    fontSize: 15,
    minHeight: 48,
    paddingHorizontal: 14,
  },
  multiline: { minHeight: 86, paddingTop: 12, textAlignVertical: 'top' },
  helper: { color: palette.mutedForeground, fontFamily: 'Inter_400Regular', fontSize: 12, marginTop: 6 },
  primaryButton: {
    alignItems: 'center',
    backgroundColor: palette.primary,
    borderRadius: 14,
    flexDirection: 'row',
    gap: 9,
    justifyContent: 'center',
    minHeight: 52,
    paddingHorizontal: 18,
  },
  primaryText: { color: palette.primaryForeground, fontFamily: 'Inter_700Bold', fontSize: 15 },
  buttonDisabled: { opacity: 0.58 },
  buttonPressed: { opacity: 0.82, transform: [{ scale: 0.99 }] },
  secondaryButton: {
    alignItems: 'center',
    backgroundColor: '#FFFFFF',
    borderColor: palette.border,
    borderRadius: 12,
    borderWidth: 1,
    flexDirection: 'row',
    gap: 8,
    justifyContent: 'center',
    minHeight: 46,
    paddingHorizontal: 14,
  },
  secondaryText: { color: palette.foreground, fontFamily: 'Inter_600SemiBold', fontSize: 14 },
  card: {
    backgroundColor: palette.card,
    borderColor: palette.border,
    borderRadius: 18,
    borderWidth: 1,
    padding: 16,
  },
  pill: { alignSelf: 'flex-start', backgroundColor: palette.secondary, borderRadius: 99, paddingHorizontal: 10, paddingVertical: 5 },
  pillText: { color: palette.secondaryForeground, fontFamily: 'Inter_600SemiBold', fontSize: 11, textTransform: 'uppercase' },
  pillSuccess: { backgroundColor: '#E2F0E8' },
  pillSuccessText: { color: '#246B4D' },
  pillWarning: { backgroundColor: '#F8EBD8' },
  pillWarningText: { color: '#835019' },
  pillDanger: { backgroundColor: '#F8E4E1' },
  pillDangerText: { color: '#A43D36' },
  callout: { backgroundColor: '#EAF0F2', borderRadius: 13, marginVertical: 10, padding: 13 },
  calloutError: { backgroundColor: '#F8E8E5' },
  calloutSuccess: { backgroundColor: '#E4F1E9' },
  loadingScreen: { alignItems: 'center', backgroundColor: palette.background, flex: 1, justifyContent: 'center', padding: 24 },
  loadingText: { color: palette.mutedForeground, fontFamily: 'Inter_500Medium', fontSize: 14, marginTop: 12 },
});
