// @ts-nocheck
import { createHash, randomBytes } from "node:crypto";
import session from "express-session";
import connectPg from "connect-pg-simple";
import type { Express, RequestHandler } from "express";
import { db, users, otpCodes, profiles, trustedMobileDevices, mobileSessions } from "@workspace/db";
import { eq, and, gt, isNull } from "drizzle-orm";
import { z } from "zod/v4";

declare module "express-session" {
  interface SessionData { userId?: string; phoneVerified?: boolean; emailVerified?: boolean; }
}

const OTP_TTL_MS = 10 * 60 * 1000;
const MOBILE_SESSION_TTL_MS = 30 * 24 * 60 * 60 * 1000;
const hashSecret = (value: string) => createHash("sha256").update(value).digest("hex");
export const normalizePhone = (phone: string) => {
  const normalized = phone.trim().replace(/[^\d+]/g, "").replace(/(?!^)\+/g, "");
  if (!/^\+?\d{7,15}$/.test(normalized)) throw new Error("Invalid phone number");
  return normalized.startsWith("+") ? normalized : `+${normalized}`;
};
const generateOtp = () => String(100000 + (randomBytes(4).readUInt32BE(0) % 900000));
const generateToken = () => randomBytes(32).toString("base64url");

export function getSession() {
  const sessionTtl = 7 * 24 * 60 * 60 * 1000;
  const PgStore = connectPg(session);
  return session({
    secret: process.env.SESSION_SECRET!,
    store: new PgStore({ conString: process.env.DATABASE_URL, createTableIfMissing: true, ttl: sessionTtl, tableName: "sessions" }),
    resave: false, saveUninitialized: false,
    cookie: { httpOnly: true, secure: process.env.NODE_ENV === "production", maxAge: sessionTtl },
  });
}

/** Cookie sessions require both web factors; bearer sessions are issued after phone OTP. */
export const isAuthenticated: RequestHandler = async (req: any, res, next) => {
  if (req.session?.userId && req.session.phoneVerified && req.session.emailVerified) {
    req.authUserId = req.session.userId;
    return next();
  }
  const header = req.get("authorization");
  if (!header?.startsWith("Bearer ")) return res.status(401).json({ message: "Unauthorized" });
  const token = header.slice(7);
  if (!token) return res.status(401).json({ message: "Unauthorized" });
  try {
    const [mobileSession] = await db.select().from(mobileSessions).where(and(
      eq(mobileSessions.tokenHash, hashSecret(token)), isNull(mobileSessions.revokedAt), gt(mobileSessions.expiresAt, new Date()),
    )).limit(1);
    if (!mobileSession) return res.status(401).json({ message: "Unauthorized" });
    await db.update(mobileSessions).set({ lastUsedAt: new Date() }).where(eq(mobileSessions.id, mobileSession.id));
    req.authUserId = mobileSession.userId;
    req.mobileSessionId = mobileSession.id;
    next();
  } catch (err) {
    req.log?.error({ err }, "Mobile bearer authentication failed");
    res.status(500).json({ message: "Authentication failed" });
  }
};

export const isPartiallyAuthenticated: RequestHandler = (req: any, res, next) => {
  if (!req.session?.userId || !req.session?.phoneVerified) return res.status(401).json({ message: "Phone verification required" });
  next();
};
/** Administrative bootstrap remains a fully verified web-session operation. */
export const isFullyVerifiedCookie: RequestHandler = (req: any, res, next) => {
  if (!req.session?.userId || !req.session.phoneVerified || !req.session.emailVerified) return res.status(401).json({ message: "Unauthorized" });
  req.authUserId = req.session.userId;
  next();
};

async function issueMobileSession(userId: string, deviceId: string) {
  const token = generateToken();
  await db.insert(mobileSessions).values({
    userId, deviceId, tokenHash: hashSecret(token), expiresAt: new Date(Date.now() + MOBILE_SESSION_TTL_MS),
  });
  return token;
}
async function registrationStatus(userId: string) {
  const [profile] = await db.select({ id: profiles.id }).from(profiles).where(eq(profiles.userId, userId)).limit(1);
  return !profile;
}

export function setupAuth(app: Express) {
  app.set("trust proxy", 1);
  app.use(getSession());
  const phoneSchema = z.string().min(7);
  const mobileStartSchema = z.object({ phone: phoneSchema, deviceId: z.string().min(32).max(2048) });
  const mobileVerifySchema = mobileStartSchema.extend({ code: z.string().regex(/^\d{6}$/) });
  const phoneVerifySchema = z.object({ phone: phoneSchema, code: z.string().regex(/^\d{6}$/) });

  const createPhoneOtp = async (phone: string) => {
    const code = generateOtp();
    await db.insert(otpCodes).values({ target: phone, code, type: "phone", expiresAt: new Date(Date.now() + OTP_TTL_MS) });
    return code;
  };
  const devCode = (code: string) => process.env.NODE_ENV !== "production" ? { debugCode: code } : {};

  app.post("/api/mobile/auth/start", async (req, res) => {
    try {
      const { deviceId, phone: unnormalizedPhone } = mobileStartSchema.parse(req.body);
      const phone = normalizePhone(unnormalizedPhone);
      const [device] = await db.select().from(trustedMobileDevices).where(and(eq(trustedMobileDevices.secretHash, hashSecret(deviceId)), isNull(trustedMobileDevices.revokedAt))).limit(1);
      if (device) {
        const [user] = await db.select().from(users).where(and(eq(users.id, device.userId), eq(users.phone, phone))).limit(1);
        if (user) {
          await db.update(trustedMobileDevices).set({ lastUsedAt: new Date() }).where(eq(trustedMobileDevices.id, device.id));
          const token = await issueMobileSession(user.id, device.id);
          return res.json({ next: "authenticated", token, needsRegistration: await registrationStatus(user.id) });
        }
      }
      const code = await createPhoneOtp(phone);
      res.json({ next: "otp", ...devCode(code) });
    } catch (err) {
      if (err instanceof z.ZodError || err instanceof Error && err.message === "Invalid phone number") return res.status(400).json({ message: "Invalid mobile authentication input" });
      req.log.error({ err }, "Mobile authentication start failed");
      res.status(500).json({ message: "Failed to start authentication" });
    }
  });

  app.post("/api/mobile/auth/verify", async (req, res) => {
    try {
      const { deviceId, code, phone: unnormalizedPhone } = mobileVerifySchema.parse(req.body);
      const phone = normalizePhone(unnormalizedPhone);
      const [otp] = await db.select().from(otpCodes).where(and(eq(otpCodes.target, phone), eq(otpCodes.type, "phone"), eq(otpCodes.code, code), isNull(otpCodes.usedAt), gt(otpCodes.expiresAt, new Date()))).limit(1);
      if (!otp) return res.status(400).json({ message: "Invalid or expired code" });
      const [consumedOtp] = await db
        .update(otpCodes)
        .set({ usedAt: new Date() })
        .where(and(eq(otpCodes.id, otp.id), isNull(otpCodes.usedAt)))
        .returning({ id: otpCodes.id });
      if (!consumedOtp) return res.status(400).json({ message: "Invalid or expired code" });
      let [user] = await db.select().from(users).where(eq(users.phone, phone)).limit(1);
      if (!user) [user] = await db.insert(users).values({ phone }).returning();
      const secretHash = hashSecret(deviceId);
      let [device] = await db.select().from(trustedMobileDevices).where(eq(trustedMobileDevices.secretHash, secretHash)).limit(1);
      if (device && device.userId !== user.id) return res.status(409).json({ message: "Device is already linked to another account" });
      if (device) await db.update(trustedMobileDevices).set({ revokedAt: null, lastUsedAt: new Date() }).where(eq(trustedMobileDevices.id, device.id));
      else [device] = await db.insert(trustedMobileDevices).values({ userId: user.id, secretHash }).returning();
      const token = await issueMobileSession(user.id, device.id);
      res.json({ token, needsRegistration: await registrationStatus(user.id), user });
    } catch (err) {
      if (err instanceof z.ZodError || err instanceof Error && err.message === "Invalid phone number") return res.status(400).json({ message: "Invalid mobile authentication input" });
      req.log.error({ err }, "Mobile authentication verification failed");
      res.status(500).json({ message: "Verification failed" });
    }
  });

  app.post("/api/mobile/auth/logout", isAuthenticated, async (req: any, res) => {
    if (!req.mobileSessionId) return res.status(400).json({ message: "A bearer token is required" });
    await db.update(mobileSessions).set({ revokedAt: new Date() }).where(eq(mobileSessions.id, req.mobileSessionId));
    res.json({ success: true });
  });

  app.post("/api/auth/send-phone-otp", async (req, res) => {
    try { const code = await createPhoneOtp(normalizePhone(phoneSchema.parse(req.body.phone))); res.json({ success: true, ...devCode(code) }); }
    catch (err) { if (err instanceof z.ZodError || err instanceof Error && err.message === "Invalid phone number") return res.status(400).json({ message: "Invalid phone number" }); req.log.error({ err }, "Phone OTP send failed"); res.status(500).json({ message: "Failed to send OTP" }); }
  });
  app.post("/api/auth/verify-phone-otp", async (req: any, res) => {
    try {
      const { code, phone: rawPhone } = phoneVerifySchema.parse(req.body); const phone = normalizePhone(rawPhone);
      const [otp] = await db.select().from(otpCodes).where(and(eq(otpCodes.target, phone), eq(otpCodes.type, "phone"), eq(otpCodes.code, code), isNull(otpCodes.usedAt), gt(otpCodes.expiresAt, new Date()))).limit(1);
      if (!otp) return res.status(400).json({ message: "Invalid or expired code" });
      await db.update(otpCodes).set({ usedAt: new Date() }).where(eq(otpCodes.id, otp.id));
      let [user] = await db.select().from(users).where(eq(users.phone, phone)).limit(1); const isNewUser = !user;
      if (!user) [user] = await db.insert(users).values({ phone }).returning();
      req.session.userId = user.id; req.session.phoneVerified = true; req.session.emailVerified = false;
      await new Promise<void>((resolve, reject) => req.session.save((error: any) => error ? reject(error) : resolve()));
      res.json({ success: true, userId: user.id, isNewUser, email: user.email ?? null });
    } catch (err) { if (err instanceof z.ZodError || err instanceof Error && err.message === "Invalid phone number") return res.status(400).json({ message: "Invalid phone number" }); req.log.error({ err }, "Phone OTP verify failed"); res.status(500).json({ message: "Verification failed" }); }
  });
  const emailSchema = z.object({ email: z.string().email() });
  const emailVerifySchema = emailSchema.extend({ code: z.string().regex(/^\d{6}$/) });
  app.post("/api/auth/send-email-otp", isPartiallyAuthenticated, async (req: any, res) => {
    try {
      const { email } = emailSchema.parse(req.body);
      const code = generateOtp();
      await db.insert(otpCodes).values({ target: email, code, type: "email", userId: req.session.userId, expiresAt: new Date(Date.now() + OTP_TTL_MS) });
      if (process.env.RESEND_API_KEY) {
        const { Resend } = await import("resend");
        await new Resend(process.env.RESEND_API_KEY).emails.send({ from: "SwiftShift <noreply@swiftshift.app>", to: email, subject: "Your SwiftShift verification code", html: `<p>Your SwiftShift verification code is: <strong>${code}</strong></p>` });
      }
      res.json({ success: true, ...devCode(code) });
    } catch (err) { if (err instanceof z.ZodError) return res.status(400).json({ message: "Invalid email" }); req.log.error({ err }, "Email OTP send failed"); res.status(500).json({ message: "Failed to send email OTP" }); }
  });
  app.post("/api/auth/verify-email-otp", isPartiallyAuthenticated, async (req: any, res) => {
    try {
      const { email, code } = emailVerifySchema.parse(req.body);
      const [otp] = await db.select().from(otpCodes).where(and(eq(otpCodes.target, email), eq(otpCodes.type, "email"), eq(otpCodes.userId, req.session.userId), eq(otpCodes.code, code), isNull(otpCodes.usedAt), gt(otpCodes.expiresAt, new Date()))).limit(1);
      if (!otp) return res.status(400).json({ message: "Invalid or expired code" });
      await db.update(otpCodes).set({ usedAt: new Date() }).where(eq(otpCodes.id, otp.id));
      await db.update(users).set({ email, updatedAt: new Date() }).where(eq(users.id, req.session.userId));
      req.session.emailVerified = true;
      await new Promise<void>((resolve, reject) => req.session.save((error: any) => error ? reject(error) : resolve()));
      res.json({ success: true, userId: req.session.userId, isNewUser: !otp.userId });
    } catch (err) { if (err instanceof z.ZodError) return res.status(400).json({ message: "Invalid email or code" }); req.log.error({ err }, "Email OTP verify failed"); res.status(500).json({ message: "Verification failed" }); }
  });
  app.get("/api/auth/user", isAuthenticated, async (req: any, res) => {
    const [user] = await db.select().from(users).where(eq(users.id, req.authUserId)).limit(1);
    if (!user) return res.status(404).json({ message: "User not found" });
    res.json(user);
  });
  app.post("/api/auth/logout", (req: any, res) => {
    req.session.destroy((err: any) => {
      if (err) req.log?.error({ err }, "Web logout failed");
      res.clearCookie("connect.sid"); res.json({ success: true });
    });
  });
}