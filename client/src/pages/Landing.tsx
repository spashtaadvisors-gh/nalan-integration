import { useAuth } from "@/hooks/use-auth";
import { Button } from "@/components/ui/button";
import { Redirect } from "wouter";
import { Truck, MapPin, Shield, Clock, ArrowRight } from "lucide-react";
import { SiGoogle } from "react-icons/si";

function GoogleSignInButton({ label = "Continue with Google", className = "" }: { label?: string; className?: string }) {
  return (
    <Button
      size="lg"
      variant="outline"
      className={`gap-3 bg-white hover:bg-gray-50 text-gray-800 border-gray-300 hover:border-gray-400 shadow-sm font-medium ${className}`}
      onClick={() => window.location.href = "/api/login"}
      data-testid="button-google-signin"
    >
      <SiGoogle className="w-4 h-4 text-[#4285F4]" />
      {label}
    </Button>
  );
}

export default function Landing() {
  const { user, isLoading } = useAuth();

  if (isLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-background">
        <div className="animate-pulse flex flex-col items-center gap-4">
          <div className="h-12 w-12 bg-primary/20 rounded-full" />
          <div className="h-4 w-32 bg-muted rounded" />
        </div>
      </div>
    );
  }

  if (user) {
    return <Redirect to="/dashboard" />;
  }

  return (
    <div className="min-h-screen bg-background text-foreground overflow-x-hidden">
      {/* Navigation */}
      <nav className="fixed w-full z-50 bg-background/80 backdrop-blur-md border-b border-border/40">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 h-16 flex items-center justify-between">
          <div className="flex items-center gap-2 font-display font-bold text-xl tracking-tight">
            <div className="bg-primary text-primary-foreground p-1.5 rounded-lg">
              <Truck className="w-5 h-5" />
            </div>
            SwiftShift
          </div>
          <div className="flex items-center gap-3">
            <GoogleSignInButton label="Sign in with Google" className="h-9 text-sm px-4" />
          </div>
        </div>
      </nav>

      {/* Hero Section */}
      <section className="pt-32 pb-20 lg:pt-48 lg:pb-32 px-4 relative overflow-hidden">
        <div className="absolute top-0 right-0 -z-10 w-[600px] h-[600px] bg-primary/5 rounded-full blur-3xl translate-x-1/3 -translate-y-1/4" />
        <div className="absolute bottom-0 left-0 -z-10 w-[600px] h-[600px] bg-accent/5 rounded-full blur-3xl -translate-x-1/3 translate-y-1/4" />

        <div className="max-w-7xl mx-auto grid lg:grid-cols-2 gap-12 items-center">
          <div className="space-y-8 animate-in slide-in-from-left duration-700">
            <h1 className="text-5xl lg:text-7xl font-bold tracking-tight leading-[1.1]">
              Delivery made <br />
              <span className="text-transparent bg-clip-text bg-gradient-to-r from-primary to-accent">
                simple & fast.
              </span>
            </h1>
            <p className="text-xl text-muted-foreground max-w-lg leading-relaxed">
              Connect with local drivers instantly. Whether you need to send a package across town or earn money on deliveries, SwiftShift has you covered.
            </p>

            {/* Two distinct CTAs */}
            <div className="grid sm:grid-cols-2 gap-4 pt-2">
              <div
                className="group relative flex flex-col gap-3 p-5 rounded-2xl border-2 border-border hover:border-primary/50 bg-background cursor-pointer transition-all hover:shadow-lg"
                onClick={() => window.location.href = "/api/login"}
                data-testid="cta-send-package"
              >
                <div className="flex items-center justify-between">
                  <div className="h-10 w-10 bg-blue-100 rounded-xl flex items-center justify-center text-blue-600">
                    <MapPin className="w-5 h-5" />
                  </div>
                  <ArrowRight className="w-4 h-4 text-muted-foreground group-hover:text-primary transition-colors" />
                </div>
                <div>
                  <h3 className="font-bold text-base">Send a Package</h3>
                  <p className="text-sm text-muted-foreground mt-0.5">Post a delivery, track in real-time</p>
                </div>
                <div className="flex items-center gap-2 mt-1">
                  <SiGoogle className="w-3.5 h-3.5 text-[#4285F4]" />
                  <span className="text-xs text-muted-foreground">Sign in with Google to start</span>
                </div>
              </div>

              <div
                className="group relative flex flex-col gap-3 p-5 rounded-2xl border-2 border-border hover:border-primary/50 bg-background cursor-pointer transition-all hover:shadow-lg"
                onClick={() => window.location.href = "/api/login"}
                data-testid="cta-become-driver"
              >
                <div className="flex items-center justify-between">
                  <div className="h-10 w-10 bg-purple-100 rounded-xl flex items-center justify-center text-purple-600">
                    <Truck className="w-5 h-5" />
                  </div>
                  <ArrowRight className="w-4 h-4 text-muted-foreground group-hover:text-primary transition-colors" />
                </div>
                <div>
                  <h3 className="font-bold text-base">Become a Driver</h3>
                  <p className="text-sm text-muted-foreground mt-0.5">Pick up jobs nearby and earn</p>
                </div>
                <div className="flex items-center gap-2 mt-1">
                  <SiGoogle className="w-3.5 h-3.5 text-[#4285F4]" />
                  <span className="text-xs text-muted-foreground">Sign in with Google to start</span>
                </div>
              </div>
            </div>

            <div className="flex items-center gap-6 text-sm text-muted-foreground">
              <div className="flex items-center gap-2">
                <Shield className="w-4 h-4 text-primary" /> Verified Drivers
              </div>
              <div className="flex items-center gap-2">
                <Clock className="w-4 h-4 text-primary" /> Real-time Tracking
              </div>
            </div>
          </div>

          <div className="relative animate-in slide-in-from-right duration-700 delay-200 hidden lg:block">
            <div className="relative rounded-2xl overflow-hidden shadow-2xl border border-border bg-card p-2 aspect-square max-w-md mx-auto rotate-3 hover:rotate-0 transition-transform duration-500">
              <img
                src="https://images.unsplash.com/photo-1580674285054-bed31e145f59?auto=format&fit=crop&q=80&w=800&h=800"
                alt="Delivery Map"
                className="rounded-xl object-cover w-full h-full"
              />
              <div className="absolute bottom-8 left-8 right-8 bg-background/90 backdrop-blur-lg p-4 rounded-xl border border-border shadow-xl">
                <div className="flex items-center gap-4">
                  <div className="h-10 w-10 bg-green-100 rounded-full flex items-center justify-center text-green-600">
                    <MapPin className="w-5 h-5" />
                  </div>
                  <div>
                    <div className="font-semibold">Package Delivered</div>
                    <div className="text-xs text-muted-foreground">Just now • 2.4 miles</div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* Sign-in call-out banner */}
      <section className="py-16 bg-primary/5 border-y border-primary/10">
        <div className="max-w-3xl mx-auto px-4 text-center space-y-6">
          <h2 className="text-2xl font-bold">Get started in seconds</h2>
          <p className="text-muted-foreground">
            Sign in with your Google account — no passwords, no hassle. Choose whether you want to send packages or drive and earn after you log in.
          </p>
          <div className="flex flex-col sm:flex-row gap-3 justify-center">
            <GoogleSignInButton label="Continue with Google" className="text-base px-8 py-6 h-auto" />
          </div>
          <p className="text-xs text-muted-foreground">
            GitHub and other providers are also supported on the sign-in page.
          </p>
        </div>
      </section>

      {/* Features Grid */}
      <section className="py-24 bg-secondary/30">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
          <div className="text-center max-w-3xl mx-auto mb-16">
            <h2 className="text-3xl font-bold mb-4">Everything you need</h2>
            <p className="text-muted-foreground text-lg">Powerful features for both customers and drivers to make logistics seamless.</p>
          </div>

          <div className="grid md:grid-cols-3 gap-8">
            {[
              {
                icon: <MapPin className="w-6 h-6" />,
                title: "Live Tracking",
                desc: "Watch your delivery move in real-time on the map from pickup to dropoff."
              },
              {
                icon: <Shield className="w-6 h-6" />,
                title: "Secure Sign-In",
                desc: "Log in instantly with Google or GitHub — no new account or password needed."
              },
              {
                icon: <Clock className="w-6 h-6" />,
                title: "Instant Matching",
                desc: "Our system connects you with the nearest available driver in seconds."
              }
            ].map((feature, i) => (
              <div key={i} className="bg-background p-8 rounded-2xl border border-border/50 hover:border-primary/50 transition-colors shadow-sm">
                <div className="h-12 w-12 bg-primary/10 rounded-xl flex items-center justify-center text-primary mb-6">
                  {feature.icon}
                </div>
                <h3 className="text-xl font-bold mb-3">{feature.title}</h3>
                <p className="text-muted-foreground leading-relaxed">{feature.desc}</p>
              </div>
            ))}
          </div>

          {/* Final CTA */}
          <div className="mt-16 text-center">
            <GoogleSignInButton label="Sign in with Google to get started" className="text-base px-8 py-6 h-auto" />
          </div>
        </div>
      </section>
    </div>
  );
}
