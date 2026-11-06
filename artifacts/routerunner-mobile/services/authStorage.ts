import { Platform } from 'react-native';
import * as SecureStore from 'expo-secure-store';

// Browser credentials are tab-scoped, not persisted indefinitely in localStorage.
// Native credentials remain in the OS-backed secure store.
export const authStorage = {
  async getItemAsync(key: string): Promise<string | null> {
    if (Platform.OS === 'web') return typeof window === 'undefined' ? null : window.sessionStorage.getItem(key);
    return SecureStore.getItemAsync(key);
  },
  async setItemAsync(key: string, value: string): Promise<void> {
    if (Platform.OS === 'web') { window.sessionStorage.setItem(key, value); return; }
    await SecureStore.setItemAsync(key, value);
  },
  async deleteItemAsync(key: string): Promise<void> {
    if (Platform.OS === 'web') { window.sessionStorage.removeItem(key); return; }
    await SecureStore.deleteItemAsync(key);
  },
};
