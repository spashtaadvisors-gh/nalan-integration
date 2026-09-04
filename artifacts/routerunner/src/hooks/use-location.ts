import { useState, useEffect, useRef, useCallback } from "react";
import { useUpdateProfile } from "./use-profiles";

export interface LocationState {
  coords: [number, number] | null;
  address: string | null;
  isLocating: boolean;
  error: string | null;
}

async function reverseGeocode(lat: number, lng: number): Promise<string> {
  try {
    const res = await fetch(
      `https://nominatim.openstreetmap.org/reverse?lat=${lat}&lon=${lng}&format=json`,
      { headers: { "Accept-Language": "en" } }
    );
    const data = await res.json();
    return data.display_name ?? `${lat.toFixed(5)}, ${lng.toFixed(5)}`;
  } catch {
    return `${lat.toFixed(5)}, ${lng.toFixed(5)}`;
  }
}

/**
 * One-time location acquisition on mount.
 * Gets current position, reverse-geocodes it, and saves to profile.
 * Used by customers.
 */
export function useCurrentLocation(): LocationState {
  const { mutate: updateProfile } = useUpdateProfile();
  const [state, setState] = useState<LocationState>({
    coords: null,
    address: null,
    isLocating: true,
    error: null,
  });

  useEffect(() => {
    if (!navigator.geolocation) {
      setState(s => ({ ...s, isLocating: false, error: "Geolocation not supported" }));
      return;
    }

    navigator.geolocation.getCurrentPosition(
      async (pos) => {
        const coords: [number, number] = [pos.coords.latitude, pos.coords.longitude];
        const address = await reverseGeocode(coords[0], coords[1]);
        updateProfile({ currentLat: coords[0], currentLng: coords[1] });
        setState({ coords, address, isLocating: false, error: null });
      },
      (err) => {
        setState(s => ({ ...s, isLocating: false, error: err.message }));
      },
      { enableHighAccuracy: true, timeout: 15000, maximumAge: 60000 }
    );
  }, []);

  return state;
}

/**
 * Continuous location tracking via watchPosition.
 * Saves every update to profile. Used by drivers.
 */
export function useWatchLocation(): LocationState & { isTracking: boolean } {
  const { mutate: updateProfile } = useUpdateProfile();
  const watchIdRef = useRef<number | null>(null);
  const [state, setState] = useState<LocationState>({
    coords: null,
    address: null,
    isLocating: true,
    error: null,
  });

  useEffect(() => {
    if (!navigator.geolocation) {
      setState(s => ({ ...s, isLocating: false, error: "Geolocation not supported" }));
      return;
    }

    watchIdRef.current = navigator.geolocation.watchPosition(
      async (pos) => {
        const coords: [number, number] = [pos.coords.latitude, pos.coords.longitude];
        updateProfile({ currentLat: coords[0], currentLng: coords[1] });
        setState(prev => {
          // Only reverse geocode on first fix to avoid too many requests
          if (!prev.coords) {
            reverseGeocode(coords[0], coords[1]).then(address => {
              setState(s => ({ ...s, address }));
            });
          }
          return { ...prev, coords, isLocating: false, error: null };
        });
      },
      (err) => {
        setState(s => ({ ...s, isLocating: false, error: err.message }));
      },
      { enableHighAccuracy: true, maximumAge: 10000, timeout: 15000 }
    );

    return () => {
      if (watchIdRef.current !== null) {
        navigator.geolocation.clearWatch(watchIdRef.current);
      }
    };
  }, []);

  return { ...state, isTracking: state.coords !== null && state.error === null };
}
