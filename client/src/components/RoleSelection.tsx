import { useUpdateProfile } from "@/hooks/use-profiles";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Car, Package, Loader2 } from "lucide-react";
import { useState } from "react";

export function RoleSelection() {
  const { mutate, isPending } = useUpdateProfile();
  const [selectedRole, setSelectedRole] = useState<"customer" | "driver" | null>(null);

  const handleConfirm = () => {
    if (selectedRole) {
      mutate({ role: selectedRole });
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center bg-muted/30 p-4">
      <div className="max-w-2xl w-full space-y-8">
        <div className="text-center space-y-2">
          <h1 className="text-3xl font-bold tracking-tight">How will you use SwiftShift?</h1>
          <p className="text-muted-foreground">Select your account type to continue setting up your profile.</p>
        </div>

        <div className="grid md:grid-cols-2 gap-6">
          <Card 
            className={`p-8 cursor-pointer transition-all hover:shadow-lg border-2 ${selectedRole === 'customer' ? 'border-primary bg-primary/5' : 'border-border hover:border-primary/50'}`}
            onClick={() => setSelectedRole("customer")}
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
            className={`p-8 cursor-pointer transition-all hover:shadow-lg border-2 ${selectedRole === 'driver' ? 'border-primary bg-primary/5' : 'border-border hover:border-primary/50'}`}
            onClick={() => setSelectedRole("driver")}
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

        <div className="flex justify-center pt-4">
          <Button 
            size="lg" 
            className="w-full md:w-auto min-w-[200px]" 
            disabled={!selectedRole || isPending}
            onClick={handleConfirm}
          >
            {isPending ? <Loader2 className="w-4 h-4 animate-spin mr-2" /> : null}
            Continue as {selectedRole ? (selectedRole.charAt(0).toUpperCase() + selectedRole.slice(1)) : '...'}
          </Button>
        </div>
      </div>
    </div>
  );
}
