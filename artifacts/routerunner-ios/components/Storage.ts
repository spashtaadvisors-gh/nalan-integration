import * as SecureStore from 'expo-secure-store';

export function getStoredItem(key: string): Promise<string | null> {
  return SecureStore.getItemAsync(key);
}

export function setStoredItem(key: string, value: string): Promise<void> {
  return SecureStore.setItemAsync(key, value);
}

export function deleteStoredItem(key: string): Promise<void> {
  return SecureStore.deleteItemAsync(key);
}