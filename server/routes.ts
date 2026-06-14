import type { Express } from "express";
import { createServer, type Server } from "http";
import { storage } from "./storage";
import { api } from "@shared/routes";
import { setupAuth, registerAuthRoutes } from "./replit_integrations/auth";
import { z } from "zod";

function requireAuth(req: any, res: any, next: any) {
  if (!req.isAuthenticated()) return res.status(401).json({ message: "Unauthorized" });
  next();
}

async function requireAdmin(req: any, res: any, next: any) {
  if (!req.isAuthenticated()) return res.status(401).json({ message: "Unauthorized" });
  const profile = await storage.getProfile(req.user.claims.sub);
  if (!profile || profile.role !== "admin") return res.status(403).json({ message: "Forbidden" });
  next();
}

export async function registerRoutes(httpServer: Server, app: Express): Promise<Server> {
  setupAuth(app);
  registerAuthRoutes(app);

  app.get(api.profiles.get.path, requireAuth, async (req: any, res) => {
    const profile = await storage.getProfile(req.user.claims.sub);
    if (!profile) return res.status(404).json({ message: "Profile not found" });
    res.json(profile);
  });

  app.put(api.profiles.update.path, requireAuth, async (req: any, res) => {
    try {
      const input = api.profiles.update.input.parse(req.body);
      const userId = req.user.claims.sub;
      let profile = await storage.getProfile(userId);
      if (profile) profile = await storage.updateProfile(userId, input);
      else profile = await storage.createProfile({ userId, role: input.role ?? "customer", currentLat: input.currentLat, currentLng: input.currentLng, isAvailable: input.isAvailable ?? false, displayName: input.displayName, phone: input.phone, defaultAddress: input.defaultAddress, defaultAddressLat: input.defaultAddressLat, defaultAddressLng: input.defaultAddressLng, serviceRadiusKm: input.serviceRadiusKm, maxWeightKg: input.maxWeightKg });
      res.json(profile);
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  app.get(api.deliveries.list.path, requireAuth, async (req: any, res) => {
    const profile = await storage.getProfile(req.user.claims.sub);
    if (!profile) return res.status(403).json({ message: "Profile setup required" });
    if (profile.role === "customer" || profile.role === "admin") return res.json(await storage.getUserDeliveries(req.user.claims.sub, "customer"));
    const status = req.query.status as string;
    if (status === "pending") return res.json(await storage.getAvailableDeliveries());
    if (status === "assigned" || status === "picked_up") return res.json((await storage.getUserDeliveries(req.user.claims.sub, "driver")).filter(d => d.status === status));
    res.json([...(await storage.getUserDeliveries(req.user.claims.sub, "driver")), ...(await storage.getAvailableDeliveries())]);
  });

  app.get(api.deliveries.get.path, requireAuth, async (req, res) => {
    const delivery = await storage.getDelivery(Number(req.params.id));
    if (!delivery) return res.status(404).json({ message: "Delivery not found" });
    res.json(delivery);
  });

  app.post(api.deliveries.create.path, requireAuth, async (req: any, res) => {
    try {
      const input = api.deliveries.create.input.parse(req.body);
      const delivery = await storage.createDelivery({ ...input, customerId: req.user.claims.sub, status: "pending" } as any);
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

  // Customer cancel: owner can cancel their own pending+unassigned delivery
  app.delete("/api/deliveries/:id", requireAuth, async (req: any, res) => {
    const id = Number(req.params.id);
    const userId = req.user.claims.sub;
    const delivery = await storage.getDelivery(id);
    if (!delivery) return res.status(404).json({ message: "Delivery not found" });
    if (delivery.customerId !== userId) return res.status(403).json({ message: "Not your delivery" });
    if (delivery.status !== "pending" || delivery.driverId) return res.status(409).json({ message: "Cannot cancel — a driver has already accepted this delivery" });
    await storage.deleteDelivery(id);
    res.status(204).send();
  });

  // Atomic claim: only succeeds if delivery is still pending+unassigned
  app.post("/api/deliveries/:id/claim", requireAuth, async (req: any, res) => {
    const id = Number(req.params.id);
    const driverId = req.user.claims.sub;
    const profile = await storage.getProfile(driverId);
    if (!profile || profile.role !== "driver") return res.status(403).json({ message: "Only drivers can claim deliveries" });
    const claimed = await storage.claimDelivery(id, driverId);
    if (!claimed) {
      const current = await storage.getDelivery(id);
      return res.status(409).json({ message: "This delivery was already taken by another driver", delivery: current });
    }
    res.json(claimed);
  });

  app.post("/api/profiles/me/switch-role", requireAuth, async (req: any, res) => {
    const schema = z.object({ role: z.enum(["customer", "driver"]) });
    try {
      const { role } = schema.parse(req.body);
      const userId = req.user.claims.sub;
      const profile = await storage.getProfile(userId);
      if (!profile) return res.status(404).json({ message: "Profile not found" });
      if (profile.role === "admin") return res.status(403).json({ message: "Admins cannot switch roles this way" });
      if (profile.role === role) return res.status(400).json({ message: "Already in that role" });
      const updated = await storage.updateProfile(userId, { role });
      res.json(updated);
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  app.post("/api/admin/claim", requireAuth, async (req: any, res) => {
    const exists = await storage.adminExists();
    if (exists) return res.status(403).json({ message: "An admin already exists. Contact your admin to be promoted." });
    const userId = req.user.claims.sub;
    const profile = await storage.getProfile(userId);
    const updated = profile ? await storage.updateProfile(userId, { role: "admin" }) : await storage.createProfile({ userId, role: "admin" });
    res.json(updated);
  });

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

  app.get("/api/admin/deliveries", requireAdmin, async (_req, res) => res.json(await storage.getAllDeliveries()));
  app.get("/api/admin/transactions", requireAdmin, async (_req, res) => res.json(await storage.getAllTransactions()));
  app.get("/api/admin/users", requireAdmin, async (_req, res) => res.json(await storage.getAllUsers()));
  app.get("/api/admin/breakdown", requireAdmin, async (_req, res) => {
    const [deliveries, users, transactions] = await Promise.all([
      storage.getAllDeliveries(),
      storage.getAllUsers(),
      storage.getAllTransactions(),
    ]);
    res.json({ deliveries, users, transactions });
  });

  app.patch("/api/admin/deliveries/:id/claim", requireAdmin, async (req: any, res) => {
    const schema = z.object({ driverId: z.string() });
    try {
      const { driverId } = schema.parse(req.body);
      const id = Number(req.params.id);
      const current = await storage.getDelivery(id);
      if (!current) return res.status(404).json({ message: "Delivery not found" });
      if (current.status !== "pending" || current.driverId) return res.status(409).json({ message: "This delivery was already taken by another driver" });
      const updated = await storage.claimDelivery(id, driverId);
      if (!updated) return res.status(409).json({ message: "This delivery was already taken by another driver" });
      res.json(updated);
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  app.patch("/api/admin/deliveries/:id", requireAdmin, async (req, res) => {
    const schema = z.object({ status: z.enum(["pending", "assigned", "picked_up", "delivered"]).optional(), driverId: z.string().nullable().optional() });
    try {
      const input = schema.parse(req.body);
      res.json(await storage.updateDelivery(Number(req.params.id), input as any));
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  app.delete("/api/admin/deliveries/:id", requireAdmin, async (req, res) => {
    await storage.deleteDelivery(Number(req.params.id));
    res.status(204).send();
  });

  app.patch("/api/admin/users/:userId/role", requireAdmin, async (req, res) => {
    const schema = z.object({ role: z.enum(["customer", "driver", "admin"]) });
    try {
      const { role } = schema.parse(req.body);
      const { userId } = req.params;
      const profile = await storage.getProfile(userId);
      res.json(profile ? await storage.updateProfile(userId, { role }) : await storage.createProfile({ userId, role }));
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      throw err;
    }
  });

  return httpServer;
}
