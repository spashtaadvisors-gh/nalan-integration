import { useState, useEffect } from "react";
import { useAuth } from "@/hooks/use-auth";
import { useDeliveries, useUpdateDelivery, useClaimDelivery } from "@/hooks/use-deliveries";
import { useProfile, useUpdateProfile, useSwitchRole } from "@/hooks/use-profiles";
import { useWatchLocation } from "@/hooks/use-location";
import { DeliveryCard } from "@/components/DeliveryCard";
import { ProfileSheet } from "@/components/ProfileSheet";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { LogOut, RefreshCw, Navigation, Loader2, Power, PowerOff, ChevronDown, SlidersHorizontal, X, TrendingUp, DollarSign, Package, Truck } from "lucide-react";
import { MapContainer, TileLayer, Marker, Popup, useMap } from "react-leaflet";
import L from "leaflet";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useToast } from "@/hooks/use-toast";
import { Fragment } from "react";
import { haversineKm } from "@/lib/geo";

const pickupIcon = new L.Icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/markers/marker-icon-2x-green.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/0.7.7/images/marker-shadow.png',
  iconSize: [25, 41], iconAnchor: [12, 41], popupAnchor: [1, -34], shadowSize: [41, 41]
});

const dropoffIcon = new L.Icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/markers/marker-icon-2x-red.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/0.7.7/images/marker-shadow.png',
  iconSize: [25, 41], iconAnchor: [12, 41], popupAnchor: [1, -34], shadowSize: [41, 41]
});

const driverIcon = new L.Icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/markers/marker-icon-2x-blue.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/0.7.7/images/marker-shadow.png',
  iconSize: [25, 41], iconAnchor: [12, 41], popupAnchor: [1, -34], shadowSize: [41, 41]
});

function MapCenterControl({ position }: { position: [number, number] | null }) {
  const map = useMap();
  useEffect(() => {
    if (position) map.setView(position, map.getZoom());
  }, [position, map]);
  return null;
}

export function DriverDashboard() {
  const { user, logout } = useAuth();
  const { toast } = useToast();
  const location = useWatchLocation();
  const { data: profile } = useProfile();
  const { mutate: updateProfile, isPending: isTogglingAvailability } = useUpdateProfile();
  const { mutate: switchRole, isPending: isSwitching } = useSwitchRole();
  const [profileOpen, setProfileOpen] = useState(false);
  const [filtersOpen, setFiltersOpen] = useState(false);

  const { data: allDeliveries, refetch, isLoading } = useDeliveries();
  const { mutate: claimDelivery, isPending: isClaiming } = useClaimDelivery();
  const { mutate: updateStatus, isPending: isUpdating } = useUpdateDelivery();

  const isAvailable = profile?.isAvailable ?? false;
  const [radiusKm, setRadiusKm] = useState<string>("");
  const [maxWeightKg, setMaxWeightKg] = useState<string>("");

  useEffect(() => {
    if (profile) {
      const p = profile as any;
      setRadiusKm(p.serviceRadiusKm != null ? String(p.serviceRadiusKm) : "");
      setMaxWeightKg(p.maxWeightKg != null ? String(p.maxWeightKg) : "");
    }
  }, [profile?.id]);

  useEffect(() => {
    if (profile?.serviceRadiusKm == null && location.coords && radiusKm === "") {
      setRadiusKm("10");
    }
  }, [location.coords, profile?.serviceRadiusKm, radiusKm]);

  const parsedRadius = parseFloat(radiusKm);
  const parsedMaxWeight = parseFloat(maxWeightKg);
  const hasRadiusFilter = !isNaN(parsedRadius) && parsedRadius > 0;
  const hasWeightFilter = !isNaN(parsedMaxWeight) && parsedMaxWeight > 0;
  const filtersActive = hasRadiusFilter || hasWeightFilter;

  const myDeliveries = allDeliveries?.filter(d => d.driverId === user?.id) || [];
  const completedDeliveries = myDeliveries.filter(d => d.status === 'delivered');
  // 90% payout after 10% platform fee
  const totalEarningsCents = completedDeliveries.reduce((sum, d) => sum + Math.round(d.price * 0.9), 0);
  const activeJobCount = myDeliveries.filter(d => d.status !== 'delivered').length;
  const pendingDeliveries = isAvailable ? (allDeliveries?.filter(d => d.status === 'pending') || []) : [];
  const availableDeliveries = pendingDeliveries.filter(d => {
    if (hasRadiusFilter) {
      if (!location.coords) return false;
      const dist = haversineKm(location.coords[0], location.coords[1], d.pickupLat, d.pickupLng);
      if (dist > parsedRadius) return false;
    }
    if (hasWeightFilter) {
      const w = (d as any).weightKg;
      if (w != null && w > parsedMaxWeight) return false;
    }
    return true;
  });

  const displayName = profile?.displayName || [user?.firstName, user?.lastName].filter(Boolean).join(" ") || "Profile";

  const handleToggleAvailability = () => {
    const next = !isAvailable;
    updateProfile({ isAvailable: next }, {
      onSuccess: () => toast({
        title: next ? "You're now available" : "You're now offline",
        description: next ? "New delivery jobs will appear in your queue." : "You won't receive new job requests.",
      }),
    });
  };

  const handleAction = (id: number, action: string) => {
    if (action === "accept") {
      claimDelivery(id, {
        onSuccess: () => toast({ title: "Accepted!", description: "Delivery is now assigned to you." }),
        onError: (err: any) => {
          if (err?.status === 409) {
            toast({ title: "Already taken", description: "Another driver accepted this delivery just now. The list has been refreshed.", variant: "destructive" });
          } else {
            toast({ title: "Error", description: "Could not accept the delivery. Please try again.", variant: "destructive" });
          }
        },
      });
    } else if (action === "pickup") {
      updateStatus({ id, status: "picked_up" }, {
        onSuccess: () => toast({ title: "Picked Up", description: "Head to the dropoff location." })
      });
    } else if (action === "deliver") {
      updateStatus({ id, status: "delivered" }, {
        onSuccess: () => toast({ title: "Completed!", description: "Great work on the delivery." })
      });
    }
  };

  const clearFilters = () => {
    setRadiusKm("");
    setMaxWeightKg("");
  };

  return (
    <div className="h-screen flex flex-col bg-background overflow-hidden">
      <header className="bg-background border-b border-border z-30 shrink-0">
        <div className="w-full px-4 h-16 flex items-center justify-between">
          <div className="flex items-center gap-3">
            <h1 className="font-display font-bold text-xl">Driver Panel</h1>
            <Button variant="outline" size="sm" onClick={() => refetch()} data-testid="button-refresh">
              <RefreshCw className="w-3 h-3 mr-2" /> Refresh
            </Button>

            {/* Role toggle — only when user has opted in */}
            {profile?.allowRoleSwitching !== false && <div className="flex items-center bg-muted rounded-full p-0.5 text-xs font-semibold">
              <button
                onClick={() => switchRole("customer")}
                disabled={isSwitching}
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-full text-muted-foreground hover:text-foreground transition-colors disabled:opacity-50"
                data-testid="role-toggle-customer"
              >
                {isSwitching ? <Loader2 className="w-3 h-3 animate-spin" /> : <Package className="w-3 h-3" />}
                Customer
              </button>
              <button
                disabled
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-full bg-background text-foreground shadow-sm cursor-default"
                data-testid="role-toggle-driver-active"
              >
                <Truck className="w-3 h-3" /> Driver
              </button>
            </div>}
          </div>

          <div className="flex items-center gap-2">
            {location.isLocating ? (
              <span data-testid="status-locating" className="text-xs font-medium bg-yellow-50 text-yellow-700 border border-yellow-200 px-2 py-1 rounded-full hidden sm:flex items-center gap-1">
                <Loader2 className="w-3 h-3 animate-spin" /> Getting location…
              </span>
            ) : location.isTracking ? (
              <span data-testid="status-tracking" className="text-xs font-medium bg-blue-50 text-blue-700 border border-blue-200 px-2 py-1 rounded-full hidden sm:flex items-center gap-1" title={location.address ?? undefined}>
                <Navigation className="w-3 h-3" /> Tracking
              </span>
            ) : null}

            <button
              onClick={handleToggleAvailability}
              disabled={isTogglingAvailability}
              data-testid="button-toggle-availability"
              className={`flex items-center gap-1.5 px-3 py-1.5 rounded-full border text-xs font-semibold transition-all
                ${isAvailable ? "bg-green-500 text-white border-green-600 hover:bg-green-600" : "bg-muted text-muted-foreground border-border hover:bg-muted/80"}`}
            >
              {isTogglingAvailability ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : isAvailable ? <Power className="w-3.5 h-3.5" /> : <PowerOff className="w-3.5 h-3.5" />}
              {isAvailable ? "Available" : "Offline"}
            </button>

            <button
              onClick={() => setProfileOpen(true)}
              data-testid="button-open-profile"
              className="flex items-center gap-1.5 text-sm font-medium text-foreground hover:text-primary transition-colors px-2 py-1 rounded-lg hover:bg-muted/60"
            >
              <div className="w-7 h-7 rounded-full bg-primary/10 flex items-center justify-center text-primary text-xs font-bold">
                {displayName.charAt(0).toUpperCase()}
              </div>
              <span className="hidden sm:inline max-w-[100px] truncate">{displayName}</span>
              <ChevronDown className="w-3 h-3 text-muted-foreground" />
            </button>

            <Button variant="ghost" size="sm" onClick={() => logout()} data-testid="button-logout">
              <LogOut className="w-4 h-4" />
            </Button>
          </div>
        </div>
      </header>

      <div className="flex-1 flex overflow-hidden">
        <div className="w-full md:w-[400px] border-r border-border bg-muted/10 flex flex-col overflow-hidden">
          {isAvailable ? (
            <div className="px-4 py-2.5 bg-green-50 border-b border-green-200 flex items-center gap-2 text-sm text-green-800 shrink-0">
              <span className="w-2 h-2 rounded-full bg-green-500 animate-pulse shrink-0" />
              <span className="font-medium">You're available</span>
              <span className="text-green-600 text-xs">— new jobs will appear below</span>
            </div>
          ) : (
            <div className="px-4 py-2.5 bg-muted border-b border-border flex items-center gap-2 text-sm text-muted-foreground shrink-0">
              <PowerOff className="w-3.5 h-3.5 shrink-0" />
              <span>You're offline — toggle available to receive jobs</span>
            </div>
          )}

          {/* Earnings strip */}
          <div className="px-4 py-2.5 bg-background border-b border-border/50 flex items-center gap-4 shrink-0">
            <div className="flex items-center gap-2 text-xs">
              <div className="flex items-center gap-1 text-green-600">
                <DollarSign className="w-3.5 h-3.5" />
                <span className="font-semibold">${(totalEarningsCents / 100).toFixed(2)}</span>
              </div>
              <span className="text-muted-foreground">earned</span>
            </div>
            <div className="w-px h-4 bg-border" />
            <div className="flex items-center gap-2 text-xs">
              <div className="flex items-center gap-1 text-blue-600">
                <TrendingUp className="w-3.5 h-3.5" />
                <span className="font-semibold">{completedDeliveries.length}</span>
              </div>
              <span className="text-muted-foreground">completed</span>
            </div>
            {activeJobCount > 0 && (
              <>
                <div className="w-px h-4 bg-border" />
                <div className="text-xs text-muted-foreground">
                  <span className="font-semibold text-foreground">{activeJobCount}</span> active
                </div>
              </>
            )}
            {(profile?.displayName || profile?.phone) && (
              <div className="ml-auto flex items-center gap-3 text-xs text-muted-foreground">
                {profile.displayName && <span className="font-medium text-foreground">{profile.displayName}</span>}
                {profile.phone && <span>{profile.phone}</span>}
              </div>
            )}
          </div>

          {location.address && (
            <div className="px-4 py-2 bg-blue-50 border-b border-blue-100 text-xs text-blue-700 flex items-center gap-1.5 shrink-0">
              <Navigation className="w-3 h-3 shrink-0" />
              <span className="truncate">{location.address}</span>
            </div>
          )}

          <Tabs defaultValue="available" className="flex-1 flex flex-col overflow-hidden">
            <div className="p-4 pb-0 space-y-3">
              <TabsList className="w-full grid grid-cols-2">
                <TabsTrigger value="available" data-testid="tab-available">
                  Available ({availableDeliveries.length}{pendingDeliveries.length !== availableDeliveries.length ? `/${pendingDeliveries.length}` : ""})
                </TabsTrigger>
                <TabsTrigger value="mine" data-testid="tab-mine">
                  My Tasks ({myDeliveries.length})
                </TabsTrigger>
              </TabsList>

              {isAvailable && (
                <button
                  onClick={() => setFiltersOpen(v => !v)}
                  data-testid="button-toggle-filters"
                  className={`w-full flex items-center justify-between px-3 py-2 rounded-lg border text-xs font-medium transition-colors ${filtersActive ? "border-primary/40 bg-primary/5 text-primary" : "border-border bg-background text-muted-foreground hover:bg-muted/50"}`}
                >
                  <span className="flex items-center gap-1.5">
                    <SlidersHorizontal className="w-3.5 h-3.5" />
                    Filters
                    {filtersActive && (
                      <span className="ml-1 bg-primary text-primary-foreground rounded-full w-4 h-4 flex items-center justify-center text-[10px] font-bold">
                        {(hasRadiusFilter ? 1 : 0) + (hasWeightFilter ? 1 : 0)}
                      </span>
                    )}
                  </span>
                  <span className="text-muted-foreground">{filtersOpen ? "▲" : "▼"}</span>
                </button>
              )}

              {isAvailable && filtersOpen && (
                <div className="bg-muted/30 border border-border rounded-xl p-3 space-y-3">
                  <div className="flex items-center justify-between mb-1">
                    <p className="text-xs font-semibold text-foreground">Filter available orders</p>
                    {filtersActive && (
                      <button onClick={clearFilters} className="text-xs text-muted-foreground hover:text-foreground flex items-center gap-1" data-testid="button-clear-filters">
                        <X className="w-3 h-3" /> Clear
                      </button>
                    )}
                  </div>

                  <div className="grid grid-cols-2 gap-3">
                    <div className="space-y-1">
                      <Label className="text-xs text-muted-foreground">
                        Pickup radius
                        <span className="ml-1 text-[10px]">(from your live location)</span>
                      </Label>
                      <div className="relative">
                        <Input
                          type="number"
                          step="0.5"
                          min="0.5"
                          max="500"
                          placeholder="profile default"
                          className="h-8 text-xs pr-9"
                          value={radiusKm}
                          onChange={e => setRadiusKm(e.target.value)}
                          data-testid="input-filter-radius"
                        />
                        <span className="absolute right-2.5 top-1/2 -translate-y-1/2 text-[10px] text-muted-foreground">km</span>
                      </div>
                      {hasRadiusFilter && !location.coords && (
                        <p className="text-[10px] text-yellow-600">Enable location tracking to use radius filter.</p>
                      )}
                    </div>

                    <div className="space-y-1">
                      <Label className="text-xs text-muted-foreground">
                        Max package weight
                        <span className="ml-1 text-[10px]">(from your profile)</span>
                      </Label>
                      <div className="relative">
                        <Input
                          type="number"
                          step="0.5"
                          min="0.1"
                          max="5000"
                          placeholder="profile default"
                          className="h-8 text-xs pr-9"
                          value={maxWeightKg}
                          onChange={e => setMaxWeightKg(e.target.value)}
                          data-testid="input-filter-weight"
                        />
                        <span className="absolute right-2.5 top-1/2 -translate-y-1/2 text-[10px] text-muted-foreground">kg</span>
                      </div>
                    </div>
                  </div>

                  <p className="text-[11px] text-muted-foreground leading-relaxed">
                    {hasRadiusFilter && hasWeightFilter
                      ? `Showing pickups within ${parsedRadius} km · packages ≤ ${parsedMaxWeight} kg`
                      : hasRadiusFilter
                        ? `Showing pickups within ${parsedRadius} km from your location`
                        : hasWeightFilter
                          ? `Showing packages up to ${parsedMaxWeight} kg`
                          : "No filters active — showing all pending orders"}
                  </p>
                </div>
              )}
            </div>

            <TabsContent value="available" className="flex-1 overflow-y-auto p-4 space-y-4 mt-0">
              {!isAvailable ? (
                <div className="mt-8 text-center space-y-3">
                  <div className="inline-flex h-14 w-14 items-center justify-center rounded-full bg-muted">
                    <PowerOff className="w-6 h-6 text-muted-foreground" />
                  </div>
                  <p className="text-sm text-muted-foreground">You're currently offline.</p>
                  <button onClick={handleToggleAvailability} disabled={isTogglingAvailability} className="text-xs text-primary underline underline-offset-2 font-medium" data-testid="button-go-available">
                    Go available to see jobs
                  </button>
                </div>
              ) : isLoading ? (
                <div className="space-y-4">
                  {[1, 2].map(i => <div key={i} className="h-36 bg-muted animate-pulse rounded-xl" />)}
                </div>
              ) : availableDeliveries.length === 0 ? (
                <div className="mt-8 text-center space-y-2">
                  <p className="text-sm text-muted-foreground">
                    {filtersActive ? "No orders match your current filters." : "No jobs available right now."}
                  </p>
                  {filtersActive && pendingDeliveries.length > 0 && (
                    <button onClick={clearFilters} className="text-xs text-primary underline underline-offset-2 font-medium" data-testid="button-clear-filters-empty">
                      Clear filters to see {pendingDeliveries.length} pending order{pendingDeliveries.length > 1 ? "s" : ""}
                    </button>
                  )}
                </div>
              ) : (
                availableDeliveries.map(d => (
                  <DeliveryCard key={d.id} delivery={d} role="driver" onAction={(a) => handleAction(d.id, a)} isLoading={isClaiming || isUpdating} viewerCoords={location.coords} />
                ))
              )}
            </TabsContent>

            <TabsContent value="mine" className="flex-1 overflow-y-auto p-4 space-y-4 mt-0">
              {myDeliveries.filter(d => d.status !== 'delivered').length === 0 && completedDeliveries.length === 0 ? (
                <p className="text-center text-muted-foreground mt-8">You haven't accepted any jobs.</p>
              ) : (
                <>
                  {myDeliveries.filter(d => d.status !== 'delivered').length > 0 && (
                    <div className="space-y-4">
                      <p className="text-xs font-semibold text-muted-foreground uppercase tracking-wide">Active</p>
                      {myDeliveries.filter(d => d.status !== 'delivered').map(d => (
                        <DeliveryCard key={d.id} delivery={d} role="driver" onAction={(a) => handleAction(d.id, a)} isLoading={isClaiming || isUpdating} viewerCoords={location.coords} />
                      ))}
                    </div>
                  )}
                  {completedDeliveries.length > 0 && (
                    <div className="space-y-4 mt-4">
                      <p className="text-xs font-semibold text-muted-foreground uppercase tracking-wide">Completed ({completedDeliveries.length})</p>
                      {completedDeliveries.map(d => (
                        <DeliveryCard key={d.id} delivery={d} role="driver" isLoading={false} viewerCoords={location.coords} />
                      ))}
                    </div>
                  )}
                </>
              )}
            </TabsContent>
          </Tabs>
        </div>

        <div className="flex-1 hidden md:block relative bg-gray-100">
          <MapContainer center={location.coords ?? [40.7128, -74.006]} zoom={13} style={{ height: "100%", width: "100%" }}>
            <TileLayer
              attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors'
              url="https://{s}.basemaps.cartocdn.com/light_all/{z}/{x}/{y}{r}.png"
            />
            <MapCenterControl position={location.coords} />

            {location.coords && (
              <Marker position={location.coords} icon={driverIcon}>
                <Popup>
                  <div className="p-1">
                    <p className="font-bold text-sm">{displayName}</p>
                    <p className={`text-xs mt-0.5 font-medium ${isAvailable ? "text-green-600" : "text-gray-400"}`}>
                      {isAvailable ? "● Available" : "● Offline"}
                    </p>
                    {profile?.phone && <p className="text-xs text-gray-500 mt-0.5">{profile.phone}</p>}
                    {location.address && <p className="text-xs text-gray-400 mt-0.5 max-w-[160px]">{location.address}</p>}
                    {hasRadiusFilter && <p className="text-xs text-blue-600 mt-0.5">Radius: {parsedRadius} km</p>}
                  </div>
                </Popup>
              </Marker>
            )}

            {isAvailable && availableDeliveries.map(d => (
              <Marker key={`pickup-${d.id}`} position={[d.pickupLat, d.pickupLng]} icon={pickupIcon}>
                <Popup>
                  <div className="p-2">
                    <h3 className="font-bold text-sm">{d.description}</h3>
                    <p className="text-xs mt-1">Pickup: {d.pickupAddress}</p>
                    {(d as any).weightKg != null && (
                      <p className="text-xs text-muted-foreground mt-0.5">Weight: {(d as any).weightKg} kg</p>
                    )}
                    {location.coords && (
                      <p className="text-xs text-blue-600 mt-0.5">
                        {haversineKm(location.coords[0], location.coords[1], d.pickupLat, d.pickupLng).toFixed(1)} km away
                      </p>
                    )}
                    <p className="font-bold text-primary mt-1">${(d.price / 100).toFixed(2)}</p>
                    <Button size="sm" className="w-full mt-2" onClick={() => handleAction(d.id, "accept")}>Accept</Button>
                  </div>
                </Popup>
              </Marker>
            ))}

            {myDeliveries.filter(d => d.status !== 'delivered').map(d => (
              <Fragment key={`job-${d.id}`}>
                <Marker position={[d.pickupLat, d.pickupLng]} icon={pickupIcon} opacity={d.status === 'picked_up' ? 0.5 : 1}>
                  <Popup>Pickup: {d.pickupAddress}</Popup>
                </Marker>
                <Marker position={[d.dropoffLat, d.dropoffLng]} icon={dropoffIcon}>
                  <Popup>Dropoff: {d.dropoffAddress}</Popup>
                </Marker>
              </Fragment>
            ))}
          </MapContainer>

          {!isAvailable && (
            <div className="absolute inset-0 bg-black/10 flex items-center justify-center z-[999] pointer-events-none">
              <div className="bg-white/95 backdrop-blur rounded-2xl px-6 py-4 shadow-xl text-center pointer-events-auto">
                <PowerOff className="w-8 h-8 text-muted-foreground mx-auto mb-2" />
                <p className="font-semibold text-sm mb-1">You're offline</p>
                <p className="text-xs text-muted-foreground mb-3">Toggle available to start receiving jobs</p>
                <button
                  onClick={handleToggleAvailability}
                  disabled={isTogglingAvailability}
                  className="bg-green-500 hover:bg-green-600 text-white text-xs font-semibold px-4 py-2 rounded-lg transition-colors flex items-center gap-1.5 mx-auto"
                >
                  {isTogglingAvailability ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Power className="w-3.5 h-3.5" />}
                  Go Available
                </button>
              </div>
            </div>
          )}

          <div className="absolute bottom-6 right-6 bg-white/90 backdrop-blur p-4 rounded-xl shadow-lg z-[1000] border border-border">
            <h4 className="font-bold text-sm mb-2">Map Legend</h4>
            <div className="space-y-1.5 text-xs">
              <div className="flex items-center gap-2"><div className="w-3 h-3 rounded-full bg-blue-500" /> Your Position</div>
              <div className="flex items-center gap-2"><div className="w-3 h-3 rounded-full bg-green-500" /> Pickup</div>
              <div className="flex items-center gap-2"><div className="w-3 h-3 rounded-full bg-red-500" /> Dropoff</div>
            </div>
          </div>
        </div>
      </div>

      <ProfileSheet open={profileOpen} onOpenChange={setProfileOpen} />
    </div>
  );
}
