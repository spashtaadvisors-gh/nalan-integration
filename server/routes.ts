import type { Express } from "express";
import { createServer, type Server } from "http";
import { storage } from "./storage";
import { api } from "@shared/routes";
import { setupAuth, registerAuthRoutes } from "./replit_integrations/auth";
import { z } from "zod";
import { db } from "./db";
import { profiles } from "@shared/schema";

export async function registerRoutes(
  httpServer: Server,
  app: Express
): Promise<Server> {
  // Auth setup
  await setupAuth(app);
  registerAuthRoutes(app);

  // Profile Routes
  app.get(api.profiles.get.path, async (req, res) => {
    if (!req.isAuthenticated()) return res.status(401).send();
    // @ts-ignore
    const userId = req.user.claims.sub;
    const profile = await storage.getProfile(userId);
    if (!profile) return res.status(404).json({ message: "Profile not found" });
    res.json(profile);
  });

  app.put(api.profiles.update.path, async (req, res) => {
    if (!req.isAuthenticated()) return res.status(401).send();
    // @ts-ignore
    const userId = req.user.claims.sub;
    try {
      const input = api.profiles.update.input.parse(req.body);
      
      let profile = await storage.getProfile(userId);
      if (profile) {
        profile = await storage.updateProfile(userId, input);
      } else {
        // Create if not exists (upsert logic basically)
        // Ensure required fields for create are present or default
        if (!input.role) {
             return res.status(400).json({ message: "Role is required for new profile" });
        }
        profile = await storage.createProfile({
          userId,
          role: input.role,
          currentLat: input.currentLat,
          currentLng: input.currentLng
        });
      }
      res.json(profile);
    } catch (err) {
      if (err instanceof z.ZodError) {
        return res.status(400).json({ message: err.errors[0].message });
      }
      throw err;
    }
  });

  // Delivery Routes
  app.get(api.deliveries.list.path, async (req, res) => {
    if (!req.isAuthenticated()) return res.status(401).send();
    // @ts-ignore
    const userId = req.user.claims.sub;
    
    // Determine context based on query params or profile
    const profile = await storage.getProfile(userId);
    if (!profile) return res.status(403).json({ message: "Profile setup required" });

    let deliveries;
    if (profile.role === 'customer') {
      deliveries = await storage.getUserDeliveries(userId, 'customer');
    } else {
      // Driver logic
      const status = req.query.status as string;
      if (status === 'pending') {
         deliveries = await storage.getAvailableDeliveries();
      } else if (status === 'assigned' || status === 'picked_up') {
         // Show specific active statuses for driver
         const allDriverDeliveries = await storage.getUserDeliveries(userId, 'driver');
         deliveries = allDriverDeliveries.filter(d => d.status === status);
      } else {
         // Default to all relevant deliveries for driver (assigned/picked_up/pending)
         const assigned = await storage.getUserDeliveries(userId, 'driver');
         const pending = await storage.getAvailableDeliveries();
         deliveries = [...assigned, ...pending];
      }
    }
    
    // For now, simple return. In a real app we'd join with users/profiles to get names
    res.json(deliveries);
  });

  app.get(api.deliveries.get.path, async (req, res) => {
    if (!req.isAuthenticated()) return res.status(401).send();
    const delivery = await storage.getDelivery(Number(req.params.id));
    if (!delivery) return res.status(404).json({ message: "Delivery not found" });
    res.json(delivery);
  });

  app.post(api.deliveries.create.path, async (req, res) => {
    if (!req.isAuthenticated()) return res.status(401).send();
    // @ts-ignore
    const userId = req.user.claims.sub;
    
    try {
      const input = api.deliveries.create.input.parse(req.body);
      const delivery = await storage.createDelivery({
        ...input,
        customerId: userId,
        status: 'pending'
      });
      res.status(201).json(delivery);
    } catch (err) {
      if (err instanceof z.ZodError) {
        return res.status(400).json({ message: err.errors[0].message });
      }
      throw err;
    }
  });

  app.patch(api.deliveries.update.path, async (req, res) => {
    if (!req.isAuthenticated()) return res.status(401).send();
    
    try {
      const input = api.deliveries.update.input.parse(req.body);
      const delivery = await storage.updateDelivery(Number(req.params.id), input);
      res.json(delivery);
    } catch (err) {
      if (err instanceof z.ZodError) {
        return res.status(400).json({ message: err.errors[0].message });
      }
      throw err;
    }
  });

  // Seeding
  if (process.env.NODE_ENV !== "production") {
    const existingProfiles = await db.select().from(profiles).limit(1);
    if (existingProfiles.length === 0) {
      // Create some initial data if needed, but since we rely on Auth users, 
      // we can't easily seed users. We can only seed deliveries if we have users.
      // So skipping automatic seeding for now as it depends on real auth users.
      console.log("Database ready. Log in to create profiles and deliveries.");
    }
  }

  return httpServer;
}
