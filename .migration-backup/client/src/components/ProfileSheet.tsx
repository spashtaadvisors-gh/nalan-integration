import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useLocation } from "wouter";
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetDescription,
} from "@/components/ui/sheet";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import { AddressAutocomplete } from "./AddressAutocomplete";
import { useProfile, useUpdateProfile, useSwitchRole } from "@/hooks/use-profiles";
import { useAuth } from "@/hooks/use-auth";
import { useToast } from "@/hooks/use-toast";
import { Switch } from "@/components/ui/switch";
import { Loader2, User, Phone, MapPin, Shield, Radius, Weight, Power, RefreshCw, ArrowLeftRight } from "lucide-react";

const schema = z.object({
  displayName: z.string().min(1, "Name is required").max(80),
  phone: z.string().max(30).optional().or(z.literal("")),
  defaultAddress: z.string().optional().or(z.literal("")),
  defaultAddressLat: z.number().optional(),
  defaultAddressLng: z.number().optional(),
  serviceRadiusKm: z.number().min(0.5).max(500).optional().or(z.literal("" as any)),
  maxWeightKg: z.number().min(0.1).max(5000).optional().or(z.literal("" as any)),
  isAvailable: z.boolean().optional(),
  allowRoleSwitching: z.boolean().optional(),
});

type FormValues = z.infer<typeof schema>;

interface ProfileSheetProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function ProfileSheet({ open, onOpenChange }: ProfileSheetProps) {
  const { user } = useAuth();
  const { data: profile } = useProfile();
  const { mutate: updateProfile, isPending } = useUpdateProfile();
  const { mutate: switchRole, isPending: isSwitching } = useSwitchRole();
  const { toast } = useToast();
  const [, setLocation] = useLocation();

  const [defaultAddressCoords, setDefaultAddressCoords] = useState<[number, number] | null>(null);
  const [showRoleDialog, setShowRoleDialog] = useState(false);

  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      displayName: "",
      phone: "",
      defaultAddress: "",
      serviceRadiusKm: undefined,
      maxWeightKg: undefined,
    },
  });

  useEffect(() => {
    if (open && profile) {
      const nameFromProfile = profile.displayName ?? "";
      const nameFromAuth = [user?.firstName, user?.lastName].filter(Boolean).join(" ");
      form.reset({
        displayName: nameFromProfile || nameFromAuth,
        phone: profile.phone ?? "",
        defaultAddress: profile.defaultAddress ?? "",
        serviceRadiusKm: (profile as any).serviceRadiusKm ?? undefined,
        maxWeightKg: (profile as any).maxWeightKg ?? undefined,
        isAvailable: profile.isAvailable ?? false,
        allowRoleSwitching: profile.allowRoleSwitching ?? true,
      });
      if (profile.defaultAddressLat && profile.defaultAddressLng) {
        setDefaultAddressCoords([profile.defaultAddressLat, profile.defaultAddressLng]);
      } else {
        setDefaultAddressCoords(null);
      }
    }
  }, [open, profile, user]);

  const onSubmit = (values: FormValues) => {
    updateProfile(
      {
        displayName: values.displayName,
        phone: values.phone || null,
        defaultAddress: values.defaultAddress || null,
        defaultAddressLat: values.defaultAddressLat ?? (defaultAddressCoords?.[0] ?? null),
        defaultAddressLng: values.defaultAddressLng ?? (defaultAddressCoords?.[1] ?? null),
        serviceRadiusKm: (values.serviceRadiusKm as any) === "" ? null : values.serviceRadiusKm ?? null,
        maxWeightKg: (values.maxWeightKg as any) === "" ? null : values.maxWeightKg ?? null,
        isAvailable: values.isAvailable ?? false,
        allowRoleSwitching: values.allowRoleSwitching ?? true,
      } as any,
      {
        onSuccess: () => {
          toast({ title: "Profile saved", description: "Your profile has been updated." });
          onOpenChange(false);
        },
        onError: () => {
          toast({ title: "Error", description: "Failed to save profile.", variant: "destructive" });
        },
      }
    );
  };

  const targetRole = profile?.role === "driver" ? "customer" : "driver";

  const handleConfirmRoleSwitch = () => {
    switchRole(targetRole, {
      onSuccess: () => {
        setShowRoleDialog(false);
        onOpenChange(false);
        toast({
          title: "Account type changed",
          description: `You are now a ${targetRole}. Redirecting to your dashboard.`,
        });
        setLocation("/dashboard");
      },
      onError: (err: any) => {
        setShowRoleDialog(false);
        toast({
          title: "Could not switch role",
          description: err.message ?? "Something went wrong.",
          variant: "destructive",
        });
      },
    });
  };

  const roleLabel = profile?.role === "driver" ? "Driver" : profile?.role === "admin" ? "Admin" : "Customer";
  const roleColor = profile?.role === "driver"
    ? "bg-blue-100 text-blue-700"
    : profile?.role === "admin"
      ? "bg-red-100 text-red-700"
      : "bg-gray-100 text-gray-700";

  const isDriver = profile?.role === "driver";
  const isAdmin = profile?.role === "admin";

  return (
    <>
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetContent className="w-full sm:max-w-md overflow-y-auto">
          <SheetHeader className="pb-4">
            <SheetTitle className="flex items-center gap-2 text-xl">
              <div className="h-10 w-10 rounded-full bg-primary/10 flex items-center justify-center">
                <User className="w-5 h-5 text-primary" />
              </div>
              My Profile
            </SheetTitle>
            <SheetDescription>
              Update your display name, contact info, and preferences.
            </SheetDescription>
          </SheetHeader>

          {/* Role badge + auth info */}
          <div className="flex items-center gap-3 mb-6 p-3 rounded-xl bg-muted/40 border border-border">
            <div className="flex-1 min-w-0">
              <p className="text-xs text-muted-foreground">Signed in as</p>
              <p className="text-sm font-medium truncate">{user?.email ?? user?.id}</p>
            </div>
            <span className={`text-xs font-semibold px-2.5 py-1 rounded-full flex items-center gap-1 ${roleColor}`}>
              <Shield className="w-3 h-3" />
              {roleLabel}
            </span>
          </div>

          <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-5">

            {/* Display name */}
            <div className="space-y-2">
              <Label className="flex items-center gap-1.5">
                <User className="w-3.5 h-3.5 text-muted-foreground" />
                Display Name
              </Label>
              <Input
                {...form.register("displayName")}
                placeholder="Your full name"
                data-testid="input-display-name"
              />
              {form.formState.errors.displayName && (
                <p className="text-destructive text-xs">{form.formState.errors.displayName.message}</p>
              )}
            </div>

            {/* Phone */}
            <div className="space-y-2">
              <Label className="flex items-center gap-1.5">
                <Phone className="w-3.5 h-3.5 text-muted-foreground" />
                Phone Number
                <span className="text-muted-foreground font-normal text-xs ml-1">(optional)</span>
              </Label>
              <Input
                {...form.register("phone")}
                type="tel"
                placeholder="+1 (555) 000-0000"
                data-testid="input-phone"
              />
              {form.formState.errors.phone && (
                <p className="text-destructive text-xs">{form.formState.errors.phone.message}</p>
              )}
            </div>

            <Separator />

            {/* Default address */}
            <div className="space-y-2">
              <Label className="flex items-center gap-1.5">
                <MapPin className="w-3.5 h-3.5 text-muted-foreground" />
                Default Pickup Address
                <span className="text-muted-foreground font-normal text-xs ml-1">(optional)</span>
              </Label>
              <p className="text-xs text-muted-foreground -mt-1">
                Pre-fills the pickup location when you create a new delivery.
              </p>
              <AddressAutocomplete
                label=""
                placeholder="Search your home or office address..."
                value={form.watch("defaultAddress") ?? ""}
                coordinates={defaultAddressCoords}
                onSelect={(address, coords) => {
                  form.setValue("defaultAddress", address, { shouldValidate: true });
                  form.setValue("defaultAddressLat", coords[0]);
                  form.setValue("defaultAddressLng", coords[1]);
                  setDefaultAddressCoords(coords);
                }}
                testId="input-default-address"
              />
            </div>

            {/* Driver-only: service radius + weight capacity */}
            {isDriver && (
              <>
                <Separator />
                <div className="space-y-1 mb-1">
                  <p className="text-sm font-semibold">Driver Filters</p>
                  <p className="text-xs text-muted-foreground">
                    These preferences filter which orders appear in your available jobs list.
                  </p>
                </div>

                <div className="grid grid-cols-2 gap-4">
                  <div className="space-y-2">
                    <Label className="flex items-center gap-1.5">
                      <Radius className="w-3.5 h-3.5 text-muted-foreground" />
                      Service Radius
                      <span className="text-muted-foreground font-normal text-xs">(optional)</span>
                    </Label>
                    <div className="relative">
                      <Input
                        type="number"
                        step="0.5"
                        min="0.5"
                        max="500"
                        placeholder="e.g. 15"
                        className="pr-9"
                        {...form.register("serviceRadiusKm", { valueAsNumber: true })}
                        data-testid="input-service-radius"
                      />
                      <span className="absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">km</span>
                    </div>
                    <p className="text-xs text-muted-foreground">Only show pickups within this distance from you.</p>
                    {form.formState.errors.serviceRadiusKm && (
                      <p className="text-destructive text-xs">{form.formState.errors.serviceRadiusKm.message as string}</p>
                    )}
                  </div>

                  <div className="space-y-2">
                    <Label className="flex items-center gap-1.5">
                      <Weight className="w-3.5 h-3.5 text-muted-foreground" />
                      Max Weight
                      <span className="text-muted-foreground font-normal text-xs">(optional)</span>
                    </Label>
                    <div className="relative">
                      <Input
                        type="number"
                        step="0.5"
                        min="0.1"
                        max="5000"
                        placeholder="e.g. 50"
                        className="pr-9"
                        {...form.register("maxWeightKg", { valueAsNumber: true })}
                        data-testid="input-max-weight"
                      />
                      <span className="absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">kg</span>
                    </div>
                    <p className="text-xs text-muted-foreground">Hide orders heavier than this.</p>
                    {form.formState.errors.maxWeightKg && (
                      <p className="text-destructive text-xs">{form.formState.errors.maxWeightKg.message as string}</p>
                    )}
                  </div>
                </div>

              {/* Availability toggle */}
              <div className="flex items-center justify-between p-3 rounded-xl border border-border bg-muted/20">
                <div className="flex items-center gap-2">
                  <Power className="w-3.5 h-3.5 text-muted-foreground" />
                  <div>
                    <p className="text-sm font-medium">Available for jobs</p>
                    <p className="text-xs text-muted-foreground">Toggle whether you appear available to take deliveries.</p>
                  </div>
                </div>
                <Switch
                  checked={form.watch("isAvailable") ?? false}
                  onCheckedChange={(v) => form.setValue("isAvailable", v)}
                  data-testid="switch-profile-available"
                />
              </div>
              </>
            )}

            {/* Allow role switching toggle — visible to all non-admin users */}
            {!isAdmin && (
              <div className="flex items-center justify-between p-3 rounded-xl border border-border bg-muted/20">
                <div className="flex items-center gap-2">
                  <ArrowLeftRight className="w-3.5 h-3.5 text-muted-foreground" />
                  <div>
                    <p className="text-sm font-medium">Allow mode switching</p>
                    <p className="text-xs text-muted-foreground">Show the Customer / Driver toggle on your dashboard.</p>
                  </div>
                </div>
                <Switch
                  checked={form.watch("allowRoleSwitching") ?? true}
                  onCheckedChange={(v) => form.setValue("allowRoleSwitching", v)}
                  data-testid="switch-allow-role-switching"
                />
              </div>
            )}

            <div className="flex gap-2 pt-2">
              <Button
                type="button"
                variant="outline"
                className="flex-1"
                onClick={() => onOpenChange(false)}
                data-testid="button-cancel-profile"
              >
                Cancel
              </Button>
              <Button
                type="submit"
                className="flex-1"
                disabled={isPending}
                data-testid="button-save-profile"
              >
                {isPending ? <Loader2 className="w-4 h-4 animate-spin mr-2" /> : null}
                Save Profile
              </Button>
            </div>

            {/* Change account type — not shown to admins */}
            {!isAdmin && (
              <>
                <Separator />
                <div className="flex items-center justify-between p-3 rounded-xl border border-border bg-muted/20">
                  <div className="flex items-center gap-2">
                    <RefreshCw className="w-3.5 h-3.5 text-muted-foreground" />
                    <div>
                      <p className="text-sm font-medium">Change account type</p>
                      <p className="text-xs text-muted-foreground">
                        Switch between Customer and Driver accounts.
                      </p>
                    </div>
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setShowRoleDialog(true)}
                    disabled={isSwitching}
                    data-testid="button-switch-role"
                  >
                    {isSwitching ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : `Switch to ${targetRole}`}
                  </Button>
                </div>
              </>
            )}
          </form>
        </SheetContent>
      </Sheet>

      <AlertDialog open={showRoleDialog} onOpenChange={setShowRoleDialog}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Switch to {targetRole} account?</AlertDialogTitle>
            <AlertDialogDescription asChild>
              <div className="space-y-2 text-sm text-muted-foreground">
                <p>
                  Your account type will change from <strong>{roleLabel}</strong> to <strong className="capitalize">{targetRole}</strong>.
                </p>
                {targetRole === "driver" ? (
                  <p>As a driver you'll be able to claim and complete deliveries. You can set your availability, pickup radius, and weight limits in your profile.</p>
                ) : (
                  <p>As a customer you'll be able to create delivery requests and track your orders in real time.</p>
                )}
                <p>
                  Any active or pending deliveries you're currently involved in will <strong>not</strong> be affected — admins can still see and manage everything.
                </p>
              </div>
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel data-testid="button-cancel-role-switch">Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={handleConfirmRoleSwitch}
              disabled={isSwitching}
              data-testid="button-confirm-role-switch"
            >
              {isSwitching ? <Loader2 className="w-4 h-4 animate-spin mr-2" /> : null}
              Yes, switch to {targetRole}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
