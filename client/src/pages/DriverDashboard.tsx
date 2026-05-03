import { useAuth } from "@/hooks/use-auth";
import { useDeliveries, useUpdateDelivery } from "@/hooks/use-deliveries";
import { useProfile, useUpdateProfile } from "@/hooks/use-profiles";
import { DeliveryCard } from "@/components/DeliveryCard";
import { Button } from "@/components/ui/button";
import { LogOut, RefreshCw, Navigation } from "lucide-react";
import { useState, useEffect, useRef } from "react";
import { MapContainer, TileLayer, Marker, Popup, useMap } from "react-leaflet";
import L from "leaflet";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useToast } from "@/hooks/use-toast";
import { Fragment } from "react";

const pickupIcon = new L.Icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/markers/marker-icon-2x-green.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/0.7.7/images/marker-shadow.png',
  iconSize: [25, 41],
  iconAnchor: [12, 41],
  popupAnchor: [1, -34],
  shadowSize: [41, 41]
});

const dropoffIcon = new L.Icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/markers/marker-icon-2x-red.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/0.7.7/images/marker-shadow.png',
  iconSize: [25, 41],
  iconAnchor: [12, 41],
  popupAnchor: [1, -34],
  shadowSize: [41, 41]
});

const driverIcon = new L.Icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/markers/marker-icon-2x-blue.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/0.7.7/images/marker-shadow.png',
  iconSize: [25, 41],
  iconAnchor: [12, 41],
  popupAnchor: [1, -34],
  shadowSize: [41, 41]
});

function MapCenterControl({ position }: { position: [number, number] | null }) {
  const map = useMap();
  useEffect(() => {
    if (position) {
      map.setView(position, map.getZoom());
    }
  }, [position, map]);
  return null;
}

export function DriverDashboard() {
  const { user, logout } = useAuth();
  const { data: profile } = useProfile();
  const { toast } = useToast();
  const { mutate: updateProfile } = useUpdateProfile();
  const watchIdRef = useRef<number | null>(null);
  const [driverPosition, setDriverPosition] = useState<[number, number] | null>(null);
  const [trackingActive, setTrackingActive] = useState(false);

  const { data: allDeliveries, refetch, isLoading } = useDeliveries();
  const { mutate: updateStatus, isPending: isUpdating } = useUpdateDelivery();

  const myDeliveries = allDeliveries?.filter(d => d.driverId === user?.id) || [];
  const availableDeliveries = allDeliveries?.filter(d => d.status === 'pending') || [];

  useEffect(() => {
    if (!navigator.geolocation) return;

    watchIdRef.current = navigator.geolocation.watchPosition(
      (pos) => {
        const coords: [number, number] = [pos.coords.latitude, pos.coords.longitude];
        setDriverPosition(coords);
        setTrackingActive(true);
        updateProfile({ currentLat: coords[0], currentLng: coords[1] });
      },
      (err) => {
        console.warn("Geolocation error:", err.message);
        setTrackingActive(false);
      },
      { enableHighAccuracy: true, maximumAge: 10000, timeout: 15000 }
    );

    return () => {
      if (watchIdRef.current !== null) {
        navigator.geolocation.clearWatch(watchIdRef.current);
      }
    };
  }, []);

  const handleAction = (id: number, action: string) => {
    if (action === "accept") {
      updateStatus({ id, status: "assigned", driverId: user?.id }, {
        onSuccess: () => toast({ title: "Accepted!", description: "Delivery assigned to you." })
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

  return (
    <div className="h-screen flex flex-col bg-background overflow-hidden">
      <header className="bg-background border-b border-border z-30 shrink-0">
        <div className="w-full px-4 h-16 flex items-center justify-between">
          <div className="flex items-center gap-4">
            <h1 className="font-display font-bold text-xl">Driver Panel</h1>
            <Button variant="outline" size="sm" onClick={() => refetch()} data-testid="button-refresh">
              <RefreshCw className="w-3 h-3 mr-2" /> Refresh
            </Button>
          </div>
          <div className="flex items-center gap-3">
            {trackingActive ? (
              <span
                data-testid="status-tracking"
                className="text-xs font-medium bg-blue-100 text-blue-800 px-2 py-0.5 rounded-full border border-blue-200 flex items-center gap-1"
              >
                <Navigation className="w-3 h-3" />
                Tracking Location
              </span>
            ) : (
              <span
                data-testid="status-tracking-off"
                className="text-xs font-medium bg-yellow-100 text-yellow-800 px-2 py-0.5 rounded-full border border-yellow-200"
              >
                Location Unavailable
              </span>
            )}
            <span className="text-sm font-medium bg-green-100 text-green-800 px-2 py-0.5 rounded-full border border-green-200">
              Online
            </span>
            <Button variant="ghost" size="sm" onClick={() => logout()} data-testid="button-logout">
              <LogOut className="w-4 h-4" />
            </Button>
          </div>
        </div>
      </header>

      <div className="flex-1 flex overflow-hidden">
        {/* Sidebar List */}
        <div className="w-full md:w-[400px] border-r border-border bg-muted/10 flex flex-col overflow-hidden">
          <Tabs defaultValue="available" className="flex-1 flex flex-col">
            <div className="p-4 pb-0">
              <TabsList className="w-full grid grid-cols-2">
                <TabsTrigger value="available" data-testid="tab-available">Available ({availableDeliveries.length})</TabsTrigger>
                <TabsTrigger value="mine" data-testid="tab-mine">My Tasks ({myDeliveries.length})</TabsTrigger>
              </TabsList>
            </div>

            <TabsContent value="available" className="flex-1 overflow-y-auto p-4 space-y-4">
              {isLoading ? (
                <div className="space-y-4">
                  {[1, 2].map(i => <div key={i} className="h-36 bg-muted animate-pulse rounded-xl" />)}
                </div>
              ) : availableDeliveries.length === 0 ? (
                <p className="text-center text-muted-foreground mt-8">No jobs available right now.</p>
              ) : (
                availableDeliveries.map(d => (
                  <DeliveryCard
                    key={d.id}
                    delivery={d}
                    role="driver"
                    onAction={(a) => handleAction(d.id, a)}
                    isLoading={isUpdating}
                  />
                ))
              )}
            </TabsContent>

            <TabsContent value="mine" className="flex-1 overflow-y-auto p-4 space-y-4">
              {myDeliveries.length === 0 ? (
                <p className="text-center text-muted-foreground mt-8">You haven't accepted any jobs.</p>
              ) : (
                myDeliveries.map(d => (
                  <DeliveryCard
                    key={d.id}
                    delivery={d}
                    role="driver"
                    onAction={(a) => handleAction(d.id, a)}
                    isLoading={isUpdating}
                  />
                ))
              )}
            </TabsContent>
          </Tabs>
        </div>

        {/* Map Area */}
        <div className="flex-1 hidden md:block relative bg-gray-100">
          <MapContainer
            center={driverPosition || [40.7128, -74.0060]}
            zoom={12}
            style={{ height: "100%", width: "100%" }}
          >
            <TileLayer
              attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors'
              url="https://{s}.basemaps.cartocdn.com/light_all/{z}/{x}/{y}{r}.png"
            />

            <MapCenterControl position={driverPosition} />

            {/* Driver's own position */}
            {driverPosition && (
              <Marker position={driverPosition} icon={driverIcon}>
                <Popup>
                  <div className="p-1">
                    <p className="font-bold text-sm">Your Location</p>
                    <p className="text-xs text-gray-500">{driverPosition[0].toFixed(5)}, {driverPosition[1].toFixed(5)}</p>
                  </div>
                </Popup>
              </Marker>
            )}

            {/* Show available jobs on map */}
            {availableDeliveries.map(d => (
              <Marker
                key={`pickup-${d.id}`}
                position={[d.pickupLat, d.pickupLng]}
                icon={pickupIcon}
              >
                <Popup>
                  <div className="p-2">
                    <h3 className="font-bold">{d.description}</h3>
                    <p className="text-sm">Pickup: {d.pickupAddress}</p>
                    <p className="font-bold text-primary mt-2">${(d.price / 100).toFixed(2)}</p>
                    <Button size="sm" className="w-full mt-2" onClick={() => handleAction(d.id, "accept")}>
                      Accept
                    </Button>
                  </div>
                </Popup>
              </Marker>
            ))}

            {/* Show my active jobs — pickup + dropoff markers */}
            {myDeliveries.filter(d => d.status !== 'delivered').map(d => (
              <Fragment key={`job-${d.id}`}>
                <Marker
                  position={[d.pickupLat, d.pickupLng]}
                  icon={pickupIcon}
                  opacity={d.status === 'picked_up' ? 0.5 : 1}
                >
                  <Popup>Pickup: {d.pickupAddress}</Popup>
                </Marker>
                <Marker
                  position={[d.dropoffLat, d.dropoffLng]}
                  icon={dropoffIcon}
                >
                  <Popup>Dropoff: {d.dropoffAddress}</Popup>
                </Marker>
              </Fragment>
            ))}
          </MapContainer>

          <div className="absolute bottom-6 right-6 bg-white/90 backdrop-blur p-4 rounded-xl shadow-lg z-[1000] border border-border">
            <h4 className="font-bold text-sm mb-2">Map Legend</h4>
            <div className="space-y-2 text-xs">
              <div className="flex items-center gap-2">
                <div className="w-3 h-3 rounded-full bg-blue-500" /> Your Position
              </div>
              <div className="flex items-center gap-2">
                <div className="w-3 h-3 rounded-full bg-green-500" /> Pickup Location
              </div>
              <div className="flex items-center gap-2">
                <div className="w-3 h-3 rounded-full bg-red-500" /> Dropoff Location
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
