import { useState } from "react";
import { useAuth } from "@/hooks/use-auth";
import {
  useAdminStats,
  useAdminDeliveries,
  useAdminUsers,
  useAdminUpdateDelivery,
  useAdminDeleteDelivery,
  useAdminUpdateUserRole,
  type AdminDelivery,
  type AdminUser,
} from "@/hooks/use-admin";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  LogOut,
  ShieldCheck,
  Package,
  Users,
  Truck,
  AlertTriangle,
  CheckCircle2,
  Clock,
  Trash2,
  UserX,
  RefreshCw,
  Loader2,
} from "lucide-react";
import { useToast } from "@/hooks/use-toast";

const STATUS_LABELS: Record<string, string> = {
  pending: "Pending",
  assigned: "Assigned",
  picked_up: "Picked Up",
  delivered: "Delivered",
};

const STATUS_COLORS: Record<string, string> = {
  pending: "bg-yellow-100 text-yellow-800 border-yellow-200",
  assigned: "bg-blue-100 text-blue-800 border-blue-200",
  picked_up: "bg-purple-100 text-purple-800 border-purple-200",
  delivered: "bg-green-100 text-green-800 border-green-200",
};

const ROLE_COLORS: Record<string, string> = {
  customer: "bg-gray-100 text-gray-700 border-gray-200",
  driver: "bg-blue-100 text-blue-700 border-blue-200",
  admin: "bg-red-100 text-red-700 border-red-200",
};

function StatCard({ icon: Icon, label, value, className }: {
  icon: any; label: string; value: number | string; className?: string;
}) {
  return (
    <div className={`bg-background border border-border rounded-xl p-5 flex items-center gap-4 ${className ?? ""}`}>
      <div className="p-3 rounded-lg bg-muted">
        <Icon className="w-5 h-5 text-foreground" />
      </div>
      <div>
        <p className="text-2xl font-bold">{value}</p>
        <p className="text-sm text-muted-foreground">{label}</p>
      </div>
    </div>
  );
}

export function AdminDashboard() {
  const { user, logout } = useAuth();
  const { toast } = useToast();
  const { data: stats, isLoading: statsLoading } = useAdminStats();
  const { data: deliveries, isLoading: deliveriesLoading, refetch: refetchDeliveries } = useAdminDeliveries();
  const { data: users, isLoading: usersLoading } = useAdminUsers();
  const { mutate: updateDelivery, isPending: isUpdating } = useAdminUpdateDelivery();
  const { mutate: deleteDelivery, isPending: isDeleting } = useAdminDeleteDelivery();
  const { mutate: updateRole, isPending: isRoleUpdating } = useAdminUpdateUserRole();

  const [statusFilter, setStatusFilter] = useState<string>("all");
  const [deletingId, setDeletingId] = useState<number | null>(null);

  const filteredDeliveries = (deliveries ?? []).filter(d =>
    statusFilter === "all" ? true : d.status === statusFilter
  );

  const hangingDeliveries = (deliveries ?? []).filter(
    d => d.status === "assigned" || d.status === "picked_up"
  );

  const handleReconcileAll = () => {
    if (hangingDeliveries.length === 0) return;
    hangingDeliveries.forEach(d => {
      updateDelivery({ id: d.id, status: "pending", driverId: null });
    });
    toast({
      title: "Reconciliation complete",
      description: `Reset ${hangingDeliveries.length} hanging deliveries back to pending.`,
    });
  };

  const handleStatusChange = (id: number, status: string) => {
    updateDelivery({ id, status: status as any }, {
      onSuccess: () => toast({ title: "Status updated", description: `Delivery #${id} is now ${STATUS_LABELS[status]}.` }),
    });
  };

  const handleUnassign = (id: number) => {
    updateDelivery({ id, status: "pending", driverId: null }, {
      onSuccess: () => toast({ title: "Driver unassigned", description: `Delivery #${id} returned to pending pool.` }),
    });
  };

  const handleDelete = (id: number) => {
    setDeletingId(id);
    deleteDelivery(id, {
      onSuccess: () => {
        toast({ title: "Deleted", description: `Delivery #${id} removed.` });
        setDeletingId(null);
      },
    });
  };

  const handleRoleChange = (userId: string, role: string) => {
    updateRole({ userId, role }, {
      onSuccess: () => toast({ title: "Role updated", description: `User role changed to ${role}.` }),
    });
  };

  return (
    <div className="min-h-screen bg-muted/20">
      {/* Header */}
      <header className="bg-background border-b border-border sticky top-0 z-30">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 h-16 flex items-center justify-between">
          <div className="flex items-center gap-2">
            <div className="bg-red-600 text-white p-1.5 rounded">
              <ShieldCheck className="w-4 h-4" />
            </div>
            <h1 className="font-bold text-xl">Admin Dashboard</h1>
            <Badge className="bg-red-100 text-red-700 border-red-200 text-xs ml-1">ADMIN</Badge>
          </div>
          <div className="flex items-center gap-3">
            <span className="text-sm text-muted-foreground hidden sm:inline">{user?.firstName}</span>
            <Button variant="ghost" size="sm" onClick={() => logout()} data-testid="button-logout">
              <LogOut className="w-4 h-4 mr-2" /> Sign Out
            </Button>
          </div>
        </div>
      </header>

      <main className="max-w-7xl mx-auto px-4 sm:px-6 py-8 space-y-8">

        {/* Stats */}
        <div>
          <h2 className="text-lg font-semibold mb-4">System Overview</h2>
          {statsLoading ? (
            <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
              {[1,2,3,4].map(i => <div key={i} className="h-24 bg-muted animate-pulse rounded-xl" />)}
            </div>
          ) : (
            <>
              <div className="grid grid-cols-2 md:grid-cols-4 gap-4 mb-4">
                <StatCard icon={Package} label="Total Deliveries" value={stats?.totalDeliveries ?? 0} />
                <StatCard icon={Clock} label="Pending" value={stats?.pending ?? 0} />
                <StatCard icon={Truck} label="In Progress" value={(stats?.assigned ?? 0) + (stats?.pickedUp ?? 0)} />
                <StatCard icon={CheckCircle2} label="Delivered" value={stats?.delivered ?? 0} />
              </div>
              <div className="grid grid-cols-2 md:grid-cols-3 gap-4">
                <StatCard icon={Users} label="Total Users" value={stats?.totalUsers ?? 0} />
                <StatCard icon={Truck} label="Drivers" value={stats?.totalDrivers ?? 0} />
                <StatCard
                  icon={AlertTriangle}
                  label="Hanging Deliveries"
                  value={stats?.hangingDeliveries ?? 0}
                  className={(stats?.hangingDeliveries ?? 0) > 0 ? "border-yellow-300 bg-yellow-50" : ""}
                />
              </div>
            </>
          )}
        </div>

        {/* Hanging deliveries alert */}
        {(stats?.hangingDeliveries ?? 0) > 0 && (
          <div className="flex items-center justify-between bg-yellow-50 border border-yellow-300 rounded-xl px-5 py-4">
            <div className="flex items-center gap-3">
              <AlertTriangle className="w-5 h-5 text-yellow-600 shrink-0" />
              <div>
                <p className="font-semibold text-yellow-800">
                  {stats?.hangingDeliveries} hanging {stats?.hangingDeliveries === 1 ? "delivery" : "deliveries"}
                </p>
                <p className="text-sm text-yellow-700">
                  Deliveries stuck in "assigned" or "picked up" with no resolution. Reset them to pending so a driver can pick them up again.
                </p>
              </div>
            </div>
            <Button
              variant="outline"
              className="border-yellow-400 text-yellow-800 hover:bg-yellow-100 shrink-0"
              onClick={handleReconcileAll}
              disabled={isUpdating}
              data-testid="button-reconcile-all"
            >
              {isUpdating ? <Loader2 className="w-4 h-4 animate-spin mr-2" /> : <RefreshCw className="w-4 h-4 mr-2" />}
              Reconcile All
            </Button>
          </div>
        )}

        {/* Main tabs */}
        <Tabs defaultValue="deliveries" className="space-y-6">
          <TabsList className="bg-background border border-border/50 p-1 rounded-xl">
            <TabsTrigger value="deliveries" data-testid="tab-deliveries">
              Deliveries ({deliveries?.length ?? 0})
            </TabsTrigger>
            <TabsTrigger value="users" data-testid="tab-users">
              Users ({users?.length ?? 0})
            </TabsTrigger>
          </TabsList>

          {/* Deliveries tab */}
          <TabsContent value="deliveries" className="space-y-4">
            <div className="flex items-center justify-between gap-4 flex-wrap">
              <div className="flex items-center gap-2">
                <Select value={statusFilter} onValueChange={setStatusFilter}>
                  <SelectTrigger className="w-40" data-testid="select-status-filter">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">All Statuses</SelectItem>
                    <SelectItem value="pending">Pending</SelectItem>
                    <SelectItem value="assigned">Assigned</SelectItem>
                    <SelectItem value="picked_up">Picked Up</SelectItem>
                    <SelectItem value="delivered">Delivered</SelectItem>
                  </SelectContent>
                </Select>
                <span className="text-sm text-muted-foreground">{filteredDeliveries.length} records</span>
              </div>
              <Button variant="outline" size="sm" onClick={() => refetchDeliveries()} data-testid="button-refresh-deliveries">
                <RefreshCw className="w-3 h-3 mr-2" /> Refresh
              </Button>
            </div>

            {deliveriesLoading ? (
              <div className="space-y-3">
                {[1,2,3].map(i => <div key={i} className="h-20 bg-muted animate-pulse rounded-xl" />)}
              </div>
            ) : filteredDeliveries.length === 0 ? (
              <div className="text-center py-12 text-muted-foreground border-2 border-dashed border-border rounded-xl">
                No deliveries found.
              </div>
            ) : (
              <div className="space-y-3">
                {filteredDeliveries.map(d => (
                  <DeliveryRow
                    key={d.id}
                    delivery={d}
                    onStatusChange={handleStatusChange}
                    onUnassign={handleUnassign}
                    onDelete={handleDelete}
                    isDeleting={isDeleting && deletingId === d.id}
                    isUpdating={isUpdating}
                  />
                ))}
              </div>
            )}
          </TabsContent>

          {/* Users tab */}
          <TabsContent value="users" className="space-y-3">
            {usersLoading ? (
              <div className="space-y-3">
                {[1,2,3].map(i => <div key={i} className="h-16 bg-muted animate-pulse rounded-xl" />)}
              </div>
            ) : (users ?? []).length === 0 ? (
              <div className="text-center py-12 text-muted-foreground border-2 border-dashed border-border rounded-xl">
                No users found.
              </div>
            ) : (
              <div className="space-y-3">
                {(users ?? []).map(u => (
                  <UserRow key={u.id} user={u} onRoleChange={handleRoleChange} isUpdating={isRoleUpdating} />
                ))}
              </div>
            )}
          </TabsContent>
        </Tabs>
      </main>
    </div>
  );
}

function DeliveryRow({
  delivery: d, onStatusChange, onUnassign, onDelete, isDeleting, isUpdating,
}: {
  delivery: AdminDelivery;
  onStatusChange: (id: number, status: string) => void;
  onUnassign: (id: number) => void;
  onDelete: (id: number) => void;
  isDeleting: boolean;
  isUpdating: boolean;
}) {
  const isHanging = d.status === "assigned" || d.status === "picked_up";

  return (
    <div
      className={`bg-background border rounded-xl p-4 flex flex-col sm:flex-row sm:items-center gap-4 ${isHanging ? "border-yellow-300" : "border-border"}`}
      data-testid={`row-delivery-${d.id}`}
    >
      <div className="flex-1 min-w-0">
        <div className="flex items-center gap-2 flex-wrap mb-1">
          <span className="font-semibold text-sm">#{d.id}</span>
          <span
            className={`text-xs font-medium px-2 py-0.5 rounded-full border ${STATUS_COLORS[d.status] ?? ""}`}
            data-testid={`status-delivery-${d.id}`}
          >
            {STATUS_LABELS[d.status]}
          </span>
          {isHanging && (
            <span className="text-xs font-medium px-2 py-0.5 rounded-full border bg-yellow-100 text-yellow-700 border-yellow-300">
              ⚠ Hanging
            </span>
          )}
          <span className="text-sm font-semibold text-primary">${(d.price / 100).toFixed(2)}</span>
        </div>
        <p className="text-sm text-foreground truncate">{d.description}</p>
        <div className="text-xs text-muted-foreground mt-1 space-y-0.5">
          <p><span className="font-medium">Customer:</span> {d.customerName ?? d.customerId}</p>
          <p><span className="font-medium">Driver:</span> {d.driverName ?? (d.driverId ? d.driverId : "Unassigned")}</p>
          <p className="truncate"><span className="font-medium">Pickup:</span> {d.pickupAddress}</p>
        </div>
      </div>

      <div className="flex items-center gap-2 flex-wrap shrink-0">
        <Select value={d.status} onValueChange={(v) => onStatusChange(d.id, v)} disabled={isUpdating}>
          <SelectTrigger className="h-8 w-36 text-xs" data-testid={`select-status-${d.id}`}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="pending">Pending</SelectItem>
            <SelectItem value="assigned">Assigned</SelectItem>
            <SelectItem value="picked_up">Picked Up</SelectItem>
            <SelectItem value="delivered">Delivered</SelectItem>
          </SelectContent>
        </Select>

        {d.driverId && (
          <Button
            variant="outline"
            size="sm"
            className="h-8 text-xs"
            onClick={() => onUnassign(d.id)}
            disabled={isUpdating}
            data-testid={`button-unassign-${d.id}`}
          >
            <UserX className="w-3 h-3 mr-1" /> Unassign
          </Button>
        )}

        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button
              variant="ghost"
              size="sm"
              className="h-8 text-destructive hover:text-destructive hover:bg-destructive/10"
              data-testid={`button-delete-${d.id}`}
            >
              {isDeleting ? <Loader2 className="w-3 h-3 animate-spin" /> : <Trash2 className="w-3 h-3" />}
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Delete delivery #{d.id}?</AlertDialogTitle>
              <AlertDialogDescription>
                This will permanently remove the delivery "{d.description}". This cannot be undone.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction
                className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                onClick={() => onDelete(d.id)}
              >
                Delete
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </div>
    </div>
  );
}

function UserRow({
  user: u, onRoleChange, isUpdating,
}: {
  user: AdminUser;
  onRoleChange: (userId: string, role: string) => void;
  isUpdating: boolean;
}) {
  const name = [u.firstName, u.lastName].filter(Boolean).join(" ") || "Unknown";
  return (
    <div
      className="bg-background border border-border rounded-xl px-4 py-3 flex items-center gap-4 flex-wrap"
      data-testid={`row-user-${u.id}`}
    >
      <div className="flex-1 min-w-0">
        <p className="font-medium text-sm">{name}</p>
        <p className="text-xs text-muted-foreground truncate">{u.email ?? u.id}</p>
        {(u.currentLat && u.currentLng) ? (
          <p className="text-xs text-muted-foreground mt-0.5">
            📍 {u.currentLat.toFixed(4)}, {u.currentLng.toFixed(4)}
          </p>
        ) : null}
      </div>
      <div className="flex items-center gap-2 shrink-0">
        <span className={`text-xs font-medium px-2 py-0.5 rounded-full border ${ROLE_COLORS[u.role] ?? ""}`}>
          {u.role}
        </span>
        <Select value={u.role} onValueChange={(v) => onRoleChange(u.id, v)} disabled={isUpdating}>
          <SelectTrigger className="h-8 w-28 text-xs" data-testid={`select-role-${u.id}`}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="customer">Customer</SelectItem>
            <SelectItem value="driver">Driver</SelectItem>
            <SelectItem value="admin">Admin</SelectItem>
          </SelectContent>
        </Select>
      </div>
    </div>
  );
}
