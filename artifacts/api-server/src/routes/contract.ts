import { z } from "zod/v4";
import {
  deliveries,
  insertDeliverySchema,
  insertProfileSchema,
  profiles,
} from "@workspace/db";

const profileUpdateSchema = insertProfileSchema.partial();
const deliveryUpdateSchema = z.object({
  status: z.enum(["pending", "assigned", "picked_up", "delivered"]).optional(),
  driverId: z.string().nullable().optional(),
});

export const api = {
  profiles: {
    get: {
      path: "/api/profiles/me",
      response: z.custom<typeof profiles.$inferSelect>(),
    },
    update: {
      path: "/api/profiles/me",
      input: profileUpdateSchema,
    },
  },
  deliveries: {
    list: {
      path: "/api/deliveries",
      response: z.array(z.custom<typeof deliveries.$inferSelect>()),
    },
    get: {
      path: "/api/deliveries/:id",
      response: z.custom<typeof deliveries.$inferSelect>(),
    },
    create: {
      path: "/api/deliveries",
      input: insertDeliverySchema.omit({
        customerId: true,
        source: true,
        externalOrderId: true,
      }),
    },
    update: {
      path: "/api/deliveries/:id",
      input: deliveryUpdateSchema,
    },
  },
};