import { z } from 'zod';
import { insertDeliverySchema, insertProfileSchema, deliveries, profiles } from './schema';

export const errorSchemas = {
  validation: z.object({
    message: z.string(),
    field: z.string().optional(),
  }),
  notFound: z.object({
    message: z.string(),
  }),
  internal: z.object({
    message: z.string(),
  }),
};

const profileUpdateSchema = insertProfileSchema.partial();
const deliveryUpdateSchema = z.object({
  status: z.enum(['pending', 'assigned', 'picked_up', 'delivered']).optional(),
  driverId: z.string().nullable().optional(),
});

export const api = {
  profiles: {
    get: {
      method: 'GET' as const,
      path: '/api/profiles/me',
      responses: {
        200: z.custom<typeof profiles.$inferSelect>(),
        404: errorSchemas.notFound,
      },
    },
    update: {
      method: 'PUT' as const,
      path: '/api/profiles/me',
      input: profileUpdateSchema,
      responses: {
        200: z.custom<typeof profiles.$inferSelect>(),
        400: errorSchemas.validation,
      },
    },
  },
  deliveries: {
    list: {
      method: 'GET' as const,
      path: '/api/deliveries',
      input: z.object({
        role: z.enum(['customer', 'driver']).optional(),
        status: z.enum(['pending', 'assigned', 'picked_up', 'delivered']).optional(),
      }).optional(),
      responses: {
        200: z.array(z.custom<typeof deliveries.$inferSelect & { customer?: any, driver?: any }>()),
      },
    },
    get: {
      method: 'GET' as const,
      path: '/api/deliveries/:id',
      responses: {
        200: z.custom<typeof deliveries.$inferSelect>(),
        404: errorSchemas.notFound,
      },
    },
    create: {
      method: 'POST' as const,
      path: '/api/deliveries',
      input: insertDeliverySchema.omit({ customerId: true, source: true, externalOrderId: true }),
      responses: {
        201: z.custom<typeof deliveries.$inferSelect>(),
        400: errorSchemas.validation,
      },
    },
    update: {
      method: 'PATCH' as const,
      path: '/api/deliveries/:id',
      input: deliveryUpdateSchema,
      responses: {
        200: z.custom<typeof deliveries.$inferSelect>(),
        404: errorSchemas.notFound,
      },
    },
  },
};

export function buildUrl(path: string, params?: Record<string, string | number>): string {
  let url = path;
  if (params) {
    Object.entries(params).forEach(([key, value]) => {
      if (url.includes(`:${key}`)) {
        url = url.replace(`:${key}`, String(value));
      }
    });
  }
  return url;
}
