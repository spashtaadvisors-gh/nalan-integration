import session from "express-session";
import connectPg from "connect-pg-simple";
import type { Express, RequestHandler } from "express";
import { db } from "./db";
import { users, otpCodes } from "@shared/models/auth";
import { eq, and, gt } from "drizzle-orm";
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
      html: `<p>Your verification code is: <strong>${code}</strong></p><p>This code expires in 10 minutes.</p>`,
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
    secret: process.env.SESSION_SECRET ?? "swiftshift-dev-secret",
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

export function setupAuth(app: Express) {
  app.set("trust proxy", 1);
  app.use(getSession());

  const sendOtpSchema = z.object({ phone: z.string().min(7, "Invalid phone number") });
  const verifyOtpSchema = z.object({ phone: z.string(), code: z.string().length(6) });
  const sendEmailSchema = z.object({ email: z.string().email("Invalid email") });
  const verifyEmailSchema = z.object({ email: z.string().email(), code: z.string().length(6) });

  app.post("/api/auth/send-otp", async (req, res) => {
    try {
      const { phone } = sendOtpSchema.parse(req.body);
      const code = generateOtp();
      const expiresAt = new Date(Date.now() + 10 * 60 * 1000);

      await db.insert(otpCodes).values({ target: phone, code, type: "phone", expiresAt });

      console.log(`[AUTH] Phone OTP for ${phone}: ${code}`);
      res.json({ success: true });
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      console.error("send-otp error:", err);
      res.status(500).json({ message: "Failed to send OTP" });
    }
  });

  app.post("/api/auth/verify-otp", async (req, res) => {
    try {
      const { phone, code } = verifyOtpSchema.parse(req.body);

      const [otpRow] = await db
        .select()
        .from(otpCodes)
        .where(
          and(
            eq(otpCodes.target, phone),
            eq(otpCodes.type, "phone"),
            eq(otpCodes.code, code),
            eq(otpCodes.used, false),
            gt(otpCodes.expiresAt, new Date())
          )
        )
        .limit(1);

      if (!otpRow) return res.status(400).json({ message: "Invalid or expired code" });

      await db.update(otpCodes).set({ used: true }).where(eq(otpCodes.id, otpRow.id));

      let [user] = await db.select().from(users).where(eq(users.phone, phone)).limit(1);
      if (!user) {
        [user] = await db.insert(users).values({ phone }).returning();
      }

      req.session.userId = user.id;
      req.session.phoneVerified = true;

      await new Promise<void>((resolve, reject) =>
        req.session.save((err) => (err ? reject(err) : resolve()))
      );

      res.json({ success: true, userId: user.id });
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      console.error("verify-otp error:", err);
      res.status(500).json({ message: "Verification failed" });
    }
  });

  app.post("/api/auth/send-email-otp", isAuthenticated, async (req: any, res) => {
    try {
      const { email } = sendEmailSchema.parse(req.body);
      const code = generateOtp();
      const expiresAt = new Date(Date.now() + 10 * 60 * 1000);

      await db.insert(otpCodes).values({ target: email, code, type: "email", expiresAt });

      await sendEmailOtp(email, code);
      res.json({ success: true });
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      console.error("send-email-otp error:", err);
      res.status(500).json({ message: "Failed to send email OTP" });
    }
  });

  app.post("/api/auth/verify-email-otp", isAuthenticated, async (req: any, res) => {
    try {
      const { email, code } = verifyEmailSchema.parse(req.body);

      const [otpRow] = await db
        .select()
        .from(otpCodes)
        .where(
          and(
            eq(otpCodes.target, email),
            eq(otpCodes.type, "email"),
            eq(otpCodes.code, code),
            eq(otpCodes.used, false),
            gt(otpCodes.expiresAt, new Date())
          )
        )
        .limit(1);

      if (!otpRow) return res.status(400).json({ message: "Invalid or expired code" });

      await db.update(otpCodes).set({ used: true }).where(eq(otpCodes.id, otpRow.id));

      await db.update(users).set({ email, updatedAt: new Date() }).where(eq(users.id, req.session.userId));

      req.session.emailVerified = true;
      await new Promise<void>((resolve, reject) =>
        req.session.save((err) => (err ? reject(err) : resolve()))
      );

      res.json({ success: true });
    } catch (err) {
      if (err instanceof z.ZodError) return res.status(400).json({ message: err.errors[0].message });
      console.error("verify-email-otp error:", err);
      res.status(500).json({ message: "Verification failed" });
    }
  });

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

export const isAuthenticated: RequestHandler = (req: any, res, next) => {
  if (!req.session?.userId) return res.status(401).json({ message: "Unauthorized" });
  next();
};
