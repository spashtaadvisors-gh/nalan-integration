import { db } from "./db";
import {
  users, profiles, deliveries,
  type User, type Profile, type Delivery, type InsertProfile, type InsertDelivery
} from "@shared/schema";
import { eq, and, inArray } from "drizzle-orm";

export type DeliveryWithDriver = Delivery & {
  driverCurrentLat?: number | null;
  driverCurrentLng?: number | null;
};

export interface IStorage {
  // Profiles
  getProfile(userId: string): Promise<Profile | undefined>;
  createProfile(profile: InsertProfile): Promise<Profile>;
  updateProfile(userId: string, profile: Partial<InsertProfile>): Promise<Profile>;

  // Deliveries
  getDelivery(id: number): Promise<DeliveryWithDriver | undefined>;
  getAvailableDeliveries(): Promise<DeliveryWithDriver[]>;
  getUserDeliveries(userId: string, role: 'customer' | 'driver'): Promise<DeliveryWithDriver[]>;
  createDelivery(delivery: InsertDelivery): Promise<Delivery>;
  updateDelivery(id: number, updates: Partial<Delivery>): Promise<Delivery>;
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
    const [updated] = await db
      .update(profiles)
      .set(updates)
      .where(eq(profiles.userId, userId))
      .returning();
    return updated;
  }

  private async joinDeliveriesWithDriver(rows: Delivery[]): Promise<DeliveryWithDriver[]> {
    if (rows.length === 0) return [];

    // Fetch driver profiles for all deliveries that have a driverId
    const driverIds = [...new Set(rows.map(r => r.driverId).filter(Boolean) as string[])];
    let driverMap: Record<string, { currentLat: number | null; currentLng: number | null }> = {};

    if (driverIds.length > 0) {
      const driverProfiles = await db
        .select({ userId: profiles.userId, currentLat: profiles.currentLat, currentLng: profiles.currentLng })
        .from(profiles)
        .where(inArray(profiles.userId, driverIds));
      for (const p of driverProfiles) {
        driverMap[p.userId] = { currentLat: p.currentLat, currentLng: p.currentLng };
      }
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
    const [newDelivery] = await db.insert(deliveries).values(delivery).returning();
    return newDelivery;
  }

  async updateDelivery(id: number, updates: Partial<Delivery>): Promise<Delivery> {
    const [updated] = await db
      .update(deliveries)
      .set(updates)
      .where(eq(deliveries.id, id))
      .returning();
    return updated;
  }
}

export const storage = new DatabaseStorage();
