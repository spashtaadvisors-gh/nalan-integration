import { useState, useEffect, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Loader2, Phone, Mail, ArrowRight, CheckCircle2, RotateCcw } from "lucide-react";
import { useToast } from "@/hooks/use-toast";

type Step = "phone" | "phone-otp" | "email" | "email-otp";

const RESEND_COOLDOWN = 60;

function useResendTimer() {
  const [countdown, setCountdown] = useState(0);
  const intervalRef = useRef<ReturnType<typeof setInterval> | null>(null);

  function start() {
    setCountdown(RESEND_COOLDOWN);
    if (intervalRef.current) clearInterval(intervalRef.current);
    intervalRef.current = setInterval(() => {
      setCountdown((c) => {
        if (c <= 1) {
          clearInterval(intervalRef.current!);
          return 0;
        }
        return c - 1;
      });
    }, 1000);
  }

  useEffect(() => () => { if (intervalRef.current) clearInterval(intervalRef.current); }, []);

  return { countdown, start };
}

interface OtpLoginProps {
  onSuccess?: () => void;
}

export function OtpLogin({ onSuccess }: OtpLoginProps) {
  const queryClient = useQueryClient();
  const { toast } = useToast();

  const [step, setStep] = useState<Step>("phone");
  const [phone, setPhone] = useState("");
  const [phoneCode, setPhoneCode] = useState("");
  const [email, setEmail] = useState("");
  const [emailCode, setEmailCode] = useState("");
  const [loading, setLoading] = useState(false);

  const phoneTimer = useResendTimer();
  const emailTimer = useResendTimer();

  async function apiPost(path: string, body: object) {
    const res = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      credentials: "include",
      body: JSON.stringify(body),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.message ?? "Request failed");
    return data;
  }

  async function handleSendPhoneOtp(e: React.FormEvent) {
    e.preventDefault();
    if (!phone.trim()) return;
    setLoading(true);
    try {
      await apiPost("/api/auth/send-phone-otp", { phone: phone.trim() });
      phoneTimer.start();
      setStep("phone-otp");
    } catch (err: any) {
      toast({ title: "Error", description: err.message, variant: "destructive" });
    } finally {
      setLoading(false);
    }
  }

  async function handleResendPhoneOtp() {
    if (phoneTimer.countdown > 0) return;
    setLoading(true);
    try {
      await apiPost("/api/auth/send-phone-otp", { phone: phone.trim() });
      phoneTimer.start();
      setPhoneCode("");
      toast({ title: "Code resent", description: `New code sent to ${phone}` });
    } catch (err: any) {
      toast({ title: "Error", description: err.message, variant: "destructive" });
    } finally {
      setLoading(false);
    }
  }

  async function handleVerifyPhoneOtp(e: React.FormEvent) {
    e.preventDefault();
    if (phoneCode.length !== 6) return;
    setLoading(true);
    try {
      const data = await apiPost("/api/auth/verify-phone-otp", { phone: phone.trim(), code: phoneCode });
      if (data.email) {
        setEmail(data.email);
      }
      setStep("email");
    } catch (err: any) {
      toast({ title: "Invalid code", description: err.message, variant: "destructive" });
      setPhoneCode("");
    } finally {
      setLoading(false);
    }
  }

  async function handleSendEmailOtp(e: React.FormEvent) {
    e.preventDefault();
    if (!email.trim()) return;
    setLoading(true);
    try {
      await apiPost("/api/auth/send-email-otp", { email: email.trim() });
      emailTimer.start();
      setStep("email-otp");
    } catch (err: any) {
      toast({ title: "Error", description: err.message, variant: "destructive" });
    } finally {
      setLoading(false);
    }
  }

  async function handleResendEmailOtp() {
    if (emailTimer.countdown > 0) return;
    setLoading(true);
    try {
      await apiPost("/api/auth/send-email-otp", { email: email.trim() });
      emailTimer.start();
      setEmailCode("");
      toast({ title: "Code resent", description: `New code sent to ${email}` });
    } catch (err: any) {
      toast({ title: "Error", description: err.message, variant: "destructive" });
    } finally {
      setLoading(false);
    }
  }

  async function handleVerifyEmailOtp(e: React.FormEvent) {
    e.preventDefault();
    if (emailCode.length !== 6) return;
    setLoading(true);
    try {
      await apiPost("/api/auth/verify-email-otp", { email: email.trim(), code: emailCode });
      await queryClient.invalidateQueries({ queryKey: ["/api/auth/user"] });
      onSuccess?.();
    } catch (err: any) {
      toast({ title: "Invalid code", description: err.message, variant: "destructive" });
      setEmailCode("");
    } finally {
      setLoading(false);
    }
  }

  if (step === "phone") {
    return (
      <form onSubmit={handleSendPhoneOtp} className="space-y-4">
        <div className="space-y-2">
          <Label htmlFor="otp-phone" className="text-sm font-medium">
            Phone number
          </Label>
          <div className="relative">
            <Phone className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
            <Input
              id="otp-phone"
              type="tel"
              placeholder="+1 555 000 0000"
              className="pl-9"
              value={phone}
              onChange={(e) => setPhone(e.target.value)}
              autoComplete="tel"
              data-testid="input-phone"
              required
            />
          </div>
          <p className="text-xs text-muted-foreground">
            We'll send a 6-digit code to verify your number.
          </p>
        </div>
        <Button
          type="submit"
          className="w-full"
          disabled={loading || !phone.trim()}
          data-testid="button-send-phone-otp"
        >
          {loading ? (
            <Loader2 className="w-4 h-4 animate-spin mr-2" />
          ) : (
            <ArrowRight className="w-4 h-4 mr-2" />
          )}
          Send Code
        </Button>
      </form>
    );
  }

  if (step === "phone-otp") {
    return (
      <form onSubmit={handleVerifyPhoneOtp} className="space-y-4">
        <div className="space-y-2">
          <Label htmlFor="otp-phone-code" className="text-sm font-medium">
            Verification code
          </Label>
          <p className="text-xs text-muted-foreground">
            Code sent to{" "}
            <span className="font-medium text-foreground">{phone}</span>{" "}
            <button
              type="button"
              className="underline text-primary"
              onClick={() => { setStep("phone"); setPhoneCode(""); }}
            >
              Change
            </button>
          </p>
          <Input
            id="otp-phone-code"
            type="text"
            inputMode="numeric"
            placeholder="123456"
            maxLength={6}
            className="text-center text-xl tracking-widest font-mono"
            value={phoneCode}
            onChange={(e) => setPhoneCode(e.target.value.replace(/\D/g, "").slice(0, 6))}
            autoComplete="one-time-code"
            data-testid="input-phone-otp"
            autoFocus
          />
        </div>
        <Button
          type="submit"
          className="w-full"
          disabled={loading || phoneCode.length !== 6}
          data-testid="button-verify-phone-otp"
        >
          {loading ? (
            <Loader2 className="w-4 h-4 animate-spin mr-2" />
          ) : (
            <CheckCircle2 className="w-4 h-4 mr-2" />
          )}
          Verify Code
        </Button>
        <div className="text-center">
          {phoneTimer.countdown > 0 ? (
            <span className="text-xs text-muted-foreground">
              Resend in {phoneTimer.countdown}s
            </span>
          ) : (
            <button
              type="button"
              className="text-xs text-primary underline flex items-center gap-1 mx-auto"
              onClick={handleResendPhoneOtp}
              disabled={loading}
              data-testid="button-resend-phone-otp"
            >
              <RotateCcw className="w-3 h-3" />
              Resend code
            </button>
          )}
        </div>
      </form>
    );
  }

  if (step === "email") {
    const isReturningUser = !!email;
    return (
      <form onSubmit={handleSendEmailOtp} className="space-y-4">
        <div className="space-y-2">
          <Label htmlFor="otp-email" className="text-sm font-medium">
            Email address
          </Label>
          <div className="relative">
            <Mail className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
            <Input
              id="otp-email"
              type="email"
              placeholder="you@example.com"
              className="pl-9"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              autoComplete="email"
              data-testid="input-email"
              required
            />
          </div>
          <p className="text-xs text-muted-foreground">
            {isReturningUser
              ? "Confirm your email to complete sign-in."
              : "Required to complete sign-in and recover your account."}
          </p>
        </div>
        <Button
          type="submit"
          className="w-full"
          disabled={loading || !email.trim()}
          data-testid="button-send-email-otp"
        >
          {loading ? (
            <Loader2 className="w-4 h-4 animate-spin mr-2" />
          ) : (
            <Mail className="w-4 h-4 mr-2" />
          )}
          Send Email Code
        </Button>
      </form>
    );
  }

  if (step === "email-otp") {
    return (
      <form onSubmit={handleVerifyEmailOtp} className="space-y-4">
        <div className="space-y-2">
          <Label htmlFor="otp-email-code" className="text-sm font-medium">
            Email verification code
          </Label>
          <p className="text-xs text-muted-foreground">
            Code sent to{" "}
            <span className="font-medium text-foreground">{email}</span>{" "}
            <button
              type="button"
              className="underline text-primary"
              onClick={() => { setStep("email"); setEmailCode(""); }}
            >
              Change
            </button>
          </p>
          <Input
            id="otp-email-code"
            type="text"
            inputMode="numeric"
            placeholder="123456"
            maxLength={6}
            className="text-center text-xl tracking-widest font-mono"
            value={emailCode}
            onChange={(e) => setEmailCode(e.target.value.replace(/\D/g, "").slice(0, 6))}
            autoComplete="one-time-code"
            data-testid="input-email-otp"
            autoFocus
          />
        </div>
        <Button
          type="submit"
          className="w-full"
          disabled={loading || emailCode.length !== 6}
          data-testid="button-verify-email-otp"
        >
          {loading ? (
            <Loader2 className="w-4 h-4 animate-spin mr-2" />
          ) : (
            <CheckCircle2 className="w-4 h-4 mr-2" />
          )}
          Verify &amp; Sign In
        </Button>
        <div className="text-center">
          {emailTimer.countdown > 0 ? (
            <span className="text-xs text-muted-foreground">
              Resend in {emailTimer.countdown}s
            </span>
          ) : (
            <button
              type="button"
              className="text-xs text-primary underline flex items-center gap-1 mx-auto"
              onClick={handleResendEmailOtp}
              disabled={loading}
              data-testid="button-resend-email-otp"
            >
              <RotateCcw className="w-3 h-3" />
              Resend code
            </button>
          )}
        </div>
      </form>
    );
  }

  return null;
}
