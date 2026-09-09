import React, { useState } from 'react';
import { View, StyleSheet } from 'react-native';
import { useRouter } from 'expo-router';
import { useColors } from '@/hooks/useColors';
import { Typography } from '@/components/Typography';
import { Input } from '@/components/Input';
import { Button } from '@/components/Button';
import { useUpdateMyProfile, ProfileInputRole } from '@workspace/api-client-react';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { KeyboardAwareScrollViewCompat } from '@/components/KeyboardAwareScrollViewCompat';
import { useQueryClient } from '@tanstack/react-query';

export default function RegisterScreen() {
  const [displayName, setDisplayName] = useState('');
  const [role, setRole] = useState<ProfileInputRole>('customer');
  const [serviceRadius, setServiceRadius] = useState('10');
  const [error, setError] = useState('');
  
  const colors = useColors();
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const updateProfile = useUpdateMyProfile();
  const queryClient = useQueryClient();

  const handleRegister = () => {
    setError('');
    if (!displayName.trim()) {
      setError('Please enter your name');
      return;
    }
    
    let serviceRadiusKm = 10;
    if (role === 'driver') {
      serviceRadiusKm = parseFloat(serviceRadius);
      if (isNaN(serviceRadiusKm) || serviceRadiusKm <= 0) {
        setError('Please enter a valid service radius');
        return;
      }
    }

    updateProfile.mutate(
      { 
        data: { 
          displayName, 
          role,
          ...(role === 'driver' ? { serviceRadiusKm, allowRoleSwitching: true } : { allowRoleSwitching: true })
        } 
      },
      {
        onSuccess: () => {
          queryClient.invalidateQueries();
          router.replace('/(tabs)/deliveries');
        },
        onError: () => {
          setError('Failed to update profile. Please try again.');
        },
      }
    );
  };

  return (
    <View style={[styles.container, { backgroundColor: colors.background }]}>
      <KeyboardAwareScrollViewCompat
        contentContainerStyle={[
          styles.scrollContent,
          { paddingTop: insets.top + 40, paddingBottom: insets.bottom + 24 }
        ]}
        bottomOffset={20}
      >
        <View style={styles.header}>
          <Typography variant="h1" style={styles.title}>Complete Profile</Typography>
          <Typography variant="body" color={colors.mutedForeground} style={styles.subtitle}>
            Tell us about yourself to get started
          </Typography>
        </View>

        <View style={[styles.form, { backgroundColor: colors.card, borderColor: colors.border }]}>
          <Input
            label="Full Name"
            placeholder="Jane Doe"
            value={displayName}
            onChangeText={setDisplayName}
            error={error}
            testID="input-display-name"
          />
          
          <View style={styles.roleSelection}>
            <Typography variant="label" style={styles.roleLabel}>I want to...</Typography>
            <View style={styles.roleButtons}>
              <Button
                title="Send Packages"
                variant={role === 'customer' ? 'primary' : 'outline'}
                onPress={() => setRole('customer')}
                style={[styles.roleButton, { marginRight: 8 }]}
                testID="btn-role-customer"
              />
              <Button
                title="Drive & Earn"
                variant={role === 'driver' ? 'primary' : 'outline'}
                onPress={() => setRole('driver')}
                style={[styles.roleButton, { marginLeft: 8 }]}
                testID="btn-role-driver"
              />
            </View>
          </View>
          
          {role === 'driver' && (
            <Input
              label="Service Radius (km)"
              placeholder="10"
              value={serviceRadius}
              onChangeText={setServiceRadius}
              keyboardType="numeric"
              testID="input-service-radius"
            />
          )}

          <Button
            title="Complete Setup"
            onPress={handleRegister}
            isLoading={updateProfile.isPending}
            style={styles.submitButton}
            testID="btn-complete-setup"
          />
        </View>
      </KeyboardAwareScrollViewCompat>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
  },
  scrollContent: {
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
  roleSelection: {
    marginBottom: 24,
  },
  roleLabel: {
    marginBottom: 12,
  },
  roleButtons: {
    flexDirection: 'row',
    justifyContent: 'space-between',
  },
  roleButton: {
    flex: 1,
  },
  submitButton: {
    marginTop: 8,
  },
});
