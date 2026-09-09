import React, { useState } from 'react';
import { View, StyleSheet, KeyboardAvoidingView, Platform, Image } from 'react-native';
import { useRouter } from 'expo-router';
import { useAuth } from '@/components/AuthContext';
import { useColors } from '@/hooks/useColors';
import { Typography } from '@/components/Typography';
import { Input } from '@/components/Input';
import { Button } from '@/components/Button';
import { useMobileAuthStart } from '@workspace/api-client-react';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

export default function LoginScreen() {
  const [phone, setPhone] = useState('');
  const [error, setError] = useState('');
  const { deviceId, setToken } = useAuth();
  const colors = useColors();
  const router = useRouter();
  const insets = useSafeAreaInsets();

  const authStart = useMobileAuthStart();

  const handleStart = () => {
    setError('');
    if (!phone) {
      setError('Please enter your phone number');
      return;
    }

    authStart.mutate(
      { data: { phone, deviceId } },
      {
        onSuccess: async (res) => {
          if (res.next === 'authenticated' && res.token) {
            await setToken(res.token);
            if (res.needsRegistration) {
              router.replace('/register');
            } else {
              router.replace('/(tabs)/deliveries');
            }
          } else {
            router.push({ pathname: '/otp', params: { phone } });
          }
        },
        onError: () => {
          setError('Failed to start authentication. Please try again.');
        },
      }
    );
  };

  return (
    <View style={[styles.container, { backgroundColor: colors.background }]}>
      <KeyboardAvoidingView
        style={styles.keyboardView}
        behavior={Platform.OS === 'ios' ? 'padding' : undefined}
      >
        <View style={styles.content}>
          <View style={styles.header}>
            <View style={[styles.iconContainer, { backgroundColor: colors.primary }]}>
              <Image 
                source={require('../assets/images/icon.png')} 
                style={styles.logo} 
              />
            </View>
            <Typography variant="h1" style={styles.title}>RouteRunner</Typography>
            <Typography variant="body" color={colors.mutedForeground} style={styles.subtitle}>
              Fast, trusted local delivery marketplace
            </Typography>
          </View>

          <View style={[styles.form, { backgroundColor: colors.card, borderColor: colors.border }]}>
            <Input
              label="Phone Number"
              placeholder="+1 (555) 000-0000"
              value={phone}
              onChangeText={setPhone}
              keyboardType="phone-pad"
              error={error}
              autoCapitalize="none"
              autoComplete="tel"
              testID="input-phone"
            />
            
            <Button
              title="Continue"
              onPress={handleStart}
              isLoading={authStart.isPending}
              style={styles.button}
              testID="btn-continue"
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
  iconContainer: {
    width: 72,
    height: 72,
    borderRadius: 20,
    justifyContent: 'center',
    alignItems: 'center',
    marginBottom: 24,
    shadowColor: '#000',
    shadowOffset: { width: 0, height: 4 },
    shadowOpacity: 0.1,
    shadowRadius: 12,
    elevation: 5,
  },
  logo: {
    width: 48,
    height: 48,
    resizeMode: 'contain',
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
});
