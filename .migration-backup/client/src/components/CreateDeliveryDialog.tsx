import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { MapPicker } from "./MapPicker";
import { AddressAutocomplete } from "./AddressAutocomplete";
import { useCreateDelivery } from "@/hooks/use-deliveries";
import { useForm, Controller } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Plus, Loader2, Weight, Zap, MessageSquare } from "lucide-react";
import { useState, useEffect } from "react";
import { Textarea } from "@/components/ui/textarea";
import { useToast } from "@/hooks/use-toast";
import { haversineKm } from "@/lib/geo";

const formSchema = z.object({
  description: z.string().min(3, "Description must be at least 3 characters"),
  priceDollars: z.number().min(1, "Price must be at least $1").max(10000, "Price cannot exceed $10,000"),
  weightKg: z.number().min(0.1).max(5000).optional(),
  notes: z.string().max(500, "Notes cannot exceed 500 characters").optional(),
  pickupAddress: z.string().min(3, "Pickup address is required"),
  dropoffAddress: z.string().min(3, "Dropoff address is required"),
  pickupCoordinates: z.tuple([z.number(), z.number()]),
  dropoffCoordinates: z.tuple([z.number(), z.number()]),
});

type FormValues = z.infer<typeof formSchema>;

// Price estimate: $3 base + $1.80/km, rounded to nearest dollar
function estimatePrice(pickupCoords: [number, number], dropoffCoords: [number, number]): number {
  const distKm = haversineKm(pickupCoords[0], pickupCoords[1], dropoffCoords[0], dropoffCoords[1]);
  return Math.max(5, Math.round(3 + distKm * 1.8));
}

interface CreateDeliveryDialogProps {
  initialPickup?: { address: string; coords: [number, number] } | null;
}

export function CreateDeliveryDialog({ initialPickup }: CreateDeliveryDialogProps = {}) {
  const [open, setOpen] = useState(false);
  const { mutate, isPending } = useCreateDelivery();
  const { toast } = useToast();

  const form = useForm<FormValues>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      description: "",
      priceDollars: 25,
      weightKg: undefined,
      notes: "",
      pickupAddress: "",
      dropoffAddress: "",
      pickupCoordinates: [40.7128, -74.006],
      dropoffCoordinates: [40.7228, -74.016],
    },
  });

  const pickupCoords = form.watch("pickupCoordinates");
  const dropoffCoords = form.watch("dropoffCoordinates");
  const pickupAddress = form.watch("pickupAddress");
  const dropoffAddress = form.watch("dropoffAddress");

  // Auto-estimate price when both addresses are set
  const hasRoute = pickupAddress.length > 2 && dropoffAddress.length > 2;
  const estimatedPrice = hasRoute ? estimatePrice(pickupCoords, dropoffCoords) : null;
  const distKm = hasRoute
    ? haversineKm(pickupCoords[0], pickupCoords[1], dropoffCoords[0], dropoffCoords[1]).toFixed(1)
    : null;

  const applyEstimate = () => {
    if (estimatedPrice != null) {
      form.setValue("priceDollars", estimatedPrice, { shouldValidate: true });
    }
  };

  useEffect(() => {
    if (open && initialPickup) {
      form.setValue("pickupAddress", initialPickup.address, { shouldValidate: true });
      form.setValue("pickupCoordinates", initialPickup.coords, { shouldValidate: true });
    }
  }, [open, initialPickup]);

  const onSubmit = (values: FormValues) => {
    mutate(
      {
        description: values.description,
        price: Math.round(values.priceDollars * 100),
        weightKg: values.weightKg ?? null,
        notes: values.notes || null,
        pickupAddress: values.pickupAddress,
        pickupLat: values.pickupCoordinates[0],
        pickupLng: values.pickupCoordinates[1],
        dropoffAddress: values.dropoffAddress,
        dropoffLat: values.dropoffCoordinates[0],
        dropoffLng: values.dropoffCoordinates[1],
        status: "pending",
      } as any,
      {
        onSuccess: () => {
          setOpen(false);
          form.reset();
          toast({ title: "Request Created", description: "Your delivery request has been posted." });
        },
        onError: () => {
          toast({ title: "Error", description: "Failed to create delivery request.", variant: "destructive" });
        },
      }
    );
  };

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next) form.reset();
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        <Button className="shadow-lg shadow-primary/20" data-testid="button-new-delivery">
          <Plus className="w-4 h-4 mr-2" /> New Delivery
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-3xl max-h-[92vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle className="text-2xl">Create Delivery Request</DialogTitle>
          {initialPickup && (
            <p className="text-sm text-muted-foreground flex items-center gap-1.5 mt-1">
              <span className="w-2 h-2 rounded-full bg-green-500 inline-block" />
              Pickup pre-filled from your current location
            </p>
          )}
        </DialogHeader>

        <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-6 pt-2">
          {/* Row 1: description + price */}
          <div className="grid sm:grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label>Description</Label>
              <Input
                {...form.register("description")}
                placeholder="What needs to be delivered?"
                data-testid="input-description"
              />
              {form.formState.errors.description && (
                <p className="text-destructive text-xs">{form.formState.errors.description.message}</p>
              )}
            </div>

            <div className="space-y-2">
              <Label>Offer Price</Label>
              <div className="relative">
                <span className="absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground font-medium">$</span>
                <Input
                  type="number"
                  step="0.01"
                  min="1"
                  className="pl-7"
                  {...form.register("priceDollars", { valueAsNumber: true })}
                  data-testid="input-price"
                />
              </div>
              {estimatedPrice != null && (
                <div className="flex items-center gap-2">
                  <span className="text-xs text-muted-foreground">
                    Estimate for {distKm} km:
                    <span className="font-semibold text-foreground ml-1">${estimatedPrice}</span>
                  </span>
                  <button
                    type="button"
                    onClick={applyEstimate}
                    className="flex items-center gap-1 text-xs text-primary font-medium hover:underline"
                    data-testid="button-apply-estimate"
                  >
                    <Zap className="w-3 h-3" /> Use estimate
                  </button>
                </div>
              )}
              {form.formState.errors.priceDollars && (
                <p className="text-destructive text-xs">{form.formState.errors.priceDollars.message}</p>
              )}
            </div>
          </div>

          {/* Weight + Notes row */}
          <div className="grid sm:grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label className="flex items-center gap-1.5">
                <Weight className="w-3.5 h-3.5 text-muted-foreground" />
                Package Weight
                <span className="text-muted-foreground font-normal text-xs ml-1">(optional)</span>
              </Label>
              <div className="relative">
                <Input
                  type="number"
                  step="0.1"
                  min="0.1"
                  max="5000"
                  placeholder="e.g. 2.5"
                  className="pr-10"
                  {...form.register("weightKg", { valueAsNumber: true })}
                  data-testid="input-weight"
                />
                <span className="absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">kg</span>
              </div>
              {form.formState.errors.weightKg && (
                <p className="text-destructive text-xs">{form.formState.errors.weightKg.message}</p>
              )}
            </div>

            <div className="space-y-2">
              <Label className="flex items-center gap-1.5">
                <MessageSquare className="w-3.5 h-3.5 text-muted-foreground" />
                Driver Instructions
                <span className="text-muted-foreground font-normal text-xs ml-1">(optional)</span>
              </Label>
              <Textarea
                placeholder="e.g. Ring doorbell, leave at reception..."
                className="resize-none h-[72px] text-sm"
                {...form.register("notes")}
                data-testid="input-notes"
              />
              {form.formState.errors.notes && (
                <p className="text-destructive text-xs">{form.formState.errors.notes.message}</p>
              )}
            </div>
          </div>

          {/* Pickup */}
          <div className="space-y-3 p-4 rounded-xl border border-border bg-muted/20">
            <p className="text-sm font-semibold flex items-center gap-2">
              <span className="w-2.5 h-2.5 rounded-full bg-green-500 inline-block" />
              Pickup Location
            </p>
            <Controller
              control={form.control}
              name="pickupAddress"
              render={({ field }) => (
                <AddressAutocomplete
                  label=""
                  placeholder="Search pickup address..."
                  value={field.value}
                  coordinates={form.watch("pickupCoordinates")}
                  onSelect={(address, coords) => {
                    form.setValue("pickupAddress", address, { shouldValidate: true });
                    form.setValue("pickupCoordinates", coords, { shouldValidate: true });
                  }}
                  testId="input-pickup-address"
                />
              )}
            />
            {form.formState.errors.pickupAddress && (
              <p className="text-destructive text-xs">{form.formState.errors.pickupAddress.message}</p>
            )}
            <Controller
              control={form.control}
              name="pickupCoordinates"
              render={({ field }) => (
                <MapPicker value={field.value} onChange={field.onChange} />
              )}
            />
          </div>

          {/* Dropoff */}
          <div className="space-y-3 p-4 rounded-xl border border-border bg-muted/20">
            <p className="text-sm font-semibold flex items-center gap-2">
              <span className="w-2.5 h-2.5 rounded-full bg-red-500 inline-block" />
              Dropoff Location
            </p>
            <Controller
              control={form.control}
              name="dropoffAddress"
              render={({ field }) => (
                <AddressAutocomplete
                  label=""
                  placeholder="Search dropoff address..."
                  value={field.value}
                  coordinates={form.watch("dropoffCoordinates")}
                  onSelect={(address, coords) => {
                    form.setValue("dropoffAddress", address, { shouldValidate: true });
                    form.setValue("dropoffCoordinates", coords, { shouldValidate: true });
                  }}
                  testId="input-dropoff-address"
                />
              )}
            />
            {form.formState.errors.dropoffAddress && (
              <p className="text-destructive text-xs">{form.formState.errors.dropoffAddress.message}</p>
            )}
            <Controller
              control={form.control}
              name="dropoffCoordinates"
              render={({ field }) => (
                <MapPicker value={field.value} onChange={field.onChange} />
              )}
            />
          </div>

          <div className="flex justify-end gap-2 pt-2 border-t">
            <Button type="button" variant="outline" onClick={() => handleOpenChange(false)} data-testid="button-cancel">
              Cancel
            </Button>
            <Button type="submit" disabled={isPending} data-testid="button-submit-delivery">
              {isPending ? <Loader2 className="w-4 h-4 animate-spin mr-2" /> : null}
              Post Request
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
