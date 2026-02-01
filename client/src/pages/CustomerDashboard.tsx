import { useAuth } from "@/hooks/use-auth";
import { useDeliveries } from "@/hooks/use-deliveries";
import { DeliveryCard } from "@/components/DeliveryCard";
import { CreateDeliveryDialog } from "@/components/CreateDeliveryDialog";
import { Button } from "@/components/ui/button";
import { LogOut, Package } from "lucide-react";
import { useState } from "react";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

export function CustomerDashboard() {
  const { user, logout } = useAuth();
  const [activeTab, setActiveTab] = useState("active");
  const { data: deliveries, isLoading } = useDeliveries({ role: "customer" });

  const activeDeliveries = deliveries?.filter(d => ['pending', 'assigned', 'picked_up'].includes(d.status)) || [];
  const pastDeliveries = deliveries?.filter(d => d.status === 'delivered') || [];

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
          <div className="flex items-center gap-4">
            <span className="text-sm text-muted-foreground hidden sm:inline">Welcome, {user?.firstName}</span>
            <Button variant="ghost" size="sm" onClick={() => logout()}>
              <LogOut className="w-4 h-4 mr-2" />
              Sign Out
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
          <CreateDeliveryDialog />
        </div>

        <Tabs defaultValue="active" className="space-y-6" onValueChange={setActiveTab}>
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
              <EmptyState />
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
    </div>
  );
}

function EmptyState() {
  return (
    <div className="text-center py-16 border-2 border-dashed border-border rounded-2xl bg-muted/10">
      <div className="inline-flex h-16 w-16 items-center justify-center rounded-full bg-muted mb-4">
        <Package className="h-8 w-8 text-muted-foreground" />
      </div>
      <h3 className="text-lg font-semibold mb-1">No active deliveries</h3>
      <p className="text-muted-foreground max-w-sm mx-auto mb-6">
        You don't have any ongoing delivery requests. Create one to get started.
      </p>
      <CreateDeliveryDialog />
    </div>
  );
}
