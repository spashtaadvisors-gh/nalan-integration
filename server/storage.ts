import { db } from "./db";
import {
  users, profiles, deliveries,
  type User, type Profile, type Delivery, type InsertProfile, type InsertDelivery
} from "@shared/schema";
import { eq, and } from "drizzle-orm";

export interface IStorage {
  // Profiles
  getProfile(userId: string): Promise<Profile | undefined>;
  createProfile(profile: InsertProfile): Promise<Profile>;
  updateProfile(userId: string, profile: Partial<InsertProfile>): Promise<Profile>;

  // Deliveries
  getDelivery(id: number): Promise<Delivery | undefined>;
  getDeliveries(filter?: { role?: string, userId?: string, status?: string }): Promise<Delivery[]>;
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

  async getDelivery(id: number): Promise<Delivery | undefined> {
    const [delivery] = await db.select().from(deliveries).where(eq(deliveries.id, id));
    return delivery;
  }

  async getDeliveries(filter?: { role?: string, userId?: string, status?: string }): Promise<Delivery[]> {
    let query = db.select().from(deliveries);
    
    if (filter) {
      const conditions = [];
      if (filter.role === 'customer' && filter.userId) {
        conditions.push(eq(deliveries.customerId, filter.userId));
      } else if (filter.role === 'driver' && filter.userId) {
         // Drivers see their own assigned deliveries OR all pending deliveries
         // This logic might be better handled in the route handler or a more complex query
         // For now, let's just return based on status if provided, or driverId
         if (filter.status === 'pending') {
            conditions.push(eq(deliveries.status, 'pending'));
         } else {
            conditions.push(eq(deliveries.driverId, filter.userId));
         }
      } else if (filter.status) {
        conditions.push(eq(deliveries.status, filter.status));
      }
      
      if (conditions.length > 0) {
        // @ts-ignore
        query = query.where(and(...conditions));
      }
    }
    
    return await query;
  }
  
  // Specific method for drivers to find work
  async getAvailableDeliveries(): Promise<Delivery[]> {
    return await db.select().from(deliveries).where(eq(deliveries.status, 'pending'));
  }
  
  // Specific method for users to see their history
  async getUserDeliveries(userId: string, role: 'customer' | 'driver'): Promise<Delivery[]> {
    if (role === 'customer') {
      return await db.select().from(deliveries).where(eq(deliveries.customerId, userId));
    } else {
      return await db.select().from(deliveries).where(eq(deliveries.driverId, userId));
    }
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
