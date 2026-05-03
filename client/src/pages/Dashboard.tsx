import { useAuth } from "@/hooks/use-auth";
import { useProfile } from "@/hooks/use-profiles";
import { useClaimAdmin } from "@/hooks/use-admin";
import { Redirect } from "wouter";
import { RoleSelection } from "@/components/RoleSelection";
import { DriverDashboard } from "./DriverDashboard";
import { CustomerDashboard } from "./CustomerDashboard";
import { AdminDashboard } from "./AdminDashboard";
import { Loader2, ShieldCheck } from "lucide-react";
import { Button } from "@/components/ui/button";

export default function Dashboard() {
  const { user, isLoading: authLoading } = useAuth();
  const { data: profile, isLoading: profileLoading } = useProfile();
  const { mutate: claimAdmin, isPending: isClaiming } = useClaimAdmin();

  if (authLoading || profileLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-background">
        <Loader2 className="w-8 h-8 animate-spin text-primary" />
      </div>
    );
  }

  if (!user) return <Redirect to="/" />;

  if (!profile) return <RoleSelection />;

  if (profile.role === "admin") return <AdminDashboard />;
  if (profile.role === "driver") return <DriverDashboard />;
  return <CustomerDashboard />;
}
