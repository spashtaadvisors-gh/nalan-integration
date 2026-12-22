import { relations } from "drizzle-orm";
import { integer, pgTable, serial, text, timestamp, uuid, varchar } from "drizzle-orm/pg-core";
import { z } from "zod/v4";
import { deliveryPartners } from "./models/auth";

export * from "./models/auth";

export const deliveries = pgTable("deliveries", {
  id: serial("id").primaryKey(),
  deliveryId: uuid("delivery_id").defaultRandom().notNull().unique(),
  freshmartOrderId: integer("freshmart_order_id").notNull(),
  freshmartOrderNumber: varchar("freshmart_order_number", { length: 100 }).notNull(),
  driverId: uuid("driver_id").references(() => deliveryPartners.id),
  freshmartCustomerId: uuid("freshmart_customer_id"),
  pickupWarehouseId: integer("pickup_warehouse_id").notNull(),
  specialInstructions: text("special_instructions").default("").notNull(),
  status: text("status", {
    enum: ["REQUESTED", "MATCHING", "ASSIGNED", "PICKED_UP", "DELIVERED", "CANCELLED", "FAILED"],
  }).default("REQUESTED").notNull(),
  dropoffLine1: varchar("dropoff_line1", { length: 255 }),
  dropoffLine2: varchar("dropoff_line2", { length: 255 }),
  dropoffCity: varchar("dropoff_city", { length: 100 }),
  dropoffState: varchar("dropoff_state", { length: 100 }),
  dropoffPostalCode: varchar("dropoff_postal_code", { length: 20 }),
  dropoffCountry: varchar("dropoff_country", { length: 100 }).default("US"),
  requestedAt: timestamp("requested_at", { withTimezone: true }),
  assignedAt: timestamp("assigned_at", { withTimezone: true }),
  pickedUpAt: timestamp("picked_up_at", { withTimezone: true }),
  deliveredAt: timestamp("delivered_at", { withTimezone: true }),
  createdAt: timestamp("created_at", { withTimezone: true }).defaultNow().notNull(),
  updatedAt: timestamp("updated_at", { withTimezone: true }).defaultNow().notNull(),
});

export const deliveriesRelations = relations(deliveries, ({ one }) => ({
  driver: one(deliveryPartners, {
    fields: [deliveries.driverId],
    references: [deliveryPartners.id],
    relationName: "driver_deliveries",
  }),
}));

export const deliveryPartnersRelations = relations(deliveryPartners, ({ many }) => ({
  deliveries: many(deliveries, { relationName: "driver_deliveries" }),
}));

export const insertDeliverySchema = z.object({
  freshmartOrderId: z.number().int(),
  freshmartOrderNumber: z.string().max(100),
  driverId: z.string().uuid().nullable().optional(),
  freshmartCustomerId: z.string().uuid().nullable().optional(),
  pickupWarehouseId: z.number().int().positive(),
  specialInstructions: z.string().optional(),
  status: z.enum(["REQUESTED", "MATCHING", "ASSIGNED", "PICKED_UP", "DELIVERED", "CANCELLED", "FAILED"]).optional(),
  dropoffLine1: z.string().max(255).nullable().optional(),
  dropoffLine2: z.string().max(255).nullable().optional(),
  dropoffCity: z.string().max(100).nullable().optional(),
  dropoffState: z.string().max(100).nullable().optional(),
  dropoffPostalCode: z.string().max(20).nullable().optional(),
  dropoffCountry: z.string().max(100).nullable().optional(),
  requestedAt: z.coerce.date().nullable().optional(),
  assignedAt: z.coerce.date().nullable().optional(),
  pickedUpAt: z.coerce.date().nullable().optional(),
  deliveredAt: z.coerce.date().nullable().optional(),
});

export type Delivery = typeof deliveries.$inferSelect;
export type InsertDelivery = z.infer<typeof insertDeliverySchema>;
