import { db } from "./db";
import {
  users, profiles, deliveries,
  type Profile, type Delivery, type InsertProfile, type InsertDelivery
} from "@shared/schema";
import { eq, inArray, desc, and, isNull, sql } from "drizzle-orm";

export type DeliveryWithDriver = Delivery & {
  driverCurrentLat?: number | null;
  driverCurrentLng?: number | null;
};

export type AdminDeliveryRow = Delivery & {
  driverCurrentLat?: number | null;
  driverCurrentLng?: number | null;
  customerName?: string | null;
  customerLogin?: string | null;
  driverName?: string | null;
  driverLogin?: string | null;
};

export type AdminUserRow = {
  id: string;
  firstName: string | null;
  lastName: string | null;
  email: string | null;
  role: string;
  currentLat: number | null;
  currentLng: number | null;
};

export type AdminTransactionRow = {
  id: number;
  deliveryId: number;
  amount: number;
  status: string;
  paymentMethod: string;
  platformFee: number;
  driverPayout: number;
  createdAt: Date | null;
  deliveryDescription: string | null;
  deliveryStatus: string | null;
  customerName: string | null;
  customerLogin: string | null;
  driverName: string | null;
  driverLogin: string | null;
  pickupAddress: string | null;
  dropoffAddress: string | null;
  customerId: string | null;
  driverId: string | null;
};

export type ApiCredential = {
  id: number;
  name: string;
  tokenHash: string;
  scopes: string[];
  active: boolean;
  createdAt: Date | null;
};

export interface IStorage {
  getProfile(userId: string): Promise<Profile | undefined>;
  createProfile(profile: InsertProfile): Promise<Profile>;
  updateProfile(userId: string, profile: Partial<InsertProfile>): Promise<Profile>;
  adminExists(): Promise<boolean>;
  getDelivery(id: number): Promise<DeliveryWithDriver | undefined>;
  getAvailableDeliveries(): Promise<DeliveryWithDriver[]>;
  getUserDeliveries(userId: string, role: 'customer' | 'driver'): Promise<DeliveryWithDriver[]>;
  createDelivery(delivery: InsertDelivery): Promise<Delivery>;
  updateDelivery(id: number, updates: Partial<Delivery>): Promise<Delivery>;
  claimDelivery(id: number, driverId: string): Promise<Delivery | undefined>;
  deleteDelivery(id: number): Promise<void>;
  getAllDeliveries(): Promise<AdminDeliveryRow[]>;
  getAllUsers(): Promise<AdminUserRow[]>;
  getAllTransactions(): Promise<AdminTransactionRow[]>;
  createApiCredential(name: string, tokenHash: string, scopes: string[]): Promise<ApiCredential>;
  getApiCredentialByHash(tokenHash: string): Promise<ApiCredential | undefined>;
  listApiCredentials(): Promise<ApiCredential[]>;
}

export class DatabaseStorage implements IStorage {
  async getProfile(userId: string): Promise<Profile | undefined> {
    const [profile] = await db.select().from(profiles).where(eq(profiles.userId, userId));
    return profile;
  }

  async createProfile(profile: InsertProfile): Promise<Profile> {
    const [newProfile] = await db.insert(profiles).values(profile).returning();
    return newProfile;
  }

  async updateProfile(userId: string, updates: Partial<InsertProfile>): Promise<Profile> {
    const [updated] = await db.update(profiles).set(updates).where(eq(profiles.userId, userId)).returning();
    return updated;
  }

  async adminExists(): Promise<boolean> {
    const [row] = await db.select({ id: profiles.id }).from(profiles).where(eq(profiles.role, 'admin')).limit(1);
    return !!row;
  }

  private async joinDeliveriesWithDriver(rows: Delivery[]): Promise<DeliveryWithDriver[]> {
    if (rows.length === 0) return [];
    const driverIds = rows.map(r => r.driverId).filter((v): v is string => !!v);
    const driverMap: Record<string, { currentLat: number | null; currentLng: number | null }> = {};
    if (driverIds.length > 0) {
      const driverProfiles = await db.select({ userId: profiles.userId, currentLat: profiles.currentLat, currentLng: profiles.currentLng }).from(profiles).where(inArray(profiles.userId, driverIds));
      for (const p of driverProfiles) driverMap[p.userId] = { currentLat: p.currentLat, currentLng: p.currentLng };
    }
    return rows.map(row => ({
      ...row,
      driverCurrentLat: row.driverId ? (driverMap[row.driverId]?.currentLat ?? null) : null,
      driverCurrentLng: row.driverId ? (driverMap[row.driverId]?.currentLng ?? null) : null,
    }));
  }

  async getDelivery(id: number): Promise<DeliveryWithDriver | undefined> {
    const [delivery] = await db.select().from(deliveries).where(eq(deliveries.id, id));
    if (!delivery) return undefined;
    const [withDriver] = await this.joinDeliveriesWithDriver([delivery]);
    return withDriver;
  }

  async getAvailableDeliveries(): Promise<DeliveryWithDriver[]> {
    const rows = await db.select().from(deliveries).where(eq(deliveries.status, 'pending'));
    return this.joinDeliveriesWithDriver(rows);
  }

  async getUserDeliveries(userId: string, role: 'customer' | 'driver'): Promise<DeliveryWithDriver[]> {
    const rows = role === 'customer'
      ? await db.select().from(deliveries).where(eq(deliveries.customerId, userId))
      : await db.select().from(deliveries).where(eq(deliveries.driverId, userId));
    return this.joinDeliveriesWithDriver(rows);
  }

  async createDelivery(delivery: InsertDelivery): Promise<Delivery> {
    const [newDelivery] = await db.insert(deliveries).values(delivery as any).returning();
    return newDelivery;
  }

  async updateDelivery(id: number, updates: Partial<Delivery>): Promise<Delivery> {
    const [updated] = await db.update(deliveries).set(updates).where(eq(deliveries.id, id)).returning();
    return updated;
  }

  async claimDelivery(id: number, driverId: string): Promise<Delivery | undefined> {
    const [updated] = await db
      .update(deliveries)
      .set({ driverId, status: 'assigned' })
      .where(and(eq(deliveries.id, id), eq(deliveries.status, 'pending'), isNull(deliveries.driverId)))
      .returning();
    return updated;
  }

  async deleteDelivery(id: number): Promise<void> {
    await db.delete(deliveries).where(eq(deliveries.id, id));
  }

  async getAllDeliveries(): Promise<AdminDeliveryRow[]> {
    const rows = await db.select().from(deliveries).orderBy(desc(deliveries.createdAt));
    if (rows.length === 0) return [];
    const customerIds = rows.map(r => r.customerId);
    const driverIds = rows.map(r => r.driverId).filter((v): v is string => !!v);
    const allIds = Array.from(new Set([...customerIds, ...driverIds]));
    const allUsers = allIds.length > 0
      ? await db.select({ id: users.id, firstName: users.firstName, lastName: users.lastName }).from(users).where(inArray(users.id, allIds))
      : [];
    const userMap = Object.fromEntries(allUsers.map(u => [u.id, `${u.firstName ?? ''} ${u.lastName ?? ''}`.trim() || u.id]));
    const driverProfiles = driverIds.length > 0
      ? await db.select({ userId: profiles.userId, currentLat: profiles.currentLat, currentLng: profiles.currentLng }).from(profiles).where(inArray(profiles.userId, driverIds))
      : [];
    const driverPosMap: Record<string, { currentLat: number | null; currentLng: number | null }> = {};
    for (const p of driverProfiles) driverPosMap[p.userId] = p;
    return rows.map(row => ({
      ...row,
      customerName: userMap[row.customerId] ?? null,
      customerLogin: null,
      driverName: row.driverId ? (userMap[row.driverId] ?? null) : null,
      driverLogin: null,
      driverCurrentLat: row.driverId ? (driverPosMap[row.driverId]?.currentLat ?? null) : null,
      driverCurrentLng: row.driverId ? (driverPosMap[row.driverId]?.currentLng ?? null) : null,
    }));
  }

  async getAllUsers(): Promise<AdminUserRow[]> {
    const allUsers = await db.select().from(users);
    if (allUsers.length === 0) return [];
    const userIds = allUsers.map(u => u.id);
    const allProfiles = await db.select().from(profiles).where(inArray(profiles.userId, userIds));
    const profileMap = Object.fromEntries(allProfiles.map(p => [p.userId, p]));
    return allUsers.map(u => ({
      id: u.id,
      firstName: u.firstName,
      lastName: u.lastName,
      email: u.email,
      role: profileMap[u.id]?.role ?? 'customer',
      currentLat: profileMap[u.id]?.currentLat ?? null,
      currentLng: profileMap[u.id]?.currentLng ?? null,
    }));
  }

  async getAllTransactions(): Promise<AdminTransactionRow[]> {
    const rows = await db.select().from(deliveries).orderBy(desc(deliveries.createdAt));
    const customerIds = rows.map(r => r.customerId);
    const driverIds = rows.map(r => r.driverId).filter((v): v is string => !!v);
    const allIds = Array.from(new Set([...customerIds, ...driverIds]));
    const allUsers = allIds.length > 0
      ? await db.select({ id: users.id, firstName: users.firstName, lastName: users.lastName }).from(users).where(inArray(users.id, allIds))
      : [];
    const userMap = Object.fromEntries(allUsers.map(u => [u.id, `${u.firstName ?? ''} ${u.lastName ?? ''}`.trim() || u.id]));

    return rows.map((delivery) => {
      const amount = delivery.price;
      const platformFee = Math.round(amount * 0.1);
      const driverPayout = amount - platformFee;
      return {
        id: delivery.id,
        deliveryId: delivery.id,
        amount,
        status: delivery.status,
        paymentMethod: 'app_balance',
        platformFee,
        driverPayout,
        createdAt: delivery.createdAt ?? null,
        deliveryDescription: delivery.description,
        deliveryStatus: delivery.status,
        customerName: userMap[delivery.customerId] ?? null,
        customerLogin: null,
        driverName: delivery.driverId ? (userMap[delivery.driverId] ?? null) : null,
        driverLogin: null,
        pickupAddress: delivery.pickupAddress,
        dropoffAddress: delivery.dropoffAddress,
        customerId: delivery.customerId,
        driverId: delivery.driverId ?? null,
      };
    });
  }

  async createApiCredential(name: string, tokenHash: string, scopes: string[]): Promise<ApiCredential> {
    const result = await db.execute(
      sql`insert into api_credentials (name, token_hash, scopes, active) values (${name}, ${tokenHash}, ${scopes}, true) returning id, name, token_hash as "tokenHash", scopes, active, created_at as "createdAt"`
    ) as any;
    return result.rows[0];
  }

  async getApiCredentialByHash(tokenHash: string): Promise<ApiCredential | undefined> {
    const result = await db.execute(
      sql`select id, name, token_hash as "tokenHash", scopes, active, created_at as "createdAt" from api_credentials where token_hash = ${tokenHash} and active = true limit 1`
    ) as any;
    return result.rows[0];
  }

  async listApiCredentials(): Promise<ApiCredential[]> {
    const result = await db.execute(
      `select id, name, token_hash as "tokenHash", scopes, active, created_at as "createdAt" from api_credentials order by created_at desc`
    ) as any;
    return result;
  }
}

export const storage = new DatabaseStorage();