import React, { createContext, useContext, useEffect, useState } from 'react';
import * as Crypto from 'expo-crypto';
import { setAuthTokenGetter } from '@workspace/api-client-react';
import { deleteStoredItem, getStoredItem, setStoredItem } from '@/components/Storage';

const DEVICE_ID_KEY = 'routerunner_device_id';
const TOKEN_KEY = 'routerunner_auth_token';

interface AuthContextType {
  token: string | null;
  deviceId: string;
  setToken: (token: string | null) => Promise<void>;
  logout: () => Promise<void>;
  isLoading: boolean;
}

const AuthContext = createContext<AuthContextType | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [token, setTokenState] = useState<string | null>(null);
  const [deviceId, setDeviceId] = useState<string>('');
  const [isLoading, setIsLoading] = useState(true);

  useEffect(() => {
    async function initAuth() {
      try {
         let storedDeviceId = await getStoredItem(DEVICE_ID_KEY);
        if (!storedDeviceId) {
          storedDeviceId = Crypto.randomUUID().replace(/-/g, '');
          if (storedDeviceId.length < 32) {
             storedDeviceId = storedDeviceId.padEnd(32, '0');
          }
           await setStoredItem(DEVICE_ID_KEY, storedDeviceId);
        }
        setDeviceId(storedDeviceId);

         const storedToken = await getStoredItem(TOKEN_KEY);
        if (storedToken) {
          setTokenState(storedToken);
        }
      } catch (e) {
        console.error('Auth initialization error', e);
      } finally {
        setIsLoading(false);
      }
    }

    setAuthTokenGetter(async () => {
      return await getStoredItem(TOKEN_KEY);
    });

    initAuth();
  }, []);

  const setToken = async (newToken: string | null) => {
    try {
      if (newToken) {
         await setStoredItem(TOKEN_KEY, newToken);
      } else {
         await deleteStoredItem(TOKEN_KEY);
      }
      setTokenState(newToken);
    } catch (e) {
      console.error('Error setting token', e);
    }
  };

  const logout = async () => {
    await setToken(null);
  };

  return (
    <AuthContext.Provider value={{ token, deviceId, setToken, logout, isLoading }}>
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth() {
  const context = useContext(AuthContext);
  if (!context) {
    throw new Error('useAuth must be used within an AuthProvider');
  }
  return context;
}
