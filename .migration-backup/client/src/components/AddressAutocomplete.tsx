import { useState, useRef, useEffect, useCallback } from "react";
import { Input } from "@/components/ui/input";
import { Loader2, MapPin, LocateFixed, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useToast } from "@/hooks/use-toast";

interface NominatimResult {
  place_id: number;
  display_name: string;
  lat: string;
  lon: string;
}

interface AddressAutocompleteProps {
  label: string;
  placeholder?: string;
  value: string;
  coordinates: [number, number] | null;
  onSelect: (address: string, coords: [number, number]) => void;
  testId?: string;
}

function useDebounce<T>(value: T, delay: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), delay);
    return () => clearTimeout(timer);
  }, [value, delay]);
  return debounced;
}

export function AddressAutocomplete({
  label,
  placeholder = "Search for an address...",
  value,
  coordinates,
  onSelect,
  testId,
}: AddressAutocompleteProps) {
  const { toast } = useToast();
  const [query, setQuery] = useState(value);
  const [suggestions, setSuggestions] = useState<NominatimResult[]>([]);
  const [isSearching, setIsSearching] = useState(false);
  const [isLocating, setIsLocating] = useState(false);
  const [showDropdown, setShowDropdown] = useState(false);
  const [isResolved, setIsResolved] = useState(!!value);
  const containerRef = useRef<HTMLDivElement>(null);
  const abortRef = useRef<AbortController | null>(null);

  const debouncedQuery = useDebounce(query, 400);

  // Keep local query in sync when parent resets
  useEffect(() => {
    setQuery(value);
    setIsResolved(!!value);
  }, [value]);

  // Search Nominatim when query changes
  useEffect(() => {
    if (isResolved || debouncedQuery.length < 3) {
      setSuggestions([]);
      setShowDropdown(false);
      return;
    }

    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;

    setIsSearching(true);
    fetch(
      `https://nominatim.openstreetmap.org/search?q=${encodeURIComponent(debouncedQuery)}&format=json&limit=6&addressdetails=1`,
      {
        signal: controller.signal,
        headers: { "Accept-Language": "en" },
      }
    )
      .then((r) => r.json())
      .then((data: NominatimResult[]) => {
        setSuggestions(data);
        setShowDropdown(data.length > 0);
      })
      .catch(() => {})
      .finally(() => setIsSearching(false));
  }, [debouncedQuery, isResolved]);

  // Close dropdown on outside click
  useEffect(() => {
    const handler = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setShowDropdown(false);
      }
    };
    document.addEventListener("mousedown", handler);
    return () => document.removeEventListener("mousedown", handler);
  }, []);

  const handleSelect = (result: NominatimResult) => {
    const coords: [number, number] = [parseFloat(result.lat), parseFloat(result.lon)];
    setQuery(result.display_name);
    setIsResolved(true);
    setShowDropdown(false);
    setSuggestions([]);
    onSelect(result.display_name, coords);
  };

  const handleClear = () => {
    setQuery("");
    setIsResolved(false);
    setSuggestions([]);
    setShowDropdown(false);
  };

  const handleChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    setQuery(e.target.value);
    setIsResolved(false);
  };

  const useMyLocation = useCallback(() => {
    if (!navigator.geolocation) {
      toast({ title: "Not supported", description: "Geolocation is not available in your browser.", variant: "destructive" });
      return;
    }
    setIsLocating(true);
    navigator.geolocation.getCurrentPosition(
      async (pos) => {
        const { latitude, longitude } = pos.coords;
        try {
          const res = await fetch(
            `https://nominatim.openstreetmap.org/reverse?lat=${latitude}&lon=${longitude}&format=json`,
            { headers: { "Accept-Language": "en" } }
          );
          const data = await res.json();
          const address = data.display_name ?? `${latitude.toFixed(5)}, ${longitude.toFixed(5)}`;
          setQuery(address);
          setIsResolved(true);
          onSelect(address, [latitude, longitude]);
        } catch {
          const fallback = `${latitude.toFixed(5)}, ${longitude.toFixed(5)}`;
          setQuery(fallback);
          setIsResolved(true);
          onSelect(fallback, [latitude, longitude]);
        } finally {
          setIsLocating(false);
        }
      },
      (err) => {
        setIsLocating(false);
        toast({ title: "Location error", description: err.message, variant: "destructive" });
      },
      { enableHighAccuracy: true, timeout: 10000 }
    );
  }, [onSelect, toast]);

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <label className="text-sm font-medium">{label}</label>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="h-7 text-xs gap-1 text-primary"
          onClick={useMyLocation}
          disabled={isLocating}
          data-testid={testId ? `${testId}-locate` : undefined}
        >
          {isLocating ? <Loader2 className="w-3 h-3 animate-spin" /> : <LocateFixed className="w-3 h-3" />}
          Use My Location
        </Button>
      </div>

      <div ref={containerRef} className="relative">
        <div className="relative">
          <MapPin className="absolute left-3 top-1/2 -translate-y-1/2 w-3.5 h-3.5 text-muted-foreground pointer-events-none" />
          <Input
            value={query}
            onChange={handleChange}
            onFocus={() => { if (suggestions.length > 0) setShowDropdown(true); }}
            placeholder={placeholder}
            className={`pl-8 pr-8 ${isResolved ? "border-green-500 bg-green-50/40" : ""}`}
            autoComplete="off"
            data-testid={testId}
          />
          <div className="absolute right-2 top-1/2 -translate-y-1/2 flex items-center gap-1">
            {isSearching && <Loader2 className="w-3.5 h-3.5 animate-spin text-muted-foreground" />}
            {query && (
              <button type="button" onClick={handleClear} className="text-muted-foreground hover:text-foreground">
                <X className="w-3.5 h-3.5" />
              </button>
            )}
          </div>
        </div>

        {showDropdown && suggestions.length > 0 && (
          <ul className="absolute z-[9999] w-full mt-1 bg-background border border-border rounded-lg shadow-xl overflow-hidden">
            {suggestions.map((s) => (
              <li key={s.place_id}>
                <button
                  type="button"
                  className="w-full text-left px-3 py-2.5 text-sm hover:bg-muted flex items-start gap-2 border-b border-border/50 last:border-0"
                  onMouseDown={(e) => { e.preventDefault(); handleSelect(s); }}
                >
                  <MapPin className="w-3.5 h-3.5 text-primary shrink-0 mt-0.5" />
                  <span className="line-clamp-2">{s.display_name}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {isResolved && coordinates && (
        <p className="text-xs text-muted-foreground flex items-center gap-1">
          <span className="w-1.5 h-1.5 rounded-full bg-green-500 inline-block" />
          Confirmed: {coordinates[0].toFixed(5)}, {coordinates[1].toFixed(5)}
        </p>
      )}
      {!isResolved && query.length > 0 && query.length < 3 && (
        <p className="text-xs text-muted-foreground">Type at least 3 characters to search</p>
      )}
    </div>
  );
}
