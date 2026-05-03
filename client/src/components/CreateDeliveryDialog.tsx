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
import { Plus, Loader2, Weight } from "lucide-react";
import { useState, useEffect } from "react";
import { useToast } from "@/hooks/use-toast";

const formSchema = z.object({
  description: z.string().min(3, "Description must be at least 3 characters"),
  priceDollars: z.number().min(1, "Price must be at least $1").max(10000, "Price cannot exceed $10,000"),
  weightKg: z.number().min(0.1).max(5000).optional(),
  pickupAddress: z.string().min(3, "Pickup address is required"),
  dropoffAddress: z.string().min(3, "Dropoff address is required"),
  pickupCoordinates: z.tuple([z.number(), z.number()]),
  dropoffCoordinates: z.tuple([z.number(), z.number()]),
});

type FormValues = z.infer<typeof formSchema>;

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
      pickupAddress: "",
      dropoffAddress: "",
      pickupCoordinates: [40.7128, -74.006],
      dropoffCoordinates: [40.7228, -74.016],
    },
  });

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
              {form.formState.errors.priceDollars && (
                <p className="text-destructive text-xs">{form.formState.errors.priceDollars.message}</p>
              )}
            </div>
          </div>

          {/* Weight field */}
          <div className="space-y-2">
            <Label className="flex items-center gap-1.5">
              <Weight className="w-3.5 h-3.5 text-muted-foreground" />
              Package Weight
              <span className="text-muted-foreground font-normal text-xs ml-1">(optional — helps match available drivers)</span>
            </Label>
            <div className="relative w-48">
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
