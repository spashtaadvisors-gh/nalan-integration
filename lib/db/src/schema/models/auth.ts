import { sql } from "drizzle-orm";
import { bigint, index, jsonb, numeric, pgTable, serial, text, timestamp, uuid, varchar } from "drizzle-orm/pg-core";

export const sessions = pgTable(
  "isessions",
  {
    sid: varchar("sid").primaryKey(),
    sess: jsonb("sess").notNull(),
    expire: timestamp("expire").notNull(),
  },
  (table) => [index("idx_session_expire").on(table.expire)],
);

export const deliveryPartners = pgTable("delivery_partners", {
  id: uuid("user_id").primaryKey().default(sql`gen_random_uuid()`),
  fullName: varchar("full_name", { length: 200 }),
  phone: varchar("phone", { length: 30 }).unique(),
  phoneNumber: varchar("phone_number", { length: 30 })
    .generatedAlwaysAs(sql`phone`, { mode: "stored" })
    .unique(),
  email: varchar("email", { length: 255 }).unique(),
  firstName: varchar("first_name", { length: 255 }),
  lastName: varchar("last_name", { length: 255 }),
  profileImageUrl: varchar("profile_image_url", { length: 255 }),
  rating: numeric("rating", { precision: 3, scale: 2 }),
  totalCompletedDeliveries: bigint("total_completed_deliveries", { mode: "number" }).default(0).notNull(),
  addressLabel: varchar("address_label", { length: 50 }),
  addressLine1: varchar("address_line1", { length: 255 }),
  addressLine2: varchar("address_line2", { length: 255 }),
  addressCity: varchar("address_city", { length: 100 }),
  addressState: varchar("address_state", { length: 100 }),
  addressPostalCode: varchar("address_postal_code", { length: 20 }),
  addressCountry: varchar("address_country", { length: 100 }),
  addressLatitude: numeric("address_latitude", { precision: 10, scale: 7 }),
  addressLongitude: numeric("address_longitude", { precision: 10, scale: 7 }),
  approvedAt: timestamp("approved_at", { withTimezone: true }),
  createdAt: timestamp("created_at", { withTimezone: true }).defaultNow().notNull(),
  updatedAt: timestamp("updated_at", { withTimezone: true }).defaultNow().notNull(),
});

export const otpCodes = pgTable("otp_codes", {
  id: serial("id").primaryKey(),
  target: varchar("target").notNull(),
  code: varchar("code", { length: 6 }).notNull(),
  type: text("type", { enum: ["phone", "email"] }).notNull(),
  partnerUserId: uuid("partner_user_id").references(() => deliveryPartners.id),
  expiresAt: timestamp("expires_at").notNull(),
  usedAt: timestamp("used_at"),
});

export type UpsertDeliveryPartner = typeof deliveryPartners.$inferInsert;
export type DeliveryPartner = typeof deliveryPartners.$inferSelect;