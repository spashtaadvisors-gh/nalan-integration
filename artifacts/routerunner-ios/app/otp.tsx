import React, { useState } from 'react';
import { View, StyleSheet, KeyboardAvoidingView, Platform } from 'react-native';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { useAuth } from '@/components/AuthContext';
import { useColors } from '@/hooks/useColors';
import { Typography } from '@/components/Typography';
import { Input } from '@/components/Input';
import { Button } from '@/components/Button';
import { useMobileAuthVerify, useMobileAuthStart } from '@workspace/api-client-react';

export default function OtpScreen() {
  const { phone } = useLocalSearchParams<{ phone: string }>();
  const [code, setCode] = useState('');
  const [error, setError] = useState('');
  const { deviceId, setToken } = useAuth();
  const colors = useColors();
  const router = useRouter();

  const authVerify = useMobileAuthVerify();
  const authStart = useMobileAuthStart();

  const handleVerify = () => {
    setError('');
    if (!code || code.length < 6) {
      setError('Please enter the 6-digit code');
      return;
    }

    authVerify.mutate(
      { data: { phone, deviceId, code } },
      {
        onSuccess: async (res) => {
          await setToken(res.token);
          if (res.needsRegistration) {
            router.replace('/register');
          } else {
            router.replace('/(tabs)/deliveries');
          }
        },
        onError: () => {
          setError('Invalid code. Please try again.');
        },
      }
    );
  };

  const handleResend = () => {
    authStart.mutate({ data: { phone, deviceId } });
  };

  return (
    <View style={[styles.container, { backgroundColor: colors.background }]}>
      <KeyboardAvoidingView
        style={styles.keyboardView}
        behavior={Platform.OS === 'ios' ? 'padding' : undefined}
      >
        <View style={styles.content}>
          <View style={styles.header}>
            <Typography variant="h2" style={styles.title}>Check your phone</Typography>
            <Typography variant="body" color={colors.mutedForeground} style={styles.subtitle}>
              We sent a 6-digit code to {phone}
            </Typography>
          </View>

          <View style={[styles.form, { backgroundColor: colors.card, borderColor: colors.border }]}>
            <Input
              label="Verification Code"
              placeholder="000000"
              value={code}
              onChangeText={setCode}
              keyboardType="number-pad"
              maxLength={6}
              error={error}
              testID="input-otp"
            />
            
            <Button
              title="Verify Code"
              onPress={handleVerify}
              isLoading={authVerify.isPending}
              style={styles.button}
              testID="btn-verify-otp"
            />

            <Button
              title="Resend Code"
              variant="ghost"
              onPress={handleResend}
              isLoading={authStart.isPending}
              style={styles.resendButton}
              testID="btn-resend-otp"
            />
          </View>
        </View>
      </KeyboardAvoidingView>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
  },
  keyboardView: {
    flex: 1,
  },
  content: {
    flex: 1,
    justifyContent: 'center',
    padding: 24,
  },
  header: {
    alignItems: 'center',
    marginBottom: 48,
  },
  title: {
    marginBottom: 8,
  },
  subtitle: {
    textAlign: 'center',
  },
  form: {
    padding: 24,
    borderRadius: 24,
    borderWidth: 1,
    shadowColor: '#000',
    shadowOffset: { width: 0, height: 2 },
    shadowOpacity: 0.05,
    shadowRadius: 8,
    elevation: 2,
  },
  button: {
    marginTop: 8,
  },
  resendButton: {
    marginTop: 16,
  }
});
