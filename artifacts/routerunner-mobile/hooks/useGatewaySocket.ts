import { useCallback, useEffect, useRef, useState } from 'react';
import { GatewayError, createGatewaySocket } from '@/services/gateway';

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
) {
  const [state, setState] = useState<SocketState>('connecting');
  const [socketError, setSocketError] = useState('');
  const socketRef = useRef<WebSocket | null>(null);
  const callbackRef = useRef(onMessage);
  const pendingRef = useRef(new Map<number, PendingCommand>());
  const nextIdRef = useRef(0);

  useEffect(() => {
    callbackRef.current = onMessage;
  }, [onMessage]);

  useEffect(() => {
    if (!token) return;
    let active = true;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;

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
        callbackRef.current(message);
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

  return { state, socketError, sendCommand };
}
