import { useState } from "react";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { StatusBadge } from "./StatusBadge";
import { MapPin, Package, Truck, Navigation, X, Loader2, MessageSquare } from "lucide-react";
import { format } from "date-fns";
import { MapContainer, TileLayer, Marker, Popup } from "react-leaflet";
import L from "leaflet";
import { useCancelDelivery } from "@/hooks/use-deliveries";
import { useToast } from "@/hooks/use-toast";
import { haversineKm } from "@/lib/geo";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";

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
  viewerCoords?: [number, number] | null;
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

export function DeliveryCard({ delivery, role, onAction, isLoading, viewerCoords }: DeliveryCardProps) {
  const isDriver = role === "driver";
  const isCustomer = role === "customer";
  const isActiveForCustomer = isCustomer && ['assigned', 'picked_up'].includes(delivery.status);
  const canCustomerCancel = isCustomer && delivery.status === 'pending' && !delivery.driverId;

  // Distance from viewer (driver) to pickup
  const distToPickup = viewerCoords
    ? haversineKm(viewerCoords[0], viewerCoords[1], delivery.pickupLat, delivery.pickupLng)
    : null;
  const distToDropoff = viewerCoords && delivery.status !== 'pending'
    ? haversineKm(viewerCoords[0], viewerCoords[1], delivery.dropoffLat, delivery.dropoffLng)
    : null;
  const { toast } = useToast();
  const { mutate: cancelDelivery, isPending: isCancelling } = useCancelDelivery();
  const [cancelOpen, setCancelOpen] = useState(false);

  const requesterLabel = delivery.customerName
    ? `${delivery.customerName}${delivery.customerLogin ? ` (${delivery.customerLogin})` : ""}`
    : delivery.customerLogin
      ? `(${delivery.customerLogin})`
      : null;

  const handleCancel = () => {
    cancelDelivery(delivery.id, {
      onSuccess: () => {
        setCancelOpen(false);
        toast({ title: "Delivery cancelled", description: "Your request has been removed." });
      },
      onError: (err: any) => {
        setCancelOpen(false);
        if (err?.status === 409) {
          toast({ title: "Can't cancel", description: "A driver already accepted this delivery.", variant: "destructive" });
        } else {
          toast({ title: "Error", description: "Failed to cancel delivery.", variant: "destructive" });
        }
      },
    });
  };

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
            {isDriver && distToPickup != null && delivery.status === 'pending' && (
              <span className="text-[10px] font-medium text-blue-600 bg-blue-50 border border-blue-200 px-1.5 py-0.5 rounded-full flex items-center gap-0.5">
                <Navigation className="w-2.5 h-2.5" />{distToPickup.toFixed(1)} km
              </span>
            )}
            {isDriver && distToDropoff != null && delivery.status === 'picked_up' && (
              <span className="text-[10px] font-medium text-purple-600 bg-purple-50 border border-purple-200 px-1.5 py-0.5 rounded-full flex items-center gap-0.5">
                <MapPin className="w-2.5 h-2.5" />{distToDropoff.toFixed(1)} km to drop
              </span>
            )}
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

        {((delivery as any).weightKg != null || (delivery as any).notes) && (
          <div className="flex flex-wrap gap-3 mb-3">
            {(delivery as any).weightKg != null && (
              <p className="text-xs text-muted-foreground">
                Weight: <span className="font-medium text-foreground">{(delivery as any).weightKg} kg</span>
              </p>
            )}
            {(delivery as any).notes && (
              <p className="text-xs text-muted-foreground flex items-start gap-1">
                <MessageSquare className="w-3 h-3 mt-0.5 shrink-0 text-blue-400" />
                <span className="italic">{(delivery as any).notes}</span>
              </p>
            )}
          </div>
        )}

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

        {canCustomerCancel && (
          <div className="mt-4 pt-4 border-t border-border/50">
            <AlertDialog open={cancelOpen} onOpenChange={setCancelOpen}>
              <AlertDialogTrigger asChild>
                <Button
                  variant="outline"
                  size="sm"
                  className="text-destructive border-destructive/30 hover:bg-destructive/5 hover:border-destructive/50"
                  disabled={isCancelling}
                  data-testid={`button-cancel-${delivery.id}`}
                >
                  {isCancelling
                    ? <Loader2 className="w-3.5 h-3.5 animate-spin mr-2" />
                    : <X className="w-3.5 h-3.5 mr-2" />}
                  Cancel Request
                </Button>
              </AlertDialogTrigger>
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>Cancel this delivery?</AlertDialogTitle>
                  <AlertDialogDescription>
                    This will remove your delivery request. Once a driver accepts it, cancellation is no longer possible.
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>Keep it</AlertDialogCancel>
                  <AlertDialogAction
                    onClick={handleCancel}
                    className="bg-destructive hover:bg-destructive/90"
                    data-testid={`button-confirm-cancel-${delivery.id}`}
                  >
                    Yes, cancel
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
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
