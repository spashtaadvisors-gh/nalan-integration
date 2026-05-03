import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { StatusBadge } from "./StatusBadge";
import { MapPin, Package, Truck, Navigation } from "lucide-react";
import { format } from "date-fns";
import { MapContainer, TileLayer, Marker, Popup } from "react-leaflet";
import L from "leaflet";

const pickupIcon = new L.Icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/markers/marker-icon-2x-green.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/0.7.7/images/marker-shadow.png',
  iconSize: [20, 33], iconAnchor: [10, 33], popupAnchor: [1, -28], shadowSize: [33, 33]
});

const dropoffIcon = new L.Icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/markers/marker-icon-2x-red.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/0.7.7/images/marker-shadow.png',
  iconSize: [20, 33], iconAnchor: [10, 33], popupAnchor: [1, -28], shadowSize: [33, 33]
});

const driverIcon = new L.Icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/markers/marker-icon-2x-blue.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/0.7.7/images/marker-shadow.png',
  iconSize: [20, 33], iconAnchor: [10, 33], popupAnchor: [1, -28], shadowSize: [33, 33]
});

interface DeliveryCardProps {
  delivery: any;
  role: "customer" | "driver";
  onAction?: (action: string) => void;
  isLoading?: boolean;
}

function TrackingMap({ delivery }: { delivery: any }) {
  const hasDriver = delivery.driverCurrentLat != null && delivery.driverCurrentLng != null;
  const center: [number, number] = hasDriver
    ? [delivery.driverCurrentLat, delivery.driverCurrentLng]
    : [delivery.pickupLat, delivery.pickupLng];

  return (
    <div className="rounded-lg overflow-hidden border border-border/50 h-40 relative z-0">
      <MapContainer
        center={center}
        zoom={13}
        scrollWheelZoom={false}
        zoomControl={false}
        attributionControl={false}
        style={{ height: "100%", width: "100%" }}
      >
        <TileLayer url="https://{s}.basemaps.cartocdn.com/light_all/{z}/{x}/{y}{r}.png" />

        <Marker position={[delivery.pickupLat, delivery.pickupLng]} icon={pickupIcon}>
          <Popup>Pickup: {delivery.pickupAddress}</Popup>
        </Marker>

        <Marker position={[delivery.dropoffLat, delivery.dropoffLng]} icon={dropoffIcon}>
          <Popup>Dropoff: {delivery.dropoffAddress}</Popup>
        </Marker>

        {hasDriver && (
          <Marker position={[delivery.driverCurrentLat, delivery.driverCurrentLng]} icon={driverIcon}>
            <Popup>Driver location</Popup>
          </Marker>
        )}
      </MapContainer>

      <div className="absolute bottom-2 left-2 z-[1000] flex gap-1.5 flex-wrap">
        <span className="bg-white/90 backdrop-blur text-xs px-1.5 py-0.5 rounded border border-border/50 flex items-center gap-1">
          <span className="w-2 h-2 rounded-full bg-green-500 inline-block" /> Pickup
        </span>
        <span className="bg-white/90 backdrop-blur text-xs px-1.5 py-0.5 rounded border border-border/50 flex items-center gap-1">
          <span className="w-2 h-2 rounded-full bg-red-500 inline-block" /> Dropoff
        </span>
        {hasDriver && (
          <span className="bg-white/90 backdrop-blur text-xs px-1.5 py-0.5 rounded border border-border/50 flex items-center gap-1">
            <span className="w-2 h-2 rounded-full bg-blue-500 inline-block" /> Driver
          </span>
        )}
      </div>
    </div>
  );
}

export function DeliveryCard({ delivery, role, onAction, isLoading }: DeliveryCardProps) {
  const isDriver = role === "driver";
  const isActiveForCustomer = role === "customer" && ['assigned', 'picked_up'].includes(delivery.status);
  const requesterLabel = delivery.customerName
    ? `${delivery.customerName}${delivery.customerLogin ? ` (${delivery.customerLogin})` : ""}`
    : delivery.customerLogin
      ? `(${delivery.customerLogin})`
      : null;

  return (
    <Card
      className="group overflow-hidden border-border/50 hover:shadow-lg hover:border-primary/20 transition-all duration-300"
      data-testid={`card-delivery-${delivery.id}`}
    >
      <div className="p-5">
        <div className="flex justify-between items-start mb-4">
          <div className="flex items-center gap-3">
            <div className="h-10 w-10 rounded-full bg-primary/10 flex items-center justify-center text-primary shrink-0">
              <Package className="w-5 h-5" />
            </div>
            <div>
              <h3 className="font-bold text-base leading-tight line-clamp-1">{delivery.description}</h3>
              <p className="text-xs text-muted-foreground mt-0.5">
                {delivery.createdAt ? format(new Date(delivery.createdAt), 'MMM d, h:mm a') : 'Just now'}
              </p>
            </div>
          </div>
          <div className="flex flex-col items-end gap-1 shrink-0 ml-2">
            <span className="text-lg font-bold text-primary" data-testid={`text-price-${delivery.id}`}>
              ${(delivery.price / 100).toFixed(2)}
            </span>
            <StatusBadge status={delivery.status} />
          </div>
        </div>

        <div className="space-y-3 my-4 pl-3 border-l-2 border-border relative">
          <div className="relative">
            <div className="absolute -left-[19px] top-1 h-3 w-3 rounded-full border-2 border-green-500 bg-background" />
            <p className="text-xs font-medium text-muted-foreground uppercase tracking-wider mb-0.5">Pickup</p>
            <p className="text-sm font-medium">{delivery.pickupAddress}</p>
          </div>
          <div className="relative">
            <div className="absolute -left-[19px] top-1 h-3 w-3 rounded-full border-2 border-red-500 bg-background" />
            <p className="text-xs font-medium text-muted-foreground uppercase tracking-wider mb-0.5">Dropoff</p>
            <p className="text-sm font-medium">{delivery.dropoffAddress}</p>
          </div>
        </div>

        {requesterLabel && (
          <div className="mb-3 text-xs text-muted-foreground">
            Ordered by <span className="font-medium text-foreground">{requesterLabel}</span>
          </div>
        )}

        {isActiveForCustomer && (
          <div className="mt-3">
            <p className="text-xs font-medium text-muted-foreground mb-1.5 flex items-center gap-1">
              <Navigation className="w-3 h-3 text-blue-500" />
              {delivery.driverCurrentLat != null ? "Live Driver Location" : "Route Map"}
            </p>
            <TrackingMap delivery={delivery} />
          </div>
        )}

        {isDriver && (
          <div className="flex gap-2 mt-4 pt-4 border-t border-border/50">
            {delivery.status === "pending" && (
              <Button
                className="w-full bg-primary hover:bg-primary/90"
                onClick={() => onAction?.("accept")}
                disabled={isLoading}
                data-testid={`button-accept-${delivery.id}`}
              >
                Accept Order
              </Button>
            )}
            {delivery.status === "assigned" && (
              <Button
                className="w-full bg-purple-600 hover:bg-purple-700 text-white"
                onClick={() => onAction?.("pickup")}
                disabled={isLoading}
                data-testid={`button-pickup-${delivery.id}`}
              >
                <Truck className="w-4 h-4 mr-2" />
                Confirm Pickup
              </Button>
            )}
            {delivery.status === "picked_up" && (
              <Button
                className="w-full bg-green-600 hover:bg-green-700 text-white"
                onClick={() => onAction?.("deliver")}
                disabled={isLoading}
                data-testid={`button-deliver-${delivery.id}`}
              >
                <MapPin className="w-4 h-4 mr-2" />
                Confirm Delivery
              </Button>
            )}
          </div>
        )}
      </div>
    </Card>
  );
}
