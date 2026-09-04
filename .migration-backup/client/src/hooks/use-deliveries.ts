import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { api, buildUrl } from "@shared/routes";
import type { InsertDelivery } from "@shared/schema";

const POLL_INTERVAL = 5_000; // 5 seconds — tighter for concurrency visibility

export function useDeliveries(filters?: { role?: 'customer' | 'driver', status?: 'pending' | 'assigned' | 'picked_up' | 'delivered' }) {
  return useQuery({
    queryKey: [api.deliveries.list.path, filters],
    queryFn: async () => {
      const url = new URL(api.deliveries.list.path, window.location.origin);
      if (filters?.role) url.searchParams.append("role", filters.role);
      if (filters?.status) url.searchParams.append("status", filters.status);

      const res = await fetch(url.toString(), { credentials: "include" });
      if (!res.ok) throw new Error("Failed to fetch deliveries");
      return api.deliveries.list.responses[200].parse(await res.json());
    },
    refetchInterval: POLL_INTERVAL,
    refetchIntervalInBackground: false,
  });
}

export function useDelivery(id: number) {
  return useQuery({
    queryKey: [api.deliveries.get.path, id],
    queryFn: async () => {
      const url = buildUrl(api.deliveries.get.path, { id });
      const res = await fetch(url, { credentials: "include" });
      if (!res.ok) throw new Error("Failed to fetch delivery");
      return api.deliveries.get.responses[200].parse(await res.json());
    },
    enabled: !!id,
    refetchInterval: POLL_INTERVAL,
    refetchIntervalInBackground: false,
  });
}

export function useCreateDelivery() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (data: InsertDelivery) => {
      const res = await fetch(api.deliveries.create.path, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(data),
        credentials: "include",
      });
      if (!res.ok) throw new Error("Failed to create delivery");
      return api.deliveries.create.responses[201].parse(await res.json());
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [api.deliveries.list.path] });
    },
  });
}

export function useClaimDelivery() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      const res = await fetch(`/api/deliveries/${id}/claim`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        credentials: "include",
      });
      if (res.status === 409) {
        const body = await res.json();
        const err: any = new Error(body.message ?? "Delivery already taken");
        err.status = 409;
        err.delivery = body.delivery;
        throw err;
      }
      if (!res.ok) throw new Error("Failed to claim delivery");
      return res.json();
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [api.deliveries.list.path] });
      queryClient.invalidateQueries({ queryKey: [api.deliveries.get.path] });
    },
    onError: () => {
      // Immediately refetch so the UI reflects the real state
      queryClient.invalidateQueries({ queryKey: [api.deliveries.list.path] });
    },
  });
}

export function useCancelDelivery() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      const res = await fetch(`/api/deliveries/${id}`, {
        method: "DELETE",
        credentials: "include",
      });
      if (res.status === 409) {
        const body = await res.json();
        const err: any = new Error(body.message ?? "Cannot cancel delivery");
        err.status = 409;
        throw err;
      }
      if (!res.ok) throw new Error("Failed to cancel delivery");
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [api.deliveries.list.path] });
    },
  });
}

export function useUpdateDelivery() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, ...updates }: { id: number; status?: string; driverId?: string | null }) => {
      const url = buildUrl(api.deliveries.update.path, { id });
      const res = await fetch(url, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(updates),
        credentials: "include",
      });
      if (!res.ok) throw new Error("Failed to update delivery");
      return api.deliveries.update.responses[200].parse(await res.json());
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [api.deliveries.list.path] });
      queryClient.invalidateQueries({ queryKey: [api.deliveries.get.path] });
    },
  });
}
