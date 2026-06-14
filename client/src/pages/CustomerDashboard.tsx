import { useState, useEffect, useRef } from "react";
import { useAuth } from "@/hooks/use-auth";
import { useProfile, useSwitchRole } from "@/hooks/use-profiles";
import { useDeliveries } from "@/hooks/use-deliveries";
import { useCurrentLocation } from "@/hooks/use-location";
import { DeliveryCard } from "@/components/DeliveryCard";
import { CreateDeliveryDialog } from "@/components/CreateDeliveryDialog";
import { ProfileSheet } from "@/components/ProfileSheet";
import { Button } from "@/components/ui/button";
import { LogOut, Package, Truck, LocateFixed, Loader2, ChevronDown } from "lucide-react";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useToast } from "@/hooks/use-toast";

const STATUS_CHANGE_MESSAGES: Record<string, { title: string; description: string }> = {
  assigned: { title: "Driver on the way!", description: "A driver has accepted your delivery and will pick it up soon." },
  picked_up: { title: "Package picked up!", description: "Your package is now en route to the dropoff location." },
  delivered: { title: "Delivered!", description: "Your delivery has been completed. Thanks for using SwiftShift!" },
};

export function CustomerDashboard() {
  const { user, logout } = useAuth();
  const { toast } = useToast();
  const { data: profile } = useProfile();
  const { data: deliveries, isLoading } = useDeliveries({ role: "customer" });
  const location = useCurrentLocation();
  const [profileOpen, setProfileOpen] = useState(false);
  const { mutate: switchRole, isPending: isSwitching } = useSwitchRole();

  // Track delivery statuses to detect changes and fire toasts
  const prevStatusMapRef = useRef<Record<number, string>>({});
  const isFirstFetchRef = useRef(true);

  useEffect(() => {
    if (!deliveries) return;
    const currentMap: Record<number, string> = {};
    for (const d of deliveries) currentMap[d.id] = d.status;

    if (isFirstFetchRef.current) {
      prevStatusMapRef.current = currentMap;
      isFirstFetchRef.current = false;
      return;
    }

    for (const d of deliveries) {
      const prev = prevStatusMapRef.current[d.id];
      if (prev && prev !== d.status) {
        const msg = STATUS_CHANGE_MESSAGES[d.status];
        if (msg) {
          toast({
            title: msg.title,
            description: `"${d.description}" — ${msg.description}`,
          });
        }
      }
    }

    prevStatusMapRef.current = currentMap;
  }, [deliveries]);

  const activeDeliveries = deliveries?.filter(d => ['pending', 'assigned', 'picked_up'].includes(d.status)) || [];
  const pastDeliveries = deliveries?.filter(d => d.status === 'delivered') || [];

  // Prefer saved default address, fall back to live geolocation
  const initialPickup =
    profile?.defaultAddress && profile.defaultAddressLat && profile.defaultAddressLng
      ? { address: profile.defaultAddress, coords: [profile.defaultAddressLat, profile.defaultAddressLng] as [number, number] }
      : location.coords && location.address
        ? { address: location.address, coords: location.coords }
        : null;

  const displayName = profile?.displayName
    || [user?.firstName, user?.lastName].filter(Boolean).join(" ")
    || "Profile";

  return (
    <div className="min-h-screen bg-muted/20 pb-20">
      <header className="bg-background border-b border-border sticky top-0 z-30">
        <div className="max-w-5xl mx-auto px-4 sm:px-6 h-16 flex items-center justify-between">
          <h1 className="font-display font-bold text-xl flex items-center gap-2">
            <div className="bg-primary text-primary-foreground p-1 rounded">
              <Package className="w-4 h-4" />
            </div>
            My Deliveries
          </h1>

          {/* Role toggle — only when user has opted in */}
          {profile?.allowRoleSwitching !== false && <div className="flex items-center bg-muted rounded-full p-0.5 text-xs font-semibold ml-3">
            <button
              disabled
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-full bg-background text-foreground shadow-sm cursor-default"
              data-testid="role-toggle-customer-active"
            >
              <Package className="w-3 h-3" /> Customer
            </button>
            <button
              onClick={() => switchRole("driver")}
              disabled={isSwitching}
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-full text-muted-foreground hover:text-foreground transition-colors disabled:opacity-50"
              data-testid="role-toggle-driver"
            >
              {isSwitching ? <Loader2 className="w-3 h-3 animate-spin" /> : <Truck className="w-3 h-3" />}
              Driver
            </button>
          </div>}

          <div className="flex items-center gap-2">
            {location.isLocating ? (
              <span className="hidden sm:flex items-center gap-1.5 text-xs font-medium bg-yellow-50 text-yellow-700 border border-yellow-200 px-2 py-1 rounded-full" data-testid="status-locating">
                <Loader2 className="w-3 h-3 animate-spin" /> Getting location…
              </span>
            ) : location.coords ? (
              <span className="hidden sm:flex items-center gap-1.5 text-xs font-medium bg-green-50 text-green-700 border border-green-200 px-2 py-1 rounded-full" title={location.address ?? undefined} data-testid="status-location-found">
                <LocateFixed className="w-3 h-3" /> Location found
              </span>
            ) : null}

            <button
              onClick={() => setProfileOpen(true)}
              data-testid="button-open-profile"
              className="flex items-center gap-1.5 text-sm font-medium text-foreground hover:text-primary transition-colors px-2 py-1 rounded-lg hover:bg-muted/60"
            >
              <div className="w-7 h-7 rounded-full bg-primary/10 flex items-center justify-center text-primary text-xs font-bold">
                {displayName.charAt(0).toUpperCase()}
              </div>
              <span className="hidden sm:inline">{displayName}</span>
              <ChevronDown className="w-3 h-3 text-muted-foreground" />
            </button>

            <Button variant="ghost" size="sm" onClick={() => logout()} data-testid="button-logout">
              <LogOut className="w-4 h-4" />
            </Button>
          </div>
        </div>
      </header>

      <main className="max-w-5xl mx-auto px-4 sm:px-6 py-8">
        <div className="flex flex-col sm:flex-row justify-between items-start sm:items-center gap-4 mb-8">
          <div>
            <h2 className="text-2xl font-bold tracking-tight">Dashboard</h2>
            <p className="text-muted-foreground">Manage your pickup and delivery requests.</p>
          </div>
          <CreateDeliveryDialog initialPickup={initialPickup} />
        </div>

        <Tabs defaultValue="active" className="space-y-6">
          <TabsList className="bg-background border border-border/50 p-1 rounded-xl">
            <TabsTrigger value="active" className="rounded-lg data-[state=active]:bg-primary/10 data-[state=active]:text-primary">
              Active Orders ({activeDeliveries.length})
            </TabsTrigger>
            <TabsTrigger value="history" className="rounded-lg data-[state=active]:bg-primary/10 data-[state=active]:text-primary">
              History ({pastDeliveries.length})
            </TabsTrigger>
          </TabsList>

          <TabsContent value="active" className="space-y-4">
            {isLoading ? (
              <div className="grid md:grid-cols-2 gap-4">
                {[1, 2].map(i => <div key={i} className="h-48 bg-muted animate-pulse rounded-xl" />)}
              </div>
            ) : activeDeliveries.length === 0 ? (
              <EmptyState initialPickup={initialPickup} />
            ) : (
              <div className="grid md:grid-cols-2 gap-6">
                {activeDeliveries.map((delivery) => (
                  <DeliveryCard key={delivery.id} delivery={delivery} role="customer" />
                ))}
              </div>
            )}
          </TabsContent>

          <TabsContent value="history" className="space-y-4">
            {pastDeliveries.length === 0 ? (
              <div className="text-center py-12 text-muted-foreground">No past deliveries found.</div>
            ) : (
              <div className="grid md:grid-cols-2 gap-6">
                {pastDeliveries.map((delivery) => (
                  <DeliveryCard key={delivery.id} delivery={delivery} role="customer" />
                ))}
              </div>
            )}
          </TabsContent>
        </Tabs>
      </main>

      <ProfileSheet open={profileOpen} onOpenChange={setProfileOpen} />
    </div>
  );
}

function EmptyState({ initialPickup }: { initialPickup: { address: string; coords: [number, number] } | null }) {
  return (
    <div className="text-center py-16 border-2 border-dashed border-border rounded-2xl bg-muted/10">
      <div className="inline-flex h-16 w-16 items-center justify-center rounded-full bg-muted mb-4">
        <Package className="h-8 w-8 text-muted-foreground" />
      </div>
      <h3 className="text-lg font-semibold mb-1">No active deliveries</h3>
      <p className="text-muted-foreground max-w-sm mx-auto mb-6">
        You don't have any ongoing delivery requests. Create one to get started.
      </p>
      <CreateDeliveryDialog initialPickup={initialPickup} />
    </div>
  );
}
