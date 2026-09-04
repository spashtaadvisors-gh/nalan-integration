import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "@/lib/queryClient";

export interface AdminDelivery {
  id: number;
  description: string;
  status: string;
  price: number;
  createdAt: string | null;
  pickupAddress: string;
  dropoffAddress: string;
  pickupLat: number;
  pickupLng: number;
  dropoffLat: number;
  dropoffLng: number;
  customerId: string;
  driverId: string | null;
  customerName: string | null;
  driverName: string | null;
}

export interface AdminUser {
  id: string;
  firstName: string | null;
  lastName: string | null;
  email: string | null;
  role: string;
  currentLat: number | null;
  currentLng: number | null;
}

export interface AdminStats {
  totalDeliveries: number;
  pending: number;
  assigned: number;
  pickedUp: number;
  delivered: number;
  totalUsers: number;
  totalDrivers: number;
  totalCustomers: number;
  hangingDeliveries: number;
}

export interface AdminBreakdown {
  deliveries: AdminDelivery[];
  users: AdminUser[];
  transactions: AdminTransaction[];
}

export interface AdminTransaction {
  id: number;
  deliveryId: number;
  amount: number;
  status: string;
  paymentMethod: string;
  platformFee: number;
  driverPayout: number;
  createdAt: string | null;
  deliveryDescription: string | null;
  deliveryStatus: string | null;
  customerName: string | null;
  driverName: string | null;
  pickupAddress: string | null;
  dropoffAddress: string | null;
  customerId: string | null;
  driverId: string | null;
}

export function useAdminDeliveries() {
  return useQuery<AdminDelivery[]>({
    queryKey: ["/api/admin/deliveries"],
    queryFn: async () => {
      const res = await fetch("/api/admin/deliveries", { credentials: "include" });
      if (!res.ok) throw new Error("Forbidden");
      const data = await res.json();
      return Array.isArray(data) ? data : [];
    },
    refetchInterval: 15000,
  });
}

export function useAdminUsers() {
  return useQuery<AdminUser[]>({
    queryKey: ["/api/admin/users"],
    queryFn: async () => {
      const res = await fetch("/api/admin/users", { credentials: "include" });
      if (!res.ok) throw new Error("Forbidden");
      const data = await res.json();
      return Array.isArray(data) ? data : [];
    },
  });
}

export function useAdminStats() {
  return useQuery<AdminStats>({
    queryKey: ["/api/admin/stats"],
    queryFn: async () => {
      const res = await fetch("/api/admin/stats", { credentials: "include" });
      if (!res.ok) throw new Error("Forbidden");
      const data = await res.json();
      return {
        totalDeliveries: Number(data?.totalDeliveries ?? 0),
        pending: Number(data?.pending ?? 0),
        assigned: Number(data?.assigned ?? 0),
        pickedUp: Number(data?.pickedUp ?? 0),
        delivered: Number(data?.delivered ?? 0),
        totalUsers: Number(data?.totalUsers ?? 0),
        totalDrivers: Number(data?.totalDrivers ?? 0),
        totalCustomers: Number(data?.totalCustomers ?? 0),
        hangingDeliveries: Number(data?.hangingDeliveries ?? 0),
      };
    },
    refetchInterval: 15000,
  });
}

export function useAdminTransactions() {
  return useQuery<AdminTransaction[]>({
    queryKey: ["/api/admin/transactions"],
    queryFn: async () => {
      const res = await fetch("/api/admin/transactions", { credentials: "include" });
      if (!res.ok) throw new Error("Forbidden");
      const data = await res.json();
      return Array.isArray(data) ? data : [];
    },
    refetchInterval: 15000,
  });
}

export function useAdminUpdateDelivery() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, ...data }: { id: number; status?: string; driverId?: string | null }) => {
      const res = await apiRequest("PATCH", `/api/admin/deliveries/${id}`, data);
      return res.json();
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["/api/admin/deliveries"] });
      queryClient.invalidateQueries({ queryKey: ["/api/admin/stats"] });
      queryClient.invalidateQueries({ queryKey: ["/api/admin/transactions"] });
    },
  });
}

export function useAdminDeleteDelivery() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      const res = await apiRequest("DELETE", `/api/admin/deliveries/${id}`);
      return res;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["/api/admin/deliveries"] });
      queryClient.invalidateQueries({ queryKey: ["/api/admin/stats"] });
      queryClient.invalidateQueries({ queryKey: ["/api/admin/transactions"] });
    },
  });
}

export function useAdminUpdateUserRole() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ userId, role }: { userId: string; role: string }) => {
      const res = await apiRequest("PATCH", `/api/admin/users/${userId}/role`, { role });
      return res.json();
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["/api/admin/users"] });
      queryClient.invalidateQueries({ queryKey: ["/api/admin/stats"] });
    },
  });
}

export function useClaimAdmin() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const res = await apiRequest("POST", "/api/admin/claim", {});
      if (!res.ok) {
        const body = await res.json();
        throw new Error(body.message ?? "Failed to claim admin");
      }
      return res.json();
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["/api/profiles/me"] });
    },
  });
}

export function useAdminBreakdown() {
  return useQuery<AdminBreakdown>({
    queryKey: ["/api/admin/breakdown"],
    queryFn: async () => {
      const res = await fetch("/api/admin/breakdown", { credentials: "include" });
      if (!res.ok) throw new Error("Forbidden");
      const data = await res.json();
      return {
        deliveries: Array.isArray(data.deliveries) ? data.deliveries : [],
        users: Array.isArray(data.users) ? data.users : [],
        transactions: Array.isArray(data.transactions) ? data.transactions : [],
      };
    },
    refetchInterval: 15000,
  });
}
