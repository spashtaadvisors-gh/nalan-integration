import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { StatusBadge } from "./StatusBadge";
import { MapPin, Package, Clock, Truck } from "lucide-react";
import { format } from "date-fns";

interface DeliveryCardProps {
  delivery: any;
  role: "customer" | "driver";
  onAction?: (action: string) => void;
  isLoading?: boolean;
}

export function DeliveryCard({ delivery, role, onAction, isLoading }: DeliveryCardProps) {
  const isDriver = role === "driver";
  
  return (
    <Card className="group overflow-hidden border-border/50 hover:shadow-lg hover:border-primary/20 transition-all duration-300">
      <div className="p-6">
        <div className="flex justify-between items-start mb-4">
          <div className="flex items-center gap-3">
            <div className="h-10 w-10 rounded-full bg-primary/10 flex items-center justify-center text-primary">
              <Package className="w-5 h-5" />
            </div>
            <div>
              <h3 className="font-bold text-lg leading-tight line-clamp-1">{delivery.description}</h3>
              <p className="text-sm text-muted-foreground mt-0.5">
                Created {delivery.createdAt ? format(new Date(delivery.createdAt), 'MMM d, h:mm a') : 'Just now'}
              </p>
            </div>
          </div>
          <div className="flex flex-col items-end gap-1">
            <span className="text-lg font-bold text-primary">
              ${(delivery.price / 100).toFixed(2)}
            </span>
            <StatusBadge status={delivery.status} />
          </div>
        </div>

        <div className="space-y-4 my-6 pl-3 border-l-2 border-border relative">
          <div className="relative">
            <div className="absolute -left-[19px] top-1 h-3 w-3 rounded-full border-2 border-green-500 bg-background" />
            <p className="text-xs font-medium text-muted-foreground uppercase tracking-wider mb-1">Pickup</p>
            <p className="text-sm font-medium">{delivery.pickupAddress}</p>
          </div>
          <div className="relative">
            <div className="absolute -left-[19px] top-1 h-3 w-3 rounded-full border-2 border-red-500 bg-background" />
            <p className="text-xs font-medium text-muted-foreground uppercase tracking-wider mb-1">Dropoff</p>
            <p className="text-sm font-medium">{delivery.dropoffAddress}</p>
          </div>
        </div>

        {isDriver && (
          <div className="flex gap-2 mt-4 pt-4 border-t border-border/50">
            {delivery.status === "pending" && (
              <Button 
                className="w-full bg-primary hover:bg-primary/90" 
                onClick={() => onAction?.("accept")}
                disabled={isLoading}
              >
                Accept Order
              </Button>
            )}
            {delivery.status === "assigned" && (
              <Button 
                className="w-full bg-purple-600 hover:bg-purple-700 text-white" 
                onClick={() => onAction?.("pickup")}
                disabled={isLoading}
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
