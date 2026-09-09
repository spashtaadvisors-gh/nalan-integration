import React, { useState, useEffect, useRef } from 'react';
import { View, StyleSheet, Switch, Alert, Platform } from 'react-native';
import { useAuth } from '@/components/AuthContext';
import { useColors } from '@/hooks/useColors';
import { Typography } from '@/components/Typography';
import { Button } from '@/components/Button';
import { Input } from '@/components/Input';
import { 
  useGetMyProfile, 
  useUpdateMyProfile, 
  useSwitchMyRole, 
  useMobileAuthLogout,
  getGetMyProfileQueryKey 
} from '@workspace/api-client-react';
import { useQueryClient } from '@tanstack/react-query';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { KeyboardAwareScrollViewCompat } from '@/components/KeyboardAwareScrollViewCompat';
import { Feather } from '@expo/vector-icons';
import { useRouter } from 'expo-router';

export default function ProfileScreen() {
  const { logout } = useAuth();
  const colors = useColors();
  const insets = useSafeAreaInsets();
  const queryClient = useQueryClient();
  const router = useRouter();

  const { data: profile, isLoading } = useGetMyProfile();
  const updateProfile = useUpdateMyProfile();
  const switchRole = useSwitchMyRole();
  const authLogout = useMobileAuthLogout();

  const [displayName, setDisplayName] = useState('');
  const [isAvailable, setIsAvailable] = useState(false);
  const [serviceRadius, setServiceRadius] = useState('');
  
  const initializedId = useRef<number | null>(null);

  useEffect(() => {
    if (profile && initializedId.current !== profile.id) {
      initializedId.current = profile.id;
      setDisplayName(profile.displayName || '');
      setIsAvailable(profile.isAvailable);
      setServiceRadius(profile.serviceRadiusKm?.toString() || '10');
    }
  }, [profile]);

  const handleSave = () => {
    if (!profile) return;
    updateProfile.mutate(
      { 
        data: { 
          displayName, 
          isAvailable, 
          serviceRadiusKm: parseFloat(serviceRadius) || null 
        } 
      },
      {
        onSuccess: (data) => {
          queryClient.setQueryData(getGetMyProfileQueryKey(), data);
          Alert.alert('Success', 'Profile updated successfully');
        },
        onError: () => {
          Alert.alert('Error', 'Failed to update profile');
        }
      }
    );
  };

  const handleRoleSwitch = () => {
    if (!profile || !profile.allowRoleSwitching) return;

    // Show warning before switching as requested in PROPOSED Task #4
    Alert.alert(
      'Switch Role',
      'Are you sure you want to switch roles? Make sure you have no active deliveries before switching.',
      [
        { text: 'Cancel', style: 'cancel' },
        { 
          text: 'Switch', 
          onPress: () => {
            const newRole = profile.role === 'customer' ? 'driver' : 'customer';
            switchRole.mutate(
              { data: { role: newRole } },
              {
                onSuccess: (data) => {
                  queryClient.setQueryData(getGetMyProfileQueryKey(), data);
                },
                onError: () => {
                  Alert.alert('Error', 'Failed to switch role');
                }
              }
            );
          }
        }
      ]
    );
  };

  const handleLogout = () => {
    authLogout.mutate(undefined, {
      onSettled: async () => {
        await logout();
        router.replace('/');
      }
    });
  };

  if (isLoading) return null;

  return (
    <View style={[styles.container, { backgroundColor: colors.background }]}>
      <View style={[styles.header, { paddingTop: insets.top + 16, backgroundColor: colors.background, borderBottomColor: colors.border }]}>
        <Typography variant="h1">Profile</Typography>
      </View>
      
      <KeyboardAwareScrollViewCompat
        contentContainerStyle={[
          styles.scrollContent,
          { paddingBottom: insets.bottom + 84 + 24 }
        ]}
      >
        <View style={styles.section}>
          <Typography variant="h3" style={styles.sectionTitle}>Personal Info</Typography>
          <View style={[styles.card, { backgroundColor: colors.card, borderColor: colors.border }]}>
            <Input
              label="Full Name"
              value={displayName}
              onChangeText={setDisplayName}
              placeholder="Your name"
              testID="input-display-name"
            />
            <Button
              title="Save Changes"
              onPress={handleSave}
              isLoading={updateProfile.isPending}
              testID="btn-save-profile"
            />
          </View>
        </View>

        {profile?.role === 'driver' && (
          <View style={styles.section}>
            <Typography variant="h3" style={styles.sectionTitle}>Driver Settings</Typography>
            <View style={[styles.card, { backgroundColor: colors.card, borderColor: colors.border }]}>
              <View style={styles.switchRow}>
                <View>
                  <Typography variant="body" weight="medium">Available for jobs</Typography>
                  <Typography variant="caption" color={colors.mutedForeground}>Receive new delivery requests</Typography>
                </View>
                <Switch
                  value={isAvailable}
                  onValueChange={setIsAvailable}
                  trackColor={{ false: colors.muted, true: colors.primary }}
                  testID="switch-available"
                />
              </View>
              
              <View style={[styles.divider, { backgroundColor: colors.border }]} />
              
              <Input
                label="Service Radius (km)"
                value={serviceRadius}
                onChangeText={setServiceRadius}
                keyboardType="numeric"
                placeholder="10"
                testID="input-service-radius"
              />
              
              <Button
                title="Update Driver Settings"
                onPress={handleSave}
                isLoading={updateProfile.isPending}
                testID="btn-save-driver-settings"
              />
            </View>
          </View>
        )}

        <View style={styles.section}>
          <Typography variant="h3" style={styles.sectionTitle}>Account</Typography>
          <View style={[styles.card, { backgroundColor: colors.card, borderColor: colors.border }]}>
            {profile?.allowRoleSwitching && (
              <Button
                title={`Switch to ${profile.role === 'customer' ? 'Driver' : 'Customer'}`}
                variant="secondary"
                icon={<Feather name="refresh-cw" size={18} color={colors.secondaryForeground} />}
                onPress={handleRoleSwitch}
                isLoading={switchRole.isPending}
                style={{ marginBottom: 16 }}
                testID="btn-switch-role"
              />
            )}
            <Button
              title="Log Out"
              variant="destructive"
              icon={<Feather name="log-out" size={18} color={colors.destructiveForeground} />}
              onPress={handleLogout}
              isLoading={authLogout.isPending}
              testID="btn-logout"
            />
          </View>
        </View>

      </KeyboardAwareScrollViewCompat>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
  },
  header: {
    paddingHorizontal: 24,
    paddingBottom: 16,
    borderBottomWidth: 1,
  },
  scrollContent: {
    padding: 24,
  },
  section: {
    marginBottom: 32,
  },
  sectionTitle: {
    marginBottom: 16,
  },
  card: {
    padding: 20,
    borderRadius: 20,
    borderWidth: 1,
  },
  switchRow: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    marginBottom: 16,
  },
  divider: {
    height: 1,
    marginBottom: 16,
  },
});
