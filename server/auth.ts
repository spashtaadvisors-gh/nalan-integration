import session from "express-session";
import connectPg from "connect-pg-simple";
import type { Express, RequestHandler } from "express";
import { db } from "./db";
import { users, otpCodes } from "@shared/models/auth";
import { eq, and, gt, isNull } from "drizzle-orm";
import { z } from "zod";

declare module "express-session" {
  interface SessionData {
    userId?: string;
    phoneVerified?: boolean;
    emailVerified?: boolean;
  }
}

function generateOtp(): string {
  return Math.floor(100000 + Math.random() * 900000).toString();
}

async function sendEmailOtp(email: string, code: string): Promise<void> {
  if (process.env.RESEND_API_KEY) {
    const { Resend } = await import("resend");
    const resend = new Resend(process.env.RESEND_API_KEY);
    await resend.emails.send({
      from: "SwiftShift <noreply@swiftshift.app>",
      to: email,
      subject: "Your SwiftShift verification code",
      html: `<p>Your SwiftShift verification code is: <strong>${code}</strong></p><p>This code expires in 10 minutes.</p>`,
    });
  } else {
    console.log(`[AUTH] Email OTP for ${email}: ${code}`);
  }
}

export function getSession() {
  const sessionTtl = 7 * 24 * 60 * 60 * 1000;
  const PgStore = connectPg(session);
  const sessionStore = new PgStore({
    conString: process.env.DATABASE_URL,
    createTableIfMissing: true,
    ttl: sessionTtl,
    tableName: "sessions",
  });
  return session({
    secret: process.env.SESSION_SECRET!,
    store: sessionStore,
    resave: false,
    saveUninitialized: false,
    cookie: {
      httpOnly: true,
      secure: process.env.NODE_ENV === "production",
      maxAge: sessionTtl,
    },
  });
}

/** Requires phone OTP verified only — used for email 2FA endpoints */
export const isPartiallyAuthenticated: RequestHandler = (req: any, res, next) => {
  if (!req.session?.userId || !req.session?.phoneVerified) {
    return res.status(401).json({ message: "Phone verification required" });
  }
  next();
};

/** Requires BOTH phone AND email OTP verified — used for all app routes */
export const isAuthenticated: RequestHandler = (req: any, res, next) => {
  if (!req.session?.userId || !req.session?.phoneVerified || !req.session?.emailVerified) {
    return res.status(401).json({ message: "Unauthorized" });
  }
  next();
};

export function setupAuth(app: Express) {
  app.set("trust proxy", 1);
  app.use(getSession());

  const sendPhoneOtpSchema = z.object({ phone: z.string().min(7, "Invalid phone number") });
  const verifyPhoneOtpSchema = z.object({ phone: z.string(), code: z.string().length(6) });
  const sendEmailOtpSchema = z.object({ email: z.string().email("Invalid email") });
  const verifyEmailOtpSchema = z.object({ email: z.string().email(), code: z.string().length(6) });

  // Step 1 — send phone OTP (unauthenticated)
  app.post("/api/auth/send-phone-otp", async (req, res) => {
    try {
      const { phone } = sendPhoneOtpSchema.parse(req.body);
      const code = generateOtp();
      const expiresAt = new Date(Date.now() + 10 * 60 * 1000);

      await db.insert(otpCodes).values({ target: phone, code, type: "phone", expiresAt });

      console.log(`[AUTH] Phone OTP for ${phone}: ${code}`);
      res.json({ success: true });
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      console.error("send-phone-otp error:", err);
      res.status(500).json({ message: "Failed to send OTP" });
    }
  });

  // Step 2 — verify phone OTP → partially authenticated (phone done, email pending)
  app.post("/api/auth/verify-phone-otp", async (req, res) => {
    try {
      const { phone, code } = verifyPhoneOtpSchema.parse(req.body);

      const [otpRow] = await db
        .select()
        .from(otpCodes)
        .where(
          and(
            eq(otpCodes.target, phone),
            eq(otpCodes.type, "phone"),
            eq(otpCodes.code, code),
            isNull(otpCodes.usedAt),
            gt(otpCodes.expiresAt, new Date())
          )
        )
        .limit(1);

      if (!otpRow) return res.status(400).json({ message: "Invalid or expired code" });

      await db.update(otpCodes).set({ usedAt: new Date() }).where(eq(otpCodes.id, otpRow.id));

      let [user] = await db.select().from(users).where(eq(users.phone, phone)).limit(1);
      const isNewUser = !user;
      if (!user) {
        [user] = await db.insert(users).values({ phone }).returning();
      }

      req.session.userId = user.id;
      req.session.phoneVerified = true;
      req.session.emailVerified = false;

      await new Promise<void>((resolve, reject) =>
        req.session.save((err: any) => (err ? reject(err) : resolve()))
      );

      res.json({ success: true, userId: user.id, isNewUser, email: user.email ?? null });
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      console.error("verify-phone-otp error:", err);
      res.status(500).json({ message: "Verification failed" });
    }
  });

  // Step 3 — send email OTP (requires phone verified)
  app.post("/api/auth/send-email-otp", isPartiallyAuthenticated, async (req: any, res) => {
    try {
      const { email } = sendEmailOtpSchema.parse(req.body);
      const code = generateOtp();
      const expiresAt = new Date(Date.now() + 10 * 60 * 1000);

      await db.insert(otpCodes).values({
        target: email,
        code,
        type: "email",
        userId: req.session.userId,
        expiresAt,
      });

      await sendEmailOtp(email, code);
      res.json({ success: true });
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      console.error("send-email-otp error:", err);
      res.status(500).json({ message: "Failed to send email OTP" });
    }
  });

  // Step 4 — verify email OTP → fully authenticated (both factors done)
  app.post("/api/auth/verify-email-otp", isPartiallyAuthenticated, async (req: any, res) => {
    try {
      const { email, code } = verifyEmailOtpSchema.parse(req.body);

      const [otpRow] = await db
        .select()
        .from(otpCodes)
        .where(
          and(
            eq(otpCodes.target, email),
            eq(otpCodes.type, "email"),
            eq(otpCodes.userId, req.session.userId),
            eq(otpCodes.code, code),
            isNull(otpCodes.usedAt),
            gt(otpCodes.expiresAt, new Date())
          )
        )
        .limit(1);

      if (!otpRow) return res.status(400).json({ message: "Invalid or expired code" });

      await db.update(otpCodes).set({ usedAt: new Date() }).where(eq(otpCodes.id, otpRow.id));
      await db.update(users).set({ email, updatedAt: new Date() }).where(eq(users.id, req.session.userId));

      req.session.emailVerified = true;
      await new Promise<void>((resolve, reject) =>
        req.session.save((err: any) => (err ? reject(err) : resolve()))
      );

      res.json({ success: true, userId: req.session.userId, isNewUser: !otpRow.userId });
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      console.error("verify-email-otp error:", err);
      res.status(500).json({ message: "Verification failed" });
    }
  });

  // Get fully-authenticated user
  app.get("/api/auth/user", isAuthenticated, async (req: any, res) => {
    try {
      const [user] = await db.select().from(users).where(eq(users.id, req.session.userId)).limit(1);
      if (!user) return res.status(404).json({ message: "User not found" });
      res.json(user);
    } catch (err) {
      console.error("auth/user error:", err);
      res.status(500).json({ message: "Failed to fetch user" });
    }
  });

  app.post("/api/auth/logout", (req: any, res) => {
    req.session.destroy((err: any) => {
      if (err) console.error("logout error:", err);
      res.clearCookie("connect.sid");
      res.json({ success: true });
    });
  });
}
