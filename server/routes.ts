import type { Express } from "express";
import { createServer, type Server } from "http";
import { storage } from "./storage";
import { api } from "@shared/routes";
import { setupAuth, registerAuthRoutes } from "./replit_integrations/auth";
import { z } from "zod";
import { db } from "./db";
import { profiles } from "@shared/schema";
import { eq } from "drizzle-orm";

// Middleware: authenticated
function requireAuth(req: any, res: any, next: any) {
  if (!req.isAuthenticated()) return res.status(401).json({ message: "Unauthorized" });
  next();
}

// Middleware: admin only
async function requireAdmin(req: any, res: any, next: any) {
  if (!req.isAuthenticated()) return res.status(401).json({ message: "Unauthorized" });
  const userId = req.user.claims.sub;
  const profile = await storage.getProfile(userId);
  if (!profile || profile.role !== "admin") return res.status(403).json({ message: "Forbidden" });
  next();
}

export async function registerRoutes(
  httpServer: Server,
  app: Express
): Promise<Server> {
  await setupAuth(app);
  registerAuthRoutes(app);

  // ── Profile Routes ──────────────────────────────────────────────────────────

  app.get(api.profiles.get.path, requireAuth, async (req: any, res) => {
    const userId = req.user.claims.sub;
    const profile = await storage.getProfile(userId);
    if (!profile) return res.status(404).json({ message: "Profile not found" });
    res.json(profile);
  });

  app.put(api.profiles.update.path, requireAuth, async (req: any, res) => {
    const userId = req.user.claims.sub;
    try {
      const input = api.profiles.update.input.parse(req.body);
      let profile = await storage.getProfile(userId);
      if (profile) {
        profile = await storage.updateProfile(userId, input);
      } else {
        if (!input.role) return res.status(400).json({ message: "Role is required for new profile" });
        profile = await storage.createProfile({ userId, role: input.role, currentLat: input.currentLat, currentLng: input.currentLng });
      }
      res.json(profile);
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  // ── Delivery Routes ─────────────────────────────────────────────────────────

  app.get(api.deliveries.list.path, requireAuth, async (req: any, res) => {
    const userId = req.user.claims.sub;
    const profile = await storage.getProfile(userId);
    if (!profile) return res.status(403).json({ message: "Profile setup required" });

    let deliveries;
    if (profile.role === "customer" || profile.role === "admin") {
      deliveries = await storage.getUserDeliveries(userId, "customer");
    } else {
      const status = req.query.status as string;
      if (status === "pending") {
        deliveries = await storage.getAvailableDeliveries();
      } else if (status === "assigned" || status === "picked_up") {
        const all = await storage.getUserDeliveries(userId, "driver");
        deliveries = all.filter(d => d.status === status);
      } else {
        const assigned = await storage.getUserDeliveries(userId, "driver");
        const pending = await storage.getAvailableDeliveries();
        deliveries = [...assigned, ...pending];
      }
    }
    res.json(deliveries);
  });

  app.get(api.deliveries.get.path, requireAuth, async (req, res) => {
    const delivery = await storage.getDelivery(Number(req.params.id));
    if (!delivery) return res.status(404).json({ message: "Delivery not found" });
    res.json(delivery);
  });

  app.post(api.deliveries.create.path, requireAuth, async (req: any, res) => {
    const userId = req.user.claims.sub;
    try {
      const input = api.deliveries.create.input.parse(req.body);
      const delivery = await storage.createDelivery({ ...input, customerId: userId, status: "pending" });
      res.status(201).json(delivery);
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  app.patch(api.deliveries.update.path, requireAuth, async (req, res) => {
    try {
      const input = api.deliveries.update.input.parse(req.body);
      const delivery = await storage.updateDelivery(Number(req.params.id), input);
      res.json(delivery);
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  // ── Admin Routes ────────────────────────────────────────────────────────────

  // Bootstrap: claim admin if none exists yet
  app.post("/api/admin/claim", requireAuth, async (req: any, res) => {
    const userId = req.user.claims.sub;
    const exists = await storage.adminExists();
    if (exists) {
      return res.status(403).json({ message: "An admin already exists. Contact your admin to be promoted." });
    }
    let profile = await storage.getProfile(userId);
    if (profile) {
      profile = await storage.updateProfile(userId, { role: "admin" });
    } else {
      profile = await storage.createProfile({ userId, role: "admin" });
    }
    res.json(profile);
  });

  // Stats overview
  app.get("/api/admin/stats", requireAdmin, async (_req, res) => {
    const allDeliveries = await storage.getAllDeliveries();
    const allUsers = await storage.getAllUsers();
    res.json({
      totalDeliveries: allDeliveries.length,
      pending: allDeliveries.filter(d => d.status === "pending").length,
      assigned: allDeliveries.filter(d => d.status === "assigned").length,
      pickedUp: allDeliveries.filter(d => d.status === "picked_up").length,
      delivered: allDeliveries.filter(d => d.status === "delivered").length,
      hangingDeliveries: allDeliveries.filter(d => d.status === "assigned" || d.status === "picked_up").length,
      totalUsers: allUsers.length,
      totalDrivers: allUsers.filter(u => u.role === "driver").length,
      totalCustomers: allUsers.filter(u => u.role === "customer").length,
    });
  });

  // All deliveries
  app.get("/api/admin/deliveries", requireAdmin, async (_req, res) => {
    const all = await storage.getAllDeliveries();
    res.json(all);
  });

  // Force-update a delivery (status, unassign driver, etc.)
  app.patch("/api/admin/deliveries/:id", requireAdmin, async (req, res) => {
    const schema = z.object({
      status: z.enum(["pending", "assigned", "picked_up", "delivered"]).optional(),
      driverId: z.string().nullable().optional(),
    });
    try {
      const input = schema.parse(req.body);
      const delivery = await storage.updateDelivery(Number(req.params.id), input as any);
      res.json(delivery);
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  // Delete a delivery
  app.delete("/api/admin/deliveries/:id", requireAdmin, async (req, res) => {
    await storage.deleteDelivery(Number(req.params.id));
    res.status(204).send();
  });

  // All users with profiles
  app.get("/api/admin/users", requireAdmin, async (_req, res) => {
    const all = await storage.getAllUsers();
    res.json(all);
  });

  // Change a user's role
  app.patch("/api/admin/users/:userId/role", requireAdmin, async (req, res) => {
    const schema = z.object({ role: z.enum(["customer", "driver", "admin"]) });
    try {
      const { role } = schema.parse(req.body);
      const { userId } = req.params;
      let profile = await storage.getProfile(userId);
      if (profile) {
        profile = await storage.updateProfile(userId, { role });
      } else {
        profile = await storage.createProfile({ userId, role });
      }
      res.json(profile);
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  return httpServer;
}
