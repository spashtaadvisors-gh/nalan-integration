import { useCallback, useEffect, useRef, useState } from 'react';
import { AppState } from 'react-native';
import { DeliverySnapshot, GatewayError, OfferSnapshot, createGatewaySocket, gatewayApi } from '@/services/gateway';

export type SocketState = 'connecting' | 'connected' | 'reconnecting' | 'unsupported' | 'error';
export type SocketMessage = Record<string, unknown>;

interface PendingCommand {
  matches(message: SocketMessage): boolean;
  resolve(message: SocketMessage): void;
  reject(error: Error): void;
  timeout: ReturnType<typeof setTimeout>;
}

export function useGatewaySocket(
  token: string | null,
  onMessage: (message: SocketMessage) => void,
  onSnapshot: (deliveries: DeliverySnapshot[]) => void,
  onOfferSnapshot?: (offers: OfferSnapshot[]) => void,
) {
  const [state, setState] = useState<SocketState>('connecting');
  const [socketError, setSocketError] = useState('');
  const socketRef = useRef<WebSocket | null>(null);
  const callbackRef = useRef(onMessage);
  const snapshotRef = useRef(onSnapshot);
  const offerSnapshotRef = useRef(onOfferSnapshot);
  const [recoveryError, setRecoveryError] = useState('');
  const [recovering, setRecovering] = useState(true);
  const refreshRef = useRef<() => void>(() => {});
  const pendingRef = useRef(new Map<number, PendingCommand>());
  const nextIdRef = useRef(0);

  useEffect(() => {
    callbackRef.current = onMessage;
    snapshotRef.current = onSnapshot;
    offerSnapshotRef.current = onOfferSnapshot;
  }, [onMessage, onSnapshot, onOfferSnapshot]);

  useEffect(() => {
    if (!token) return;
    let active = true;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    let fetching = false;
    let dirty = false;
    let controller: AbortController | undefined;
    const recover = async () => {
      if (!active) return;
      if (fetching) { dirty = true; return; }
      fetching = true;
      setRecovering(true);
      do {
        dirty = false;
        controller = new AbortController();
        const timeout = setTimeout(() => controller?.abort(), 12000);
        try {
          const includeOffers = offerSnapshotRef.current !== undefined;
          const results = await Promise.allSettled([
            gatewayApi.getDeliveries(token, controller.signal),
            includeOffers
              ? gatewayApi.getOffers(token, controller.signal)
              : Promise.resolve(null),
          ]);
          // An event received during either read requires a newer snapshot.
          if (active && !dirty) {
            const failures: string[] = [];
            const deliveries = results[0];
            if (deliveries.status === 'fulfilled') {
              snapshotRef.current(deliveries.value.deliveries);
            } else {
              failures.push(deliveries.reason instanceof Error
                ? deliveries.reason.message
                : 'Could not restore deliveries.');
            }

            const offers = results[1];
            if (includeOffers && offers.status === 'fulfilled' && offers.value) {
              offerSnapshotRef.current?.(offers.value.offers);
            } else if (includeOffers && offers.status === 'rejected') {
              failures.push(offers.reason instanceof Error
                ? offers.reason.message
                : 'Could not restore offers.');
            }
            setRecoveryError(failures.join(' '));
          }
        } catch (error) {
          if (active) setRecoveryError(error instanceof Error ? error.message : 'Could not restore gateway state.');
        } finally {
          clearTimeout(timeout);
        }
      } while (active && dirty);
      fetching = false;
      if (active) setRecovering(false);
    };
    refreshRef.current = () => { void recover(); };
    void recover();
    const recoveryTimer = setInterval(() => void recover(), 30000);
    const foreground = AppState.addEventListener('change', (next) => {
      if (next === 'active') void recover();
    });

    const rejectPending = (message: string) => {
      pendingRef.current.forEach((pending) => {
        clearTimeout(pending.timeout);
        pending.reject(new GatewayError(message));
      });
      pendingRef.current.clear();
    };

    const connect = async () => {
      if (!active) return;
      setState((current) => current === 'connecting' ? 'connecting' : 'reconnecting');
      setSocketError('');
      let socket: WebSocket;
      try {
        socket = await createGatewaySocket(token);
      } catch (error) {
        if (!active) return;
        setState('error');
        setSocketError(error instanceof Error ? error.message : 'Live updates are unavailable.');
        retryTimer = setTimeout(() => void connect(), 5000);
        return;
      }
      if (!active) {
        socket.close();
        return;
      }
      socketRef.current = socket;
      socket.onopen = () => {
        if (active) setState('connected');
      };
      socket.onmessage = (event) => {
        let message: SocketMessage;
        try {
          message = JSON.parse(String(event.data)) as SocketMessage;
        } catch {
          return;
        }
        if (!active || socketRef.current !== socket) return;
        callbackRef.current(message);
        if (message.type !== 'error') void recover();
        const matched = Array.from(pendingRef.current.entries()).find(([, pending]) =>
          pending.matches(message) || message.type === 'error',
        );
        if (matched) {
          const [id, pending] = matched;
          pendingRef.current.delete(id);
          clearTimeout(pending.timeout);
          if (message.type === 'error') {
            pending.reject(new GatewayError(String(message.message ?? 'Gateway command failed.')));
          } else {
            pending.resolve(message);
          }
        }
      };
      socket.onerror = () => {
        if (active) setSocketError('The live connection had a problem. Reconnecting…');
      };
      socket.onclose = () => {
        if (!active) return;
        setState('reconnecting');
        rejectPending('The live connection closed before the action completed.');
        retryTimer = setTimeout(() => void connect(), 2500);
      };
    };

    void connect();
    return () => {
      active = false;
      controller?.abort();
      clearInterval(recoveryTimer);
      foreground.remove();
      refreshRef.current = () => {};
      if (retryTimer) clearTimeout(retryTimer);
      rejectPending('The live connection was closed.');
      socketRef.current?.close();
      socketRef.current = null;
    };
  }, [token]);

  const sendCommand = useCallback((
    command: Record<string, unknown>,
    matches: (message: SocketMessage) => boolean,
  ) => new Promise<SocketMessage>((resolve, reject) => {
    const socket = socketRef.current;
    if (!socket || socket.readyState !== 1) {
      reject(new GatewayError('Connect to the gateway before updating this delivery.'));
      return;
    }
    const id = ++nextIdRef.current;
    const timeout = setTimeout(() => {
      pendingRef.current.delete(id);
      reject(new GatewayError('The gateway did not confirm the update. Try again.'));
    }, 12_000);
    pendingRef.current.set(id, { matches, resolve, reject, timeout });
    try {
      socket.send(JSON.stringify(command));
    } catch {
      clearTimeout(timeout);
      pendingRef.current.delete(id);
      reject(new GatewayError('The live connection could not send the update.'));
    }
  }), []);

  const refresh = useCallback(() => refreshRef.current(), []);
  return { state, socketError, sendCommand, recoveryError, recovering, refresh };
}
