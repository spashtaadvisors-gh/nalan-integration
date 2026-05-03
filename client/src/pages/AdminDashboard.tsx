import { useState } from "react";
import { useAuth } from "@/hooks/use-auth";
import {
  useAdminStats,
  useAdminDeliveries,
  useAdminUsers,
  useAdminTransactions,
  useAdminBreakdown,
  useAdminUpdateDelivery,
  useAdminDeleteDelivery,
  useAdminUpdateUserRole,
  type AdminDelivery,
  type AdminUser,
  type AdminTransaction,
} from "@/hooks/use-admin";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from "@/components/ui/alert-dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { LogOut, ShieldCheck, Package, Users, Truck, AlertTriangle, CheckCircle2, Clock, Trash2, UserX, RefreshCw, Loader2, Receipt, Search, X } from "lucide-react";
import { useToast } from "@/hooks/use-toast";

const STATUS_LABELS: Record<string, string> = { pending: "Pending", assigned: "Assigned", picked_up: "Picked Up", delivered: "Delivered" };
const STATUS_COLORS: Record<string, string> = { pending: "bg-yellow-100 text-yellow-800 border-yellow-200", assigned: "bg-blue-100 text-blue-800 border-blue-200", picked_up: "bg-purple-100 text-purple-800 border-purple-200", delivered: "bg-green-100 text-green-800 border-green-200" };
const ROLE_COLORS: Record<string, string> = { customer: "bg-gray-100 text-gray-700 border-gray-200", driver: "bg-blue-100 text-blue-700 border-blue-200", admin: "bg-red-100 text-red-700 border-red-200" };

function StatCard({ icon: Icon, label, value, className }: { icon: any; label: string; value: number | string; className?: string; }) {
  return (
    <button type="button" className={`w-full text-left bg-background border border-border rounded-xl p-5 flex items-center gap-4 ${className ?? ""}`}>
      <div className="p-3 rounded-lg bg-muted"><Icon className="w-5 h-5 text-foreground" /></div>
      <div><p className="text-2xl font-bold">{value}</p><p className="text-sm text-muted-foreground">{label}</p></div>
    </button>
  );
}

export function AdminDashboard() {
  const { user, logout } = useAuth();
  const { toast } = useToast();
  const { data: stats, isLoading: statsLoading } = useAdminStats();
  const { data: deliveries, isLoading: deliveriesLoading, refetch: refetchDeliveries } = useAdminDeliveries();
  const { data: users, isLoading: usersLoading } = useAdminUsers();
  const { data: transactions, isLoading: txLoading } = useAdminTransactions();
  const { data: breakdown, isLoading: breakdownLoading } = useAdminBreakdown();
  const { mutate: updateDelivery, isPending: isUpdating } = useAdminUpdateDelivery();
  const { mutate: deleteDelivery, isPending: isDeleting } = useAdminDeleteDelivery();
  const { mutate: updateRole, isPending: isRoleUpdating } = useAdminUpdateUserRole();
  const [statusFilter, setStatusFilter] = useState<string>("all");
  const [deliverySearch, setDeliverySearch] = useState<string>("");
  const [userSearch, setUserSearch] = useState<string>("");
  const [deletingId, setDeletingId] = useState<number | null>(null);

  const deliveryRows = deliveries ?? [];
  const userRows = users ?? [];
  const breakdownDeliveries = breakdown?.deliveries ?? [];
  const breakdownUsers = breakdown?.users ?? [];
  const breakdownTransactions = breakdown?.transactions ?? [];

  const hangingDeliveries = deliveryRows.filter(d => d.status === "assigned" || d.status === "picked_up");
  const totalDeliveries = stats?.totalDeliveries ?? deliveryRows.length;
  const pendingDeliveries = stats?.pending ?? deliveryRows.filter(d => d.status === "pending").length;
  const assignedDeliveries = stats?.assigned ?? deliveryRows.filter(d => d.status === "assigned").length;
  const pickedUpDeliveries = stats?.pickedUp ?? deliveryRows.filter(d => d.status === "picked_up").length;
  const deliveredDeliveries = stats?.delivered ?? deliveryRows.filter(d => d.status === "delivered").length;
  const totalUsers = stats?.totalUsers ?? userRows.length;
  const totalDrivers = stats?.totalDrivers ?? userRows.filter(u => u.role === "driver").length;
  const totalCustomers = stats?.totalCustomers ?? userRows.filter(u => u.role === "customer").length;
  const visibleUsers = totalUsers || breakdownUsers.length;
  const visibleDrivers = totalDrivers || breakdownUsers.filter(u => u.role === "driver").length;
  const visibleCustomers = totalCustomers || breakdownUsers.filter(u => u.role === "customer").length;
  const deliverySummary = [
    { label: "Total Deliveries", value: totalDeliveries || breakdownDeliveries.length || 0 },
    { label: "Pending", value: pendingDeliveries || breakdownDeliveries.filter(d => d.status === "pending").length || 0 },
    { label: "In Progress", value: (assignedDeliveries + pickedUpDeliveries) || breakdownDeliveries.filter(d => d.status === "assigned" || d.status === "picked_up").length || 0 },
    { label: "Delivered", value: deliveredDeliveries || breakdownDeliveries.filter(d => d.status === "delivered").length || 0 },
  ];
  const userSummary = [
    { label: "Total Users", value: visibleUsers || breakdownUsers.length || 0 },
    { label: "Drivers", value: visibleDrivers || breakdownUsers.filter(u => u.role === "driver").length || 0 },
    { label: "Hanging Deliveries", value: stats?.hangingDeliveries ?? hangingDeliveries.length ?? breakdownDeliveries.filter(d => d.status === "assigned" || d.status === "picked_up").length ?? 0 },
  ];

  const filteredDeliveries = deliveryRows.filter(d => {
    if (statusFilter !== "all" && d.status !== statusFilter) return false;
    if (deliverySearch.trim()) {
      const q = deliverySearch.toLowerCase();
      const match = d.description?.toLowerCase().includes(q)
        || d.pickupAddress?.toLowerCase().includes(q)
        || d.dropoffAddress?.toLowerCase().includes(q)
        || d.customerName?.toLowerCase().includes(q)
        || d.driverName?.toLowerCase().includes(q)
        || String(d.id).includes(q);
      if (!match) return false;
    }
    return true;
  });

  const filteredUsers = userRows.filter(u => {
    if (!userSearch.trim()) return true;
    const q = userSearch.toLowerCase();
    const name = [u.firstName, u.lastName].filter(Boolean).join(" ").toLowerCase();
    return name.includes(q) || u.email?.toLowerCase().includes(q) || u.role.includes(q) || u.id.includes(q);
  });

  const handleReconcileAll = () => {
    hangingDeliveries.forEach(d => updateDelivery({ id: d.id, status: "pending", driverId: null }));
    toast({ title: "Reconciliation complete", description: `Reset ${hangingDeliveries.length} hanging deliveries back to pending.` });
  };

  const handleStatusChange = (id: number, status: string) =>
    updateDelivery({ id, status: status as any }, { onSuccess: () => toast({ title: "Status updated", description: `Delivery #${id} is now ${STATUS_LABELS[status]}.` }) });
  const handleUnassign = (id: number) =>
    updateDelivery({ id, status: "pending", driverId: null }, { onSuccess: () => toast({ title: "Driver unassigned", description: `Delivery #${id} returned to pending pool.` }) });
  const handleDelete = (id: number) => {
    setDeletingId(id);
    deleteDelivery(id, { onSuccess: () => { toast({ title: "Deleted", description: `Delivery #${id} removed.` }); setDeletingId(null); } });
  };
  const handleRoleChange = (userId: string, role: string) =>
    updateRole({ userId, role }, { onSuccess: () => toast({ title: "Role updated", description: `User role changed to ${role}.` }) });

  return (
    <div className="min-h-screen bg-muted/20">
      <header className="bg-background border-b border-border sticky top-0 z-30">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 h-16 flex items-center justify-between">
          <div className="flex items-center gap-2">
            <div className="bg-red-600 text-white p-1.5 rounded"><ShieldCheck className="w-4 h-4" /></div>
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
        <section>
          <h2 className="text-lg font-semibold mb-4">System Overview</h2>
          {statsLoading || breakdownLoading ? (
            <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
              {[1, 2, 3, 4].map(i => <div key={i} className="h-24 bg-muted animate-pulse rounded-xl" />)}
            </div>
          ) : (
            <>
              <div className="grid grid-cols-2 md:grid-cols-4 gap-4 mb-4">
                {deliverySummary.map(item => (
                  <StatCard key={item.label} icon={item.label === "Pending" ? Clock : item.label === "Delivered" ? CheckCircle2 : Package} label={item.label} value={item.value} />
                ))}
              </div>
              <div className="grid grid-cols-2 md:grid-cols-3 gap-4">
                {userSummary.map(item => (
                  <StatCard
                    key={item.label}
                    icon={item.label === "Drivers" ? Truck : item.label === "Hanging Deliveries" ? AlertTriangle : Users}
                    label={item.label}
                    value={item.value}
                    className={item.label === "Hanging Deliveries" && Number(item.value) > 0 ? "border-yellow-300 bg-yellow-50" : ""}
                  />
                ))}
              </div>
            </>
          )}
        </section>

        <section className="space-y-4">
          <h2 className="text-lg font-semibold">Quick Breakdown</h2>
          {breakdownLoading ? (
            <div className="grid gap-4 md:grid-cols-3">
              {[1, 2, 3].map(i => <div key={i} className="h-24 bg-muted animate-pulse rounded-xl" />)}
            </div>
          ) : (
            <div className="grid gap-4 md:grid-cols-3">
              <div className="border rounded-xl p-4 bg-background">
                <p className="text-sm text-muted-foreground mb-2">Deliveries by status</p>
                <div className="space-y-1 text-sm">
                  <p data-testid="text-breakdown-deliveries-pending">Pending: {breakdownDeliveries.filter(d => d.status === "pending").length}</p>
                  <p data-testid="text-breakdown-deliveries-assigned">Assigned: {breakdownDeliveries.filter(d => d.status === "assigned").length}</p>
                  <p data-testid="text-breakdown-deliveries-picked-up">Picked up: {breakdownDeliveries.filter(d => d.status === "picked_up").length}</p>
                  <p data-testid="text-breakdown-deliveries-delivered">Delivered: {breakdownDeliveries.filter(d => d.status === "delivered").length}</p>
                </div>
              </div>
              <div className="border rounded-xl p-4 bg-background">
                <p className="text-sm text-muted-foreground mb-2">Users by role</p>
                <div className="space-y-1 text-sm">
                  <p data-testid="text-breakdown-users-total">Total: {breakdownUsers.length || visibleUsers}</p>
                  <p data-testid="text-breakdown-users-customers">Customers: {visibleCustomers}</p>
                  <p data-testid="text-breakdown-users-drivers">Drivers: {visibleDrivers}</p>
                </div>
              </div>
              <div className="border rounded-xl p-4 bg-background">
                <p className="text-sm text-muted-foreground mb-2">Transactions</p>
                <div className="space-y-1 text-sm">
                  <p data-testid="text-breakdown-transactions-total">Total: {breakdownTransactions.length || transactions?.length || 0}</p>
                  <p data-testid="text-breakdown-transactions-loaded">Loaded: {transactions?.length ?? 0}</p>
                </div>
              </div>
            </div>
          )}
        </section>

        {/* Hanging deliveries banner */}
        {(hangingDeliveries.length || stats?.hangingDeliveries || 0) > 0 && (
          <div className="flex items-center justify-between bg-yellow-50 border border-yellow-200 rounded-xl px-5 py-3">
            <div className="flex items-center gap-2">
              <AlertTriangle className="w-4 h-4 text-yellow-600" />
              <p className="text-sm text-yellow-800 font-medium">
                {hangingDeliveries.length} delivery{hangingDeliveries.length > 1 ? "ies" : ""} stuck in progress — no driver activity detected.
              </p>
            </div>
            <Button size="sm" variant="outline" className="border-yellow-400 text-yellow-700 hover:bg-yellow-100" onClick={handleReconcileAll} disabled={isUpdating} data-testid="button-reconcile">
              <RefreshCw className="w-3.5 h-3.5 mr-1.5" /> Reset All
            </Button>
          </div>
        )}

        {/* Main tabs */}
        <Tabs defaultValue="deliveries">
          <TabsList className="bg-background border border-border/50 p-1 rounded-xl">
            <TabsTrigger value="deliveries"><Package className="w-3.5 h-3.5 mr-1.5" /> Deliveries ({filteredDeliveries.length}{deliveryRows.length && filteredDeliveries.length !== deliveryRows.length ? `/${deliveryRows.length}` : ""})</TabsTrigger>
            <TabsTrigger value="users"><Users className="w-3.5 h-3.5 mr-1.5" /> Users ({filteredUsers.length}{userRows.length && filteredUsers.length !== userRows.length ? `/${userRows.length}` : ""})</TabsTrigger>
            <TabsTrigger value="transactions"><Receipt className="w-3.5 h-3.5 mr-1.5" /> Transactions</TabsTrigger>
          </TabsList>

          <TabsContent value="deliveries" className="space-y-4 mt-6">
            {/* Delivery filters */}
            <div className="flex flex-wrap gap-3">
              <div className="relative flex-1 min-w-[200px]">
                <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
                <Input
                  placeholder="Search by description, address, customer…"
                  value={deliverySearch}
                  onChange={e => setDeliverySearch(e.target.value)}
                  className="pl-9 h-9 text-sm"
                  data-testid="input-delivery-search"
                />
                {deliverySearch && (
                  <button onClick={() => setDeliverySearch("")} className="absolute right-3 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground">
                    <X className="w-3.5 h-3.5" />
                  </button>
                )}
              </div>
              <Select value={statusFilter} onValueChange={setStatusFilter}>
                <SelectTrigger className="h-9 w-40 text-sm" data-testid="select-status-filter">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All statuses</SelectItem>
                  <SelectItem value="pending">Pending</SelectItem>
                  <SelectItem value="assigned">Assigned</SelectItem>
                  <SelectItem value="picked_up">Picked Up</SelectItem>
                  <SelectItem value="delivered">Delivered</SelectItem>
                </SelectContent>
              </Select>
            </div>

            {deliveriesLoading ? (
              <div className="space-y-3">{[1, 2, 3].map(i => <div key={i} className="h-28 bg-muted animate-pulse rounded-xl" />)}</div>
            ) : filteredDeliveries.length === 0 ? (
              <div className="text-center py-12 text-muted-foreground">
                <Package className="w-10 h-10 mx-auto mb-3 opacity-40" />
                {deliveries === undefined ? "No delivery data available." : deliveryRows.length === 0 ? "No deliveries yet." : "No deliveries match your search."}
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

          <TabsContent value="users" className="space-y-4 mt-6">
            {/* User search */}
            <div className="relative max-w-sm">
              <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
              <Input
                placeholder="Search by name, email, or role…"
                value={userSearch}
                onChange={e => setUserSearch(e.target.value)}
                className="pl-9 h-9 text-sm"
                data-testid="input-user-search"
              />
              {userSearch && (
                <button onClick={() => setUserSearch("")} className="absolute right-3 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground">
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
            </div>

            {usersLoading ? (
              <div className="space-y-3">{[1, 2, 3].map(i => <div key={i} className="h-16 bg-muted animate-pulse rounded-xl" />)}</div>
            ) : filteredUsers.length === 0 ? (
              <div className="text-center py-12 text-muted-foreground">
                <Users className="w-10 h-10 mx-auto mb-3 opacity-40" />
                {users === undefined ? "No user data available." : userRows.length === 0 ? "No users yet." : "No users match your search."}
              </div>
            ) : (
              <div className="space-y-3">
                {filteredUsers.map(u => (
                  <UserRow key={u.id} user={u} onRoleChange={handleRoleChange} isUpdating={isRoleUpdating} />
                ))}
              </div>
            )}
          </TabsContent>

          <TabsContent value="transactions" className="mt-6">
            {txLoading ? (
              <div className="h-48 bg-muted animate-pulse rounded-xl" />
            ) : (
              <TransactionTable transactions={transactions ?? []} />
            )}
          </TabsContent>
        </Tabs>
      </main>
    </div>
  );
}

function TransactionTable({ transactions }: { transactions: AdminTransaction[] }) {
  return (
    <div className="border border-border rounded-xl overflow-hidden bg-background">
      <div className="overflow-x-auto">
        <table className="w-full text-sm">
          <thead className="bg-muted/40">
            <tr className="text-left">
              <th className="p-3">Txn #</th>
              <th className="p-3">Delivery</th>
              <th className="p-3">Customer</th>
              <th className="p-3">Driver</th>
              <th className="p-3">Status</th>
              <th className="p-3">Gross</th>
              <th className="p-3">Fee (10%)</th>
              <th className="p-3">Driver Payout</th>
              <th className="p-3">Date</th>
            </tr>
          </thead>
          <tbody>
            {transactions.length === 0 ? (
              <tr><td className="p-6 text-center text-muted-foreground" colSpan={9}>No transactions yet.</td></tr>
            ) : transactions.map(tx => (
              <tr key={tx.id} className="border-t border-border/60 hover:bg-muted/20 transition-colors">
                <td className="p-3 font-medium">#{tx.id}</td>
                <td className="p-3 max-w-[200px] truncate">{tx.deliveryDescription ?? `Delivery #${tx.deliveryId}`}</td>
                <td className="p-3">{tx.customerName ?? tx.customerId ?? "—"}</td>
                <td className="p-3">{tx.driverName ?? tx.driverId ?? "—"}</td>
                <td className="p-3">
                  <span className={`inline-flex px-2 py-1 rounded-full border text-xs ${STATUS_COLORS[tx.deliveryStatus ?? "pending"] ?? ""}`}>
                    {STATUS_LABELS[tx.deliveryStatus ?? "pending"] ?? tx.deliveryStatus}
                  </span>
                </td>
                <td className="p-3 font-medium">${(tx.amount / 100).toFixed(2)}</td>
                <td className="p-3 text-muted-foreground">${(tx.platformFee / 100).toFixed(2)}</td>
                <td className="p-3 text-green-700 font-medium">${(tx.driverPayout / 100).toFixed(2)}</td>
                <td className="p-3 text-muted-foreground text-xs">{tx.createdAt ? new Date(tx.createdAt).toLocaleString() : "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function DeliveryRow({ delivery: d, onStatusChange, onUnassign, onDelete, isDeleting, isUpdating }: {
  delivery: AdminDelivery;
  onStatusChange: (id: number, status: string) => void;
  onUnassign: (id: number) => void;
  onDelete: (id: number) => void;
  isDeleting: boolean;
  isUpdating: boolean;
}) {
  const isHanging = d.status === "assigned" || d.status === "picked_up";
  return (
    <div className={`bg-background border rounded-xl p-4 flex flex-col sm:flex-row sm:items-center gap-4 ${isHanging ? "border-yellow-300" : "border-border"}`} data-testid={`row-delivery-${d.id}`}>
      <div className="flex-1 min-w-0">
        <div className="flex items-center gap-2 flex-wrap mb-1">
          <span className="font-semibold text-sm">#{d.id}</span>
          <span className={`text-xs font-medium px-2 py-0.5 rounded-full border ${STATUS_COLORS[d.status] ?? ""}`} data-testid={`status-delivery-${d.id}`}>
            {STATUS_LABELS[d.status]}
          </span>
          {isHanging && <span className="text-xs font-medium px-2 py-0.5 rounded-full border bg-yellow-100 text-yellow-700 border-yellow-300">⚠ Hanging</span>}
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
          <SelectTrigger className="h-8 w-36 text-xs" data-testid={`select-status-${d.id}`}><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="pending">Pending</SelectItem>
            <SelectItem value="assigned">Assigned</SelectItem>
            <SelectItem value="picked_up">Picked Up</SelectItem>
            <SelectItem value="delivered">Delivered</SelectItem>
          </SelectContent>
        </Select>
        {d.driverId && (
          <Button variant="outline" size="sm" className="h-8 text-xs" onClick={() => onUnassign(d.id)} disabled={isUpdating} data-testid={`button-unassign-${d.id}`}>
            <UserX className="w-3 h-3 mr-1" /> Unassign
          </Button>
        )}
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button variant="ghost" size="sm" className="h-8 text-xs text-destructive hover:text-destructive hover:bg-destructive/10" disabled={isDeleting} data-testid={`button-delete-${d.id}`}>
              {isDeleting ? <Loader2 className="w-3 h-3 animate-spin" /> : <Trash2 className="w-3 h-3" />}
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Delete delivery #{d.id}?</AlertDialogTitle>
              <AlertDialogDescription>This action cannot be undone. The delivery and all related data will be permanently removed.</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction onClick={() => onDelete(d.id)} className="bg-destructive hover:bg-destructive/90">Delete</AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </div>
    </div>
  );
}

function UserRow({ user: u, onRoleChange, isUpdating }: { user: AdminUser; onRoleChange: (userId: string, role: string) => void; isUpdating: boolean; }) {
  const name = [u.firstName, u.lastName].filter(Boolean).join(" ") || "Unknown";
  return (
    <div className="bg-background border border-border rounded-xl px-4 py-3 flex items-center gap-4 flex-wrap" data-testid={`row-user-${u.id}`}>
      <div className="w-9 h-9 rounded-full bg-primary/10 flex items-center justify-center text-primary text-sm font-bold shrink-0">
        {name.charAt(0).toUpperCase()}
      </div>
      <div className="flex-1 min-w-0">
        <p className="font-medium text-sm">{name}</p>
        <p className="text-xs text-muted-foreground truncate">{u.email ?? u.id}</p>
      </div>
      <div className="flex items-center gap-2 shrink-0">
        <span className={`text-xs font-medium px-2 py-0.5 rounded-full border ${ROLE_COLORS[u.role] ?? ""}`}>{u.role}</span>
        <Select value={u.role} onValueChange={(v) => onRoleChange(u.id, v)} disabled={isUpdating}>
          <SelectTrigger className="h-8 w-28 text-xs" data-testid={`select-role-${u.id}`}><SelectValue /></SelectTrigger>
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
