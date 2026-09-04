import { useState, useEffect } from "react";
import { useForm, Controller } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import {
  Car, Package, ShieldCheck, Loader2,
  Mail, Phone, User, ChevronLeft, MapPin, Ruler, Weight,
} from "lucide-react";
import { AddressAutocomplete } from "./AddressAutocomplete";
import { MapPicker } from "./MapPicker";
import { useUpdateProfile } from "@/hooks/use-profiles";
import { useAuth } from "@/hooks/use-auth";
import { useClaimAdmin } from "@/hooks/use-admin";
import { useToast } from "@/hooks/use-toast";
import { useLocation } from "wouter";

const detailsSchema = z.object({
  displayName: z.string().min(1, "Full name is required"),
  phone: z.string().optional(),
  defaultAddress: z.string().optional(),
  defaultAddressCoords: z.tuple([z.number(), z.number()]).optional(),
});

type DetailsForm = z.infer<typeof detailsSchema>;

type Role = "customer" | "driver";

export function OnboardingWizard() {
  const { user } = useAuth();
  const { mutate: updateProfile, isPending } = useUpdateProfile();
  const { mutate: claimAdmin, isPending: isClaiming } = useClaimAdmin();
  const { toast } = useToast();
  const [, setLocation] = useLocation();

  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [role, setRole] = useState<Role | null>(null);
  const [showAdminClaim, setShowAdminClaim] = useState(false);

  const [serviceRadiusKm, setServiceRadiusKm] = useState(25);
  const [maxWeightKg, setMaxWeightKg] = useState("");
  const [isAvailable, setIsAvailable] = useState(false);

  const form = useForm<DetailsForm>({
    resolver: zodResolver(detailsSchema),
    defaultValues: { displayName: "", phone: "", defaultAddress: "", defaultAddressCoords: undefined },
  });

  useEffect(() => {
    if (user?.firstName || user?.lastName) {
      const name = [user.firstName, user.lastName].filter(Boolean).join(" ");
      if (name) form.setValue("displayName", name);
    }
  }, [user]);

  const defaultAddressCoords = form.watch("defaultAddressCoords");
  const totalSteps = role === "driver" ? 3 : 2;

  const submit = (
    details: DetailsForm,
    driverPrefs?: { serviceRadiusKm: number | null; maxWeightKg: number | null; isAvailable: boolean },
  ) => {
    updateProfile(
      {
        role: role!,
        displayName: details.displayName || null,
        phone: details.phone || null,
        defaultAddress: details.defaultAddress || null,
        defaultAddressLat: details.defaultAddressCoords?.[0] ?? null,
        defaultAddressLng: details.defaultAddressCoords?.[1] ?? null,
        ...(driverPrefs ?? {}),
      },
      {
        onSuccess: () => setLocation("/dashboard"),
        onError: () => toast({ title: "Error", description: "Failed to save profile. Please try again.", variant: "destructive" }),
      },
    );
  };

  const handleStep2Submit = (values: DetailsForm) => {
    if (role === "driver") {
      setStep(3);
    } else {
      submit(values);
    }
  };

  const handleDriverFinish = () => {
    submit(form.getValues(), {
      serviceRadiusKm,
      maxWeightKg: maxWeightKg ? parseFloat(maxWeightKg) : null,
      isAvailable,
    });
  };

  const handleDriverSkip = () => {
    submit(form.getValues(), { serviceRadiusKm: null, maxWeightKg: null, isAvailable: false });
  };

  const handleClaimAdmin = () => {
    claimAdmin(undefined, {
      onSuccess: () => {
        toast({ title: "Admin access granted", description: "You now have full admin access." });
        setLocation("/dashboard/admin");
      },
      onError: (err: any) => {
        toast({ title: "Cannot claim admin", description: err.message, variant: "destructive" });
      },
    });
  };

  return (
    <div className="min-h-screen flex items-center justify-center bg-muted/30 p-4">
      <div className="max-w-2xl w-full space-y-8">

        {/* Header */}
        <div className="text-center space-y-3">
          <h1 className="text-3xl font-bold tracking-tight">
            {step === 1 ? "How will you use SwiftShift?" : step === 2 ? "Your details" : "Driver preferences"}
          </h1>
          <p className="text-muted-foreground text-sm">
            {step === 1
              ? "Select your account type to get started."
              : step === 2
              ? "Tell us a bit about yourself — you can update these any time."
              : "Customise your working preferences — you can change these any time from your profile."}
          </p>

          {/* Progress */}
          <div className="flex justify-center items-center gap-2 pt-1">
            {[1, 2, ...(role === "driver" || step === 1 ? [3] : [])].map((s) => (
              <div
                key={s}
                className={`h-2 rounded-full transition-all duration-300 ${
                  s === step ? "w-6 bg-primary" : s < step ? "w-2 bg-primary/50" : "w-2 bg-muted-foreground/25"
                }`}
              />
            ))}
          </div>
          <p className="text-xs text-muted-foreground">Step {step} of {totalSteps}</p>
        </div>

        {/* ── STEP 1: Role selection ── */}
        {step === 1 && (
          <>
            <div className="grid md:grid-cols-2 gap-6">
              <Card
                className={`p-8 cursor-pointer transition-all hover:shadow-lg border-2 ${
                  role === "customer" ? "border-primary bg-primary/5" : "border-border hover:border-primary/50"
                }`}
                onClick={() => setRole("customer")}
                data-testid="card-role-customer"
              >
                <div className="h-14 w-14 bg-blue-100 rounded-2xl flex items-center justify-center text-blue-600 mb-6">
                  <Package className="w-7 h-7" />
                </div>
                <h3 className="text-xl font-bold mb-2">I want to send packages</h3>
                <p className="text-muted-foreground text-sm leading-relaxed">
                  Create delivery requests, track your items in real-time, and manage your delivery history.
                </p>
              </Card>

              <Card
                className={`p-8 cursor-pointer transition-all hover:shadow-lg border-2 ${
                  role === "driver" ? "border-primary bg-primary/5" : "border-border hover:border-primary/50"
                }`}
                onClick={() => setRole("driver")}
                data-testid="card-role-driver"
              >
                <div className="h-14 w-14 bg-purple-100 rounded-2xl flex items-center justify-center text-purple-600 mb-6">
                  <Car className="w-7 h-7" />
                </div>
                <h3 className="text-xl font-bold mb-2">I want to be a driver</h3>
                <p className="text-muted-foreground text-sm leading-relaxed">
                  Find delivery jobs nearby, manage your route, and earn money for every successful dropoff.
                </p>
              </Card>
            </div>

            <div className="flex justify-center pt-2">
              <Button
                size="lg"
                className="w-full md:w-auto min-w-[200px]"
                disabled={!role}
                onClick={() => role && setStep(2)}
                data-testid="button-confirm-role"
              >
                Continue as {role ? role.charAt(0).toUpperCase() + role.slice(1) : "…"}
              </Button>
            </div>

            <div className="flex justify-center gap-3">
              <Button variant="outline" size="sm" onClick={() => setLocation("/dashboard/admin")} data-testid="button-open-admin-dashboard">
                Admin Dashboard
              </Button>
            </div>

            <div className="text-center border-t border-border pt-6">
              {!showAdminClaim ? (
                <button
                  className="text-xs text-muted-foreground hover:text-foreground underline underline-offset-2 transition-colors"
                  onClick={() => setShowAdminClaim(true)}
                  data-testid="button-show-admin-claim"
                >
                  Setting up this platform? Claim admin access
                </button>
              ) : (
                <div className="space-y-3">
                  <div className="flex items-center justify-center gap-2 text-sm text-muted-foreground">
                    <ShieldCheck className="w-4 h-4 text-red-500" />
                    <span>This will grant you full admin access. Only works if no admin exists yet.</span>
                  </div>
                  <Button
                    variant="outline"
                    size="sm"
                    className="border-red-300 text-red-700 hover:bg-red-50"
                    onClick={handleClaimAdmin}
                    disabled={isClaiming}
                    data-testid="button-claim-admin"
                  >
                    {isClaiming ? <Loader2 className="w-3.5 h-3.5 animate-spin mr-2" /> : <ShieldCheck className="w-3.5 h-3.5 mr-2" />}
                    Claim Admin Access
                  </Button>
                </div>
              )}
            </div>
          </>
        )}

        {/* ── STEP 2: Basic details ── */}
        {step === 2 && (
          <form onSubmit={form.handleSubmit(handleStep2Submit)} className="space-y-5">
            {/* Email — read-only from Replit Auth */}
            <div className="space-y-1.5">
              <Label className="flex items-center gap-1.5 text-sm font-medium">
                <Mail className="w-3.5 h-3.5 text-muted-foreground" />
                Email address
              </Label>
              <div className="relative">
                <Input
                  value={user?.email ?? ""}
                  readOnly
                  tabIndex={-1}
                  className="bg-muted/50 text-muted-foreground cursor-default pr-32"
                  data-testid="input-email"
                />
                <span className="absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground select-none">
                  From your account
                </span>
              </div>
            </div>

            {/* Full name */}
            <div className="space-y-1.5">
              <Label className="flex items-center gap-1.5 text-sm font-medium">
                <User className="w-3.5 h-3.5 text-muted-foreground" />
                Full name <span className="text-destructive ml-0.5">*</span>
              </Label>
              <Input
                {...form.register("displayName")}
                placeholder="e.g. Alex Johnson"
                data-testid="input-display-name"
              />
              {form.formState.errors.displayName && (
                <p className="text-destructive text-xs">{form.formState.errors.displayName.message}</p>
              )}
            </div>

            {/* Phone */}
            <div className="space-y-1.5">
              <Label className="flex items-center gap-1.5 text-sm font-medium">
                <Phone className="w-3.5 h-3.5 text-muted-foreground" />
                Phone number
                <span className="text-muted-foreground font-normal text-xs ml-1">(optional)</span>
              </Label>
              <Input
                {...form.register("phone")}
                type="tel"
                placeholder="e.g. +1 555 000 1234"
                data-testid="input-phone"
              />
            </div>

            {/* Default address */}
            <div className="space-y-3 p-4 rounded-xl border border-border bg-muted/20">
              <div>
                <p className="text-sm font-semibold flex items-center gap-2">
                  <MapPin className="w-3.5 h-3.5 text-muted-foreground" />
                  Default address
                  <span className="text-muted-foreground font-normal text-xs">(optional)</span>
                </p>
                <p className="text-xs text-muted-foreground mt-1">
                  {role === "driver"
                    ? "Your home base — used to calculate distance to nearby jobs."
                    : "Pre-fills your pickup location when creating deliveries."}
                </p>
              </div>
              <Controller
                control={form.control}
                name="defaultAddress"
                render={({ field }) => (
                  <AddressAutocomplete
                    label=""
                    placeholder="Search for your address…"
                    value={field.value ?? ""}
                    coordinates={defaultAddressCoords ?? null}
                    onSelect={(address, coords) => {
                      form.setValue("defaultAddress", address);
                      form.setValue("defaultAddressCoords", coords);
                    }}
                    testId="input-default-address"
                  />
                )}
              />
              {defaultAddressCoords && (
                <MapPicker
                  value={defaultAddressCoords}
                  onChange={(pos) => form.setValue("defaultAddressCoords", pos)}
                />
              )}
            </div>

            <div className="flex justify-between pt-2 border-t">
              <Button type="button" variant="ghost" onClick={() => setStep(1)} data-testid="button-back-step1">
                <ChevronLeft className="w-4 h-4 mr-1" /> Back
              </Button>
              <Button type="submit" disabled={isPending && role === "customer"} data-testid="button-continue-step2">
                {isPending && role === "customer" ? <Loader2 className="w-4 h-4 animate-spin mr-2" /> : null}
                {role === "driver" ? "Continue" : "Finish setup"}
              </Button>
            </div>
          </form>
        )}

        {/* ── STEP 3: Driver preferences (optional) ── */}
        {step === 3 && (
          <div className="space-y-6">
            {/* Service radius */}
            <div className="space-y-3">
              <div className="flex items-center justify-between">
                <Label className="flex items-center gap-1.5 text-sm font-medium">
                  <Ruler className="w-3.5 h-3.5 text-muted-foreground" />
                  Pickup radius
                </Label>
                <span className="text-sm font-semibold text-primary tabular-nums">{serviceRadiusKm} km</span>
              </div>
              <input
                type="range"
                min={5}
                max={100}
                step={5}
                value={serviceRadiusKm}
                onChange={(e) => setServiceRadiusKm(Number(e.target.value))}
                className="w-full accent-primary cursor-pointer"
                data-testid="slider-service-radius"
              />
              <div className="flex justify-between text-xs text-muted-foreground">
                <span>5 km</span>
                <span>100 km</span>
              </div>
            </div>

            {/* Max weight */}
            <div className="space-y-1.5">
              <Label className="flex items-center gap-1.5 text-sm font-medium">
                <Weight className="w-3.5 h-3.5 text-muted-foreground" />
                Max package weight
                <span className="text-muted-foreground font-normal text-xs ml-1">(optional)</span>
              </Label>
              <div className="relative">
                <Input
                  type="number"
                  step="0.5"
                  min="0.5"
                  placeholder="No limit"
                  value={maxWeightKg}
                  onChange={(e) => setMaxWeightKg(e.target.value)}
                  className="pr-10"
                  data-testid="input-max-weight"
                />
                <span className="absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">kg</span>
              </div>
            </div>

            {/* Availability toggle */}
            <div className="flex items-center justify-between p-4 rounded-xl border border-border bg-muted/20">
              <div>
                <p className="text-sm font-medium">Start available for jobs</p>
                <p className="text-xs text-muted-foreground mt-0.5">You can toggle this any time from your dashboard.</p>
              </div>
              <Switch
                checked={isAvailable}
                onCheckedChange={setIsAvailable}
                data-testid="switch-available"
              />
            </div>

            <div className="flex justify-between items-center pt-2 border-t">
              <Button type="button" variant="ghost" onClick={() => setStep(2)} data-testid="button-back-step2">
                <ChevronLeft className="w-4 h-4 mr-1" /> Back
              </Button>
              <div className="flex gap-2">
                <Button
                  type="button"
                  variant="outline"
                  onClick={handleDriverSkip}
                  disabled={isPending}
                  data-testid="button-skip-driver-prefs"
                >
                  {isPending ? <Loader2 className="w-4 h-4 animate-spin mr-2" /> : null}
                  Skip for now
                </Button>
                <Button
                  type="button"
                  onClick={handleDriverFinish}
                  disabled={isPending}
                  data-testid="button-finish-driver"
                >
                  {isPending ? <Loader2 className="w-4 h-4 animate-spin mr-2" /> : null}
                  Finish setup
                </Button>
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
