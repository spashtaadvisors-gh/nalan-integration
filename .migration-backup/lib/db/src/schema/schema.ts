import { pgTable, text, serial, integer, boolean, timestamp, doublePrecision, varchar, numeric } from "drizzle-orm/pg-core";
import { z } from "zod/v4";
import { users } from "./models/auth";
import { relations } from "drizzle-orm";

export * from "./models/auth";

export const profiles = pgTable("profiles", {
  id: serial("id").primaryKey(),
  userId: varchar("user_id").notNull().references(() => users.id),
  role: text("role", { enum: ["customer", "driver", "admin"] }).default("customer").notNull(),
  currentLat: doublePrecision("current_lat"),
  currentLng: doublePrecision("current_lng"),
  isAvailable: boolean("is_available").default(false).notNull(),
  displayName: text("display_name"),
  phone: text("phone"),
  defaultAddress: text("default_address"),
  defaultAddressLat: doublePrecision("default_address_lat"),
  defaultAddressLng: doublePrecision("default_address_lng"),
  serviceRadiusKm: doublePrecision("service_radius_km"),
  maxWeightKg: doublePrecision("max_weight_kg"),
  allowRoleSwitching: boolean("allow_role_switching").default(true).notNull(),
});

export const deliveries = pgTable("deliveries", {
  id: serial("id").primaryKey(),
  customerId: varchar("customer_id").notNull().references(() => users.id),
  driverId: varchar("driver_id").references(() => users.id),
  pickupAddress: text("pickup_address").notNull(),
  pickupLat: doublePrecision("pickup_lat").notNull(),
  pickupLng: doublePrecision("pickup_lng").notNull(),
  dropoffAddress: text("dropoff_address").notNull(),
  dropoffLat: doublePrecision("dropoff_lat").notNull(),
  dropoffLng: doublePrecision("dropoff_lng").notNull(),
  weightInLb: doublePrecision("weight_in_lb").default(0).notNull(),
  deliveryFee: numeric("delivery_fee", { precision: 10, scale: 2 }).default("0").notNull(),
  specialInstructions: text("special_instructions").default("").notNull(),
  status: text("status", { enum: ["pending", "assigned", "picked_up", "delivered"] }).default("pending").notNull(),
  description: text("description").notNull(),
  price: integer("price").notNull(),
  weightKg: doublePrecision("weight_kg"),
  notes: text("notes"),
  createdAt: timestamp("created_at").defaultNow(),
});

export const profilesRelations = relations(profiles, ({ one }) => ({
  user: one(users, {
    fields: [profiles.userId],
    references: [users.id],
  }),
}));

export const deliveriesRelations = relations(deliveries, ({ one }) => ({
  customer: one(users, {
    fields: [deliveries.customerId],
    references: [users.id],
    relationName: "customer_deliveries",
  }),
  driver: one(users, {
    fields: [deliveries.driverId],
    references: [users.id],
    relationName: "driver_deliveries",
  }),
}));

export const usersRelations = relations(users, ({ one, many }) => ({
  profile: one(profiles, {
    fields: [users.id],
    references: [profiles.userId],
  }),
  customerDeliveries: many(deliveries, { relationName: "customer_deliveries" }),
  driverDeliveries: many(deliveries, { relationName: "driver_deliveries" }),
}));

export const insertProfileSchema = z.object({
  userId: z.string(),
  role: z.enum(["customer", "driver", "admin"]).optional(),
  currentLat: z.number().nullable().optional(),
  currentLng: z.number().nullable().optional(),
  isAvailable: z.boolean().optional(),
  displayName: z.string().nullable().optional(),
  phone: z.string().nullable().optional(),
  defaultAddress: z.string().nullable().optional(),
  defaultAddressLat: z.number().nullable().optional(),
  defaultAddressLng: z.number().nullable().optional(),
  serviceRadiusKm: z.number().nullable().optional(),
  maxWeightKg: z.number().nullable().optional(),
  allowRoleSwitching: z.boolean().optional(),
});

export const insertDeliverySchema = z.object({
  source: z.string().optional(),
  externalOrderId: z.string().nullable().optional(),
  customerId: z.string(),
  driverId: z.string().nullable().optional(),
  pickupAddress: z.string(),
  pickupLat: z.number(),
  pickupLng: z.number(),
  dropoffAddress: z.string(),
  dropoffLat: z.number(),
  dropoffLng: z.number(),
  status: z.enum(["pending", "assigned", "picked_up", "delivered"]).optional(),
  description: z.string(),
  price: z.number().int(),
  weightKg: z.number().nullable().optional(),
  notes: z.string().nullable().optional(),
  createdAt: z.coerce.date().optional(),
});

export type Profile = typeof profiles.$inferSelect;
export type InsertProfile = z.infer<typeof insertProfileSchema>;
export type Delivery = typeof deliveries.$inferSelect;
export type InsertDelivery = z.infer<typeof insertDeliverySchema>;
