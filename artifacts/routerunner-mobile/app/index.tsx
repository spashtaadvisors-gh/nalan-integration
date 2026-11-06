import React from 'react';
import { LoadingScreen } from '@/components/ui';
import { AuthScreen, ProfileIssueScreen, RegistrationScreen } from '@/components/AuthScreens';
import { CustomerDashboard } from '@/components/CustomerDashboard';
import { DriverDashboard } from '@/components/DriverDashboard';
import { useAuth } from '@/contexts/AuthContext';
import { GatewayError } from '@/services/gateway';

export default function HomeScreen() {
  const { token, profile, ready, profileLoading, profileError, registrationRequired } = useAuth();
  if (!ready) return <LoadingScreen />;
  if (!token) return <AuthScreen />;
  if (registrationRequired) return <RegistrationScreen />;
  if (profile) return profile.role === 'driver' ? <DriverDashboard /> : <CustomerDashboard />;
  if (profileLoading || !profileError) return <LoadingScreen label="Loading your profile…" />;
  if (profileError instanceof GatewayError && profileError.status === 404) return <RegistrationScreen />;
  return <ProfileIssueScreen />;
}
