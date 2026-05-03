import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { MapPicker } from "./MapPicker";
import { useCreateDelivery } from "@/hooks/use-deliveries";
import { useForm, Controller } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Plus, Loader2, LocateFixed } from "lucide-react";
import { useState } from "react";
import { useToast } from "@/hooks/use-toast";

const formSchema = z.object({
  description: z.string().min(3, "Description must be at least 3 characters"),
  priceDollars: z.number().min(1, "Price must be at least $1").max(10000, "Price cannot exceed $10,000"),
  pickupAddress: z.string().min(3, "Pickup address is required"),
  dropoffAddress: z.string().min(3, "Dropoff address is required"),
  pickupCoordinates: z.tuple([z.number(), z.number()]),
  dropoffCoordinates: z.tuple([z.number(), z.number()]),
});

type FormValues = z.infer<typeof formSchema>;

export function CreateDeliveryDialog() {
  const [open, setOpen] = useState(false);
  const [locatingPickup, setLocatingPickup] = useState(false);
  const [locatingDropoff, setLocatingDropoff] = useState(false);
  const { mutate, isPending } = useCreateDelivery();
  const { toast } = useToast();

  const form = useForm<FormValues>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      description: "",
      priceDollars: 25,
      pickupAddress: "",
      dropoffAddress: "",
      pickupCoordinates: [40.7128, -74.0060],
      dropoffCoordinates: [40.7228, -74.0160],
    }
  });

  const useMyLocation = (field: "pickupCoordinates" | "dropoffCoordinates") => {
    if (!navigator.geolocation) {
      toast({ title: "Not supported", description: "Geolocation is not available in your browser.", variant: "destructive" });
      return;
    }
    const setLoading = field === "pickupCoordinates" ? setLocatingPickup : setLocatingDropoff;
    setLoading(true);
    navigator.geolocation.getCurrentPosition(
      (pos) => {
        form.setValue(field, [pos.coords.latitude, pos.coords.longitude], { shouldValidate: true });
        setLoading(false);
        toast({ title: "Location found", description: "Map pin updated to your current location." });
      },
      (err) => {
        setLoading(false);
        toast({ title: "Location error", description: err.message, variant: "destructive" });
      },
      { enableHighAccuracy: true, timeout: 10000 }
    );
  };

  const onSubmit = (values: FormValues) => {
    mutate({
      description: values.description,
      price: Math.round(values.priceDollars * 100),
      pickupAddress: values.pickupAddress,
      pickupLat: values.pickupCoordinates[0],
      pickupLng: values.pickupCoordinates[1],
      dropoffAddress: values.dropoffAddress,
      dropoffLat: values.dropoffCoordinates[0],
      dropoffLng: values.dropoffCoordinates[1],
      status: 'pending',
    }, {
      onSuccess: () => {
        setOpen(false);
        form.reset();
        toast({ title: "Request Created", description: "Your delivery request has been posted." });
      },
      onError: () => {
        toast({ title: "Error", description: "Failed to create delivery request.", variant: "destructive" });
      }
    });
  };

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button className="shadow-lg shadow-primary/20" data-testid="button-new-delivery">
          <Plus className="w-4 h-4 mr-2" /> New Delivery
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-2xl max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle className="text-2xl">Create Delivery Request</DialogTitle>
        </DialogHeader>

        <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-6 pt-4">
          <div className="grid md:grid-cols-2 gap-6">
            <div className="space-y-4">
              <div className="space-y-2">
                <Label>Description</Label>
                <Input
                  {...form.register("description")}
                  placeholder="What needs to be delivered?"
                  data-testid="input-description"
                />
                {form.formState.errors.description && (
                  <p className="text-red-500 text-xs">{form.formState.errors.description.message}</p>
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
                  <p className="text-red-500 text-xs">{form.formState.errors.priceDollars.message}</p>
                )}
              </div>

              <div className="space-y-2">
                <Label>Pickup Address</Label>
                <Input
                  {...form.register("pickupAddress")}
                  placeholder="e.g. 123 Main St"
                  data-testid="input-pickup-address"
                />
                {form.formState.errors.pickupAddress && (
                  <p className="text-red-500 text-xs">{form.formState.errors.pickupAddress.message}</p>
                )}
              </div>

              <div className="space-y-2">
                <Label>Dropoff Address</Label>
                <Input
                  {...form.register("dropoffAddress")}
                  placeholder="e.g. 456 Elm Ave"
                  data-testid="input-dropoff-address"
                />
                {form.formState.errors.dropoffAddress && (
                  <p className="text-red-500 text-xs">{form.formState.errors.dropoffAddress.message}</p>
                )}
              </div>
            </div>

            <div className="space-y-4">
              <div className="space-y-1">
                <div className="flex items-center justify-between">
                  <span className="text-sm font-medium">Pickup Location</span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="h-7 text-xs gap-1 text-primary"
                    onClick={() => useMyLocation("pickupCoordinates")}
                    disabled={locatingPickup}
                    data-testid="button-use-location-pickup"
                  >
                    {locatingPickup ? <Loader2 className="w-3 h-3 animate-spin" /> : <LocateFixed className="w-3 h-3" />}
                    Use My Location
                  </Button>
                </div>
                <Controller
                  control={form.control}
                  name="pickupCoordinates"
                  render={({ field }) => (
                    <MapPicker label="" value={field.value} onChange={field.onChange} />
                  )}
                />
              </div>

              <div className="space-y-1">
                <div className="flex items-center justify-between">
                  <span className="text-sm font-medium">Dropoff Location</span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="h-7 text-xs gap-1 text-primary"
                    onClick={() => useMyLocation("dropoffCoordinates")}
                    disabled={locatingDropoff}
                    data-testid="button-use-location-dropoff"
                  >
                    {locatingDropoff ? <Loader2 className="w-3 h-3 animate-spin" /> : <LocateFixed className="w-3 h-3" />}
                    Use My Location
                  </Button>
                </div>
                <Controller
                  control={form.control}
                  name="dropoffCoordinates"
                  render={({ field }) => (
                    <MapPicker label="" value={field.value} onChange={field.onChange} />
                  )}
                />
              </div>
            </div>
          </div>

          <div className="flex justify-end gap-2 pt-4 border-t">
            <Button type="button" variant="outline" onClick={() => setOpen(false)} data-testid="button-cancel">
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
