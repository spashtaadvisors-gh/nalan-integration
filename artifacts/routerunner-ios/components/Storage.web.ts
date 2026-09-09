export async function getStoredItem(key: string): Promise<string | null> {
  return globalThis.localStorage?.getItem(key) ?? null;
}

export async function setStoredItem(key: string, value: string): Promise<void> {
  globalThis.localStorage?.setItem(key, value);
}

export async function deleteStoredItem(key: string): Promise<void> {
  globalThis.localStorage?.removeItem(key);
}