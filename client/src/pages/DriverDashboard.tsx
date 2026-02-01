import { useAuth } from "@/hooks/use-auth";
import { useDeliveries, useUpdateDelivery } from "@/hooks/use-deliveries";
import { useProfile } from "@/hooks/use-profiles";
import { DeliveryCard } from "@/components/DeliveryCard";
import { Button } from "@/components/ui/button";
import { LogOut, Map as MapIcon, List, RefreshCw } from "lucide-react";
import { useState } from "react";
import { MapContainer, TileLayer, Marker, Popup } from "react-leaflet";
import L from "leaflet";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useToast } from "@/hooks/use-toast";

// Define custom icons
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

export function DriverDashboard() {
  const { user, logout } = useAuth();
  const { data: profile } = useProfile();
  const { toast } = useToast();
  
  // Fetch ALL deliveries for the map/list
  // In a real app, we might filter pending via API, but here we get all to split them in UI
  const { data: allDeliveries, refetch, isLoading } = useDeliveries();
  const { mutate: updateStatus, isPending: isUpdating } = useUpdateDelivery();

  const myDeliveries = allDeliveries?.filter(d => d.driverId === user?.id) || [];
  const availableDeliveries = allDeliveries?.filter(d => d.status === 'pending') || [];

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
             <Button variant="outline" size="sm" onClick={() => refetch()}>
               <RefreshCw className="w-3 h-3 mr-2" /> Refresh
             </Button>
          </div>
          <div className="flex items-center gap-4">
            <span className="text-sm font-medium bg-green-100 text-green-800 px-2 py-0.5 rounded-full border border-green-200">
              Online
            </span>
            <Button variant="ghost" size="sm" onClick={() => logout()}>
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
                <TabsTrigger value="available">Available ({availableDeliveries.length})</TabsTrigger>
                <TabsTrigger value="mine">My Tasks ({myDeliveries.length})</TabsTrigger>
              </TabsList>
            </div>

            <TabsContent value="available" className="flex-1 overflow-y-auto p-4 space-y-4">
              {availableDeliveries.length === 0 ? (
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
            center={[40.7128, -74.0060]} 
            zoom={12} 
            style={{ height: "100%", width: "100%" }}
          >
             <TileLayer
                attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors'
                url="https://{s}.basemaps.cartocdn.com/light_all/{z}/{x}/{y}{r}.png"
              />
              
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
                      <p className="font-bold text-primary mt-2">${(d.price/100).toFixed(2)}</p>
                      <Button size="sm" className="w-full mt-2" onClick={() => handleAction(d.id, "accept")}>
                        Accept
                      </Button>
                    </div>
                  </Popup>
                </Marker>
              ))}

              {/* Show my active jobs */}
              {myDeliveries.filter(d => d.status !== 'delivered').map(d => (
                <>
                  <Marker 
                    key={`my-pickup-${d.id}`} 
                    position={[d.pickupLat, d.pickupLng]} 
                    icon={pickupIcon}
                    opacity={d.status === 'picked_up' ? 0.5 : 1}
                  >
                     <Popup>Pickup: {d.pickupAddress}</Popup>
                  </Marker>
                  <Marker 
                    key={`my-dropoff-${d.id}`} 
                    position={[d.dropoffLat, d.dropoffLng]} 
                    icon={dropoffIcon}
                  >
                     <Popup>Dropoff: {d.dropoffAddress}</Popup>
                  </Marker>
                </>
              ))}
          </MapContainer>
          
          <div className="absolute bottom-6 right-6 bg-white/90 backdrop-blur p-4 rounded-xl shadow-lg z-[1000] border border-border">
            <h4 className="font-bold text-sm mb-2">Map Legend</h4>
            <div className="space-y-2 text-xs">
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
