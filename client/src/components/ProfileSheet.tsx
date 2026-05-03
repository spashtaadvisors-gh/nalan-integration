import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetDescription,
} from "@/components/ui/sheet";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import { AddressAutocomplete } from "./AddressAutocomplete";
import { useProfile, useUpdateProfile } from "@/hooks/use-profiles";
import { useAuth } from "@/hooks/use-auth";
import { useToast } from "@/hooks/use-toast";
import { Loader2, User, Phone, MapPin, Shield } from "lucide-react";

const schema = z.object({
  displayName: z.string().min(1, "Name is required").max(80),
  phone: z.string().max(30).optional().or(z.literal("")),
  defaultAddress: z.string().optional().or(z.literal("")),
  defaultAddressLat: z.number().optional(),
  defaultAddressLng: z.number().optional(),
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
  const { toast } = useToast();

  const [defaultAddressCoords, setDefaultAddressCoords] = useState<[number, number] | null>(null);

  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      displayName: "",
      phone: "",
      defaultAddress: "",
    },
  });

  // Populate form from existing profile data whenever the sheet opens
  useEffect(() => {
    if (open && profile) {
      const nameFromProfile = profile.displayName ?? "";
      const nameFromAuth = [user?.firstName, user?.lastName].filter(Boolean).join(" ");
      form.reset({
        displayName: nameFromProfile || nameFromAuth,
        phone: profile.phone ?? "",
        defaultAddress: profile.defaultAddress ?? "",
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

  const roleLabel = profile?.role === "driver" ? "Driver" : profile?.role === "admin" ? "Admin" : "Customer";
  const roleColor = profile?.role === "driver"
    ? "bg-blue-100 text-blue-700"
    : profile?.role === "admin"
      ? "bg-red-100 text-red-700"
      : "bg-gray-100 text-gray-700";

  return (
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
            Update your display name, contact info, and default pickup address.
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
        </form>
      </SheetContent>
    </Sheet>
  );
}
