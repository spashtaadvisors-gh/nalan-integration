import AsyncStorage from '@react-native-async-storage/async-storage';
import { Platform } from 'react-native';
import {
  getDeliveryHistory as fetchDeliveryHistory,
  getDeliverySnapshot,
  setBaseUrl,
} from '@workspace/api-client-react';
export type { DeliveryHistoryResponse, DeliverySnapshot } from '@workspace/api-client-react';

const GATEWAY_URL_KEY = 'routerunner.gateway-url';
let activeGatewayUrl = process.env.EXPO_PUBLIC_ROUTERUNNER_GATEWAY_URL?.trim() ?? '';

export interface Profile {
  userId: string;
  role: 'customer' | 'driver';
  displayName: string;
  phone?: string;
  isAvailable?: boolean;
}

export interface AuthStartResponse {
  next: 'otp' | 'authenticated';
  token?: string;
  needsRegistration?: boolean;
  debugCode?: string;
}

export interface AuthVerifyResponse {
  token: string;
  needsRegistration: boolean;
}

export interface DeliveryStop {
  contactName: string;
  contactPhone: string;
  address: {
    line1: string;
    line2?: string;
    city: string;
    state?: string;
    postalCode: string;
    country: string;
    latitude: number;
    longitude: number;
  };
}

export interface DeliveryRequest {
  pickup: DeliveryStop;
  dropoff: DeliveryStop;
}

export interface DeliveryResponse {
  delivery_id: string;
  status: string;
}

export interface AcceptedOfferResponse {
  delivery_id: string;
  status: string;
}

export interface OfferSnapshot {
  offerId: string;
  deliveryId: string;
  expiresAt: string;
}

export class GatewayError extends Error {
  constructor(
    message: string,
    readonly status?: number,
  ) {
    super(message);
    this.name = 'GatewayError';
  }
}

export function getGatewayUrl() {
  return activeGatewayUrl;
}

export function validateGatewayUrl(value: string) {
  const trimmed = value.trim().replace(/\/+$/, '');
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    throw new GatewayError('Enter a valid HTTPS gateway address.');
  }
  const localHttp = parsed.protocol === 'http:' &&
    (parsed.hostname === 'localhost' || parsed.hostname === '127.0.0.1');
  if (parsed.protocol !== 'https:' && !localHttp) {
    throw new GatewayError('The gateway must use HTTPS, except for localhost testing.');
  }
  if (parsed.username || parsed.password || parsed.search || parsed.hash || parsed.pathname !== '/') {
    throw new GatewayError('Enter the gateway origin only, without a path or credentials.');
  }
  return trimmed;
}

export async function restoreGatewayUrl() {
  const saved = await AsyncStorage.getItem(GATEWAY_URL_KEY);
  if (saved) activeGatewayUrl = validateGatewayUrl(saved);
  return activeGatewayUrl;
}

export async function saveGatewayUrl(value: string) {
  const normalized = validateGatewayUrl(value);
  activeGatewayUrl = normalized;
  await AsyncStorage.setItem(GATEWAY_URL_KEY, normalized);
  return normalized;
}

function requireGatewayUrl() {
  if (!activeGatewayUrl) {
    throw new GatewayError('Add your HTTPS gateway address to connect this app to RouteRunner.');
  }
  return activeGatewayUrl;
}

async function request<T>(
  path: string,
  options: {
    method?: 'GET' | 'POST' | 'PUT';
    token?: string | null;
    body?: unknown;
    signal?: AbortSignal;
  } = {},
): Promise<T> {
  const headers: Record<string, string> = {
    Accept: 'application/json',
  };
  if (options.body !== undefined) headers['Content-Type'] = 'application/json';
  if (options.token) headers.Authorization = `Bearer ${options.token}`;

  let response: Response;
  try {
    response = await fetch(`${requireGatewayUrl()}${path}`, {
      method: options.method ?? 'GET',
      headers,
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
      credentials: 'omit',
      signal: options.signal,
    });
  } catch {
    throw new GatewayError(
      'Could not reach the gateway. Check the address, network, and gateway CORS settings.',
    );
  }

  const raw = await response.text();
  let data: unknown = {};
  if (raw) {
    try {
      data = JSON.parse(raw);
    } catch {
      data = { message: raw };
    }
  }
  if (!response.ok) {
    const message =
      typeof data === 'object' && data !== null && 'message' in data &&
      typeof data.message === 'string'
        ? data.message
        : `Gateway request failed (${response.status}).`;
    throw new GatewayError(message, response.status);
  }
  return data as T;
}

function normalizeProfile(value: Record<string, unknown>): Profile {
  const userId = String(value.userId ?? value.user_id ?? '');
  const role = value.role === 'driver' ? 'driver' : 'customer';
  return {
    userId,
    role,
    displayName: String(value.displayName ?? value.display_name ?? ''),
    phone: typeof value.phone === 'string' ? value.phone : undefined,
    isAvailable: Boolean(value.isAvailable ?? value.is_available),
  };
}

export const gatewayApi = {
  getDeliveries(token: string, signal?: AbortSignal) {
    setBaseUrl(requireGatewayUrl());
    return getDeliverySnapshot({
      signal,
      credentials: 'omit',
      headers: { Authorization: `Bearer ${token}` },
    });
  },
  getDeliveryHistory(token: string, params: { cursor?: string; limit?: number }, signal?: AbortSignal) {
    setBaseUrl(requireGatewayUrl());
    return fetchDeliveryHistory(params, {
      signal,
      credentials: 'omit',
      headers: { Authorization: `Bearer ${token}` },
    });
  },
  getOffers(token: string, signal?: AbortSignal) {
    return request<{ offers: OfferSnapshot[] }>('/api/partners/me/offers', {
      token,
      signal,
    });
  },
  async startAuth(phone: string, deviceId: string) {
    return request<AuthStartResponse>('/api/mobile/auth/start', {
      method: 'POST',
      body: { phone, deviceId },
    });
  },

  async verifyAuth(phone: string, deviceId: string, code: string) {
    return request<AuthVerifyResponse>('/api/mobile/auth/verify', {
      method: 'POST',
      body: { phone, deviceId, code },
    });
  },

  async getProfile(token: string) {
    const value = await request<Record<string, unknown>>('/api/profiles/me', { token });
    return normalizeProfile(value);
  },

  async updateProfile(
    token: string,
    input: { role: 'customer' | 'driver'; displayName: string },
  ) {
    const value = await request<Record<string, unknown>>('/api/profiles/me', {
      method: 'PUT',
      token,
      body: input,
    });
    return normalizeProfile(value);
  },

  async logout(token: string) {
    return request<{ ok?: boolean }>('/api/mobile/auth/logout', {
      method: 'POST',
      token,
      body: {},
    });
  },

  createDelivery(token: string, input: DeliveryRequest) {
    return request<DeliveryResponse>('/api/deliveries', {
      method: 'POST',
      token,
      body: input,
    });
  },

  acceptOffer(token: string, offerId: string) {
    return request<AcceptedOfferResponse>('/api/partners/me/offers/accept', {
      method: 'POST',
      token,
      body: { offerId },
    });
  },

  updateLocation(token: string, latitude: number, longitude: number) {
    return request<{ ok?: boolean }>('/api/partners/me/location', {
      method: 'POST',
      token,
      body: { latitude, longitude },
    });
  },
};

export async function createGatewaySocket(token: string): Promise<WebSocket> {
  const origin = requireGatewayUrl();
  const socketUrl = origin.replace(/^https:/, 'wss:').replace(/^http:/, 'ws:') + '/ws';
  if (Platform.OS === 'web') {
    const result = await request<{ ticket: string }>('/api/mobile/ws-ticket', {
      method: 'POST',
      token,
      body: {},
    });
    if (!result.ticket) throw new GatewayError('The gateway did not return a websocket ticket.');
    return new WebSocket(socketUrl, [`rr-ticket.${result.ticket}`]);
  }
  const NativeWebSocket = WebSocket as unknown as new (
    url: string,
    protocols?: string[],
    options?: { headers?: Record<string, string> },
  ) => WebSocket;
  return new NativeWebSocket(socketUrl, [], {
    headers: { Authorization: `Bearer ${token}` },
  });
}
