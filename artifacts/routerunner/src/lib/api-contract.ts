export type User = {
  id: string;
  phone: string | null;
  email: string | null;
  firstName: string | null;
  lastName: string | null;
  profileImageUrl: string | null;
  createdAt: string | null;
  updatedAt: string | null;
};

export type Profile = {
  id: number;
  userId: string;
  role: "customer" | "driver" | "admin";
  currentLat: number | null;
  currentLng: number | null;
  isAvailable: boolean;
  displayName: string | null;
  phone: string | null;
  defaultAddress: string | null;
  defaultAddressLat: number | null;
  defaultAddressLng: number | null;
  serviceRadiusKm: number | null;
  maxWeightKg: number | null;
  allowRoleSwitching: boolean;
};

export type InsertProfile = Omit<Partial<Profile>, "id"> & { userId?: string };

export type Delivery = {
  id: number;
  customerId: string;
  driverId: string | null;
  pickupAddress: string;
  pickupLat: number;
  pickupLng: number;
  dropoffAddress: string;
  dropoffLat: number;
  dropoffLng: number;
  status: "pending" | "assigned" | "picked_up" | "delivered";
  description: string;
  price: number;
  weightKg: number | null;
  notes: string | null;
  createdAt: string | null;
  driverCurrentLat?: number | null;
  driverCurrentLng?: number | null;
};

export type InsertDelivery = Omit<
  Delivery,
  "id" | "customerId" | "driverId" | "status" | "createdAt"
> & {
  customerId?: string;
  driverId?: string | null;
  status?: Delivery["status"];
  createdAt?: string | Date;
};

const response = <T>() => ({ parse: (value: unknown) => value as T });

export const api = {
  profiles: {
    get: {
      path: "/api/profiles/me",
      responses: { 200: response<Profile>() },
    },
    update: {
      path: "/api/profiles/me",
      responses: { 200: response<Profile>() },
    },
  },
  deliveries: {
    list: {
      path: "/api/deliveries",
      responses: { 200: response<Delivery[]>() },
    },
    get: {
      path: "/api/deliveries/:id",
      responses: { 200: response<Delivery>() },
    },
    create: {
      path: "/api/deliveries",
      responses: { 201: response<Delivery>() },
    },
    update: {
      path: "/api/deliveries/:id",
      responses: { 200: response<Delivery>() },
    },
  },
};

export function buildUrl(
  path: string,
  params?: Record<string, string | number>,
): string {
  let url = path;
  for (const [key, value] of Object.entries(params ?? {})) {
    url = url.replace(`:${key}`, String(value));
  }
  return url;
}