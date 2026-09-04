import { useAuth } from "@/hooks/use-auth";
import { useProfile } from "@/hooks/use-profiles";
import { Redirect } from "wouter";
import { OnboardingWizard } from "@/components/OnboardingWizard";
import { DriverDashboard } from "./DriverDashboard";
import { CustomerDashboard } from "./CustomerDashboard";
import { AdminDashboard } from "./AdminDashboard";
import { Loader2 } from "lucide-react";

export default function Dashboard() {
  const { user, isLoading: authLoading } = useAuth();
  const { data: profile, isLoading: profileLoading } = useProfile();

  if (authLoading || profileLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-background">
        <Loader2 className="w-8 h-8 animate-spin text-primary" />
      </div>
    );
  }

  if (!user) return <Redirect to="/" />;

  if (!profile || !profile.displayName) return <OnboardingWizard />;

  if (profile.role === "admin") return <AdminDashboard />;
  if (profile.role === "driver") return <DriverDashboard />;
  return <CustomerDashboard />;
}
