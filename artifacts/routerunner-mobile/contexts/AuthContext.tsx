import AsyncStorage from '@react-native-async-storage/async-storage';
import * as Crypto from 'expo-crypto';
import { authStorage as SecureStore } from '@/services/authStorage';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { GatewayError, Profile, gatewayApi, getGatewayUrl, restoreGatewayUrl, saveGatewayUrl } from '@/services/gateway';

const TOKEN_KEY = 'routerunner.access-token';
const DEVICE_ID_KEY = 'routerunner.device-id';

interface AuthContextValue {
  token: string | null;
  profile: Profile | null;
  ready: boolean;
  profileLoading: boolean;
  profileError: Error | null;
  registrationRequired: boolean;
  gatewayUrl: string;
  startLogin(phone: string): Promise<Awaited<ReturnType<typeof gatewayApi.startAuth>>>;
  verifyLogin(phone: string, code: string): Promise<void>;
  completeRegistration(input: { role: 'customer' | 'driver'; displayName: string }): Promise<void>;
  signOut(): Promise<void>;
  refreshProfile(): Promise<void>;
  updateGatewayUrl(value: string): Promise<string>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

async function getDeviceId() {
  let deviceId = await SecureStore.getItemAsync(DEVICE_ID_KEY);
  if (deviceId) return deviceId;
  const bytes = await Crypto.getRandomBytesAsync(32);
  deviceId = Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
  await SecureStore.setItemAsync(DEVICE_ID_KEY, deviceId);
  return deviceId;
}

export function AuthProvider({ children }: React.PropsWithChildren) {
  const queryClient = useQueryClient();
  const [token, setToken] = useState<string | null>(null);
  const [ready, setReady] = useState(false);
  const [registrationRequired, setRegistrationRequired] = useState(false);
  const [gatewayUrl, setGatewayUrl] = useState(getGatewayUrl());

  useEffect(() => {
    let active = true;
    Promise.all([
      SecureStore.getItemAsync(TOKEN_KEY),
      restoreGatewayUrl().catch(() => ''),
      AsyncStorage.getItem('routerunner.registration-required'),
    ]).then(([savedToken, savedGatewayUrl, needsRegistration]) => {
      if (!active) return;
      setToken(savedToken);
      setGatewayUrl(savedGatewayUrl || getGatewayUrl());
      setRegistrationRequired(needsRegistration === 'true');
      setReady(true);
    }).catch(() => {
      if (active) setReady(true);
    });
    return () => {
      active = false;
    };
  }, []);

  const profileQuery = useQuery({
    queryKey: ['routerunner', 'profile', token],
    queryFn: () => gatewayApi.getProfile(token as string),
    enabled: ready && Boolean(token),
    retry: false,
    staleTime: 30_000,
  });

  useEffect(() => {
    const error = profileQuery.error;
    if (!(error instanceof GatewayError)) return;
    if (error.status === 404) {
      setRegistrationRequired(true);
      void AsyncStorage.setItem('routerunner.registration-required', 'true');
    } else if (error.status === 401) {
      void SecureStore.deleteItemAsync(TOKEN_KEY);
      setToken(null);
      setRegistrationRequired(false);
      void AsyncStorage.removeItem('routerunner.registration-required');
    }
  }, [profileQuery.error]);

  const saveToken = useCallback(async (value: string) => {
    await SecureStore.setItemAsync(TOKEN_KEY, value);
    setToken(value);
    setRegistrationRequired(false);
    await AsyncStorage.removeItem('routerunner.registration-required');
    await queryClient.invalidateQueries({ queryKey: ['routerunner', 'profile'] });
  }, [queryClient]);

  const startLogin = useCallback(async (phone: string) => {
    const result = await gatewayApi.startAuth(phone.trim(), await getDeviceId());
    if (result.next === 'authenticated' && result.token) {
      await saveToken(result.token);
      if (result.needsRegistration) {
        setRegistrationRequired(true);
        await AsyncStorage.setItem('routerunner.registration-required', 'true');
      }
    }
    return result;
  }, [saveToken]);

  const verifyLogin = useCallback(async (phone: string, code: string) => {
    const result = await gatewayApi.verifyAuth(phone.trim(), await getDeviceId(), code.trim());
    await saveToken(result.token);
    if (result.needsRegistration) {
      setRegistrationRequired(true);
      await AsyncStorage.setItem('routerunner.registration-required', 'true');
    }
  }, [saveToken]);

  const completeRegistration = useCallback(async (input: { role: 'customer' | 'driver'; displayName: string }) => {
    if (!token) throw new GatewayError('Sign in again to complete your profile.');
    const profile = await gatewayApi.updateProfile(token, input);
    queryClient.setQueryData(['routerunner', 'profile', token], profile);
    setRegistrationRequired(false);
    await AsyncStorage.removeItem('routerunner.registration-required');
  }, [queryClient, token]);

  const signOut = useCallback(async () => {
    const activeToken = token;
    if (activeToken) {
      try {
        await gatewayApi.logout(activeToken);
      } catch {
        // Local session removal must still work when the gateway is unreachable.
      }
    }
    await SecureStore.deleteItemAsync(TOKEN_KEY);
    setToken(null);
    setRegistrationRequired(false);
    queryClient.removeQueries({ queryKey: ['routerunner'] });
    await AsyncStorage.removeItem('routerunner.registration-required');
  }, [queryClient, token]);

  const refreshProfile = useCallback(async () => {
    await profileQuery.refetch();
  }, [profileQuery]);

  const updateGatewayUrl = useCallback(async (value: string) => {
    const saved = await saveGatewayUrl(value);
    setGatewayUrl(saved);
    return saved;
  }, []);

  const value = useMemo<AuthContextValue>(() => ({
    token,
    profile: profileQuery.data ?? null,
    ready,
    profileLoading: profileQuery.isLoading,
    profileError: profileQuery.error instanceof Error ? profileQuery.error : null,
    registrationRequired,
    gatewayUrl,
    startLogin,
    verifyLogin,
    completeRegistration,
    signOut,
    refreshProfile,
    updateGatewayUrl,
  }), [
    token,
    profileQuery.data,
    profileQuery.isLoading,
    profileQuery.error,
    ready,
    registrationRequired,
    gatewayUrl,
    startLogin,
    verifyLogin,
    completeRegistration,
    signOut,
    refreshProfile,
    updateGatewayUrl,
  ]);

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const value = useContext(AuthContext);
  if (!value) throw new Error('useAuth must be used inside AuthProvider.');
  return value;
}
