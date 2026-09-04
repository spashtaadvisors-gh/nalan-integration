import { useState } from "react";
import { useAuth } from "@/hooks/use-auth";
import { Button } from "@/components/ui/button";
import { Redirect } from "wouter";
import { Truck, MapPin, Shield, Clock, Phone, X } from "lucide-react";
import { OtpLogin } from "@/components/OtpLogin";

export default function Landing() {
  const { user, isLoading } = useAuth();
  const [showLogin, setShowLogin] = useState(false);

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
            <Button
              size="sm"
              variant="outline"
              className="gap-2"
              onClick={() => setShowLogin(true)}
              data-testid="button-nav-signin"
            >
              <Phone className="w-3.5 h-3.5" />
              Sign in
            </Button>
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

            {showLogin ? (
              <div className="relative bg-card border border-border rounded-2xl p-6 shadow-sm max-w-sm">
                <button
                  type="button"
                  onClick={() => setShowLogin(false)}
                  className="absolute top-4 right-4 text-muted-foreground hover:text-foreground"
                  data-testid="button-close-login"
                >
                  <X className="w-4 h-4" />
                </button>
                <h2 className="font-semibold mb-4">Sign in to SwiftShift</h2>
                <OtpLogin onSuccess={() => setShowLogin(false)} />
              </div>
            ) : (
              <>
                <div className="grid sm:grid-cols-2 gap-4 pt-2">
                  <div className="flex flex-col gap-4 p-6 rounded-2xl border-2 border-border bg-background shadow-sm">
                    <p className="text-xs font-semibold uppercase tracking-widest text-muted-foreground">Need a hand?</p>
                    <p className="text-sm text-muted-foreground leading-relaxed">
                      Skip the trip. Get items from any local store delivered to your door by a neighbor.
                    </p>
                    <Button
                      size="lg"
                      className="mt-auto w-full"
                      onClick={() => setShowLogin(true)}
                      data-testid="cta-get-delivery"
                    >
                      Get a Delivery
                    </Button>
                  </div>

                  <div className="flex flex-col gap-4 p-6 rounded-2xl border-2 border-primary/40 bg-primary/5 shadow-sm">
                    <p className="text-xs font-semibold uppercase tracking-widest text-primary">On the road?</p>
                    <p className="text-sm text-muted-foreground leading-relaxed">
                      Driving by a store? Turn your errands into $$$. Earn on trips you already make.
                    </p>
                    <Button
                      size="lg"
                      variant="outline"
                      className="mt-auto w-full border-primary/40 hover:bg-primary/10"
                      onClick={() => setShowLogin(true)}
                      data-testid="cta-start-earning"
                    >
                      Start Earning
                    </Button>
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
              </>
            )}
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
            Sign in with your phone number — no passwords, no email required. Choose whether you want to send packages or drive and earn after you log in.
          </p>
          <div className="flex flex-col sm:flex-row gap-3 justify-center">
            <Button
              size="lg"
              className="gap-2 text-base px-8 py-6 h-auto"
              onClick={() => { setShowLogin(true); window.scrollTo({ top: 0, behavior: "smooth" }); }}
              data-testid="button-banner-signin"
            >
              <Phone className="w-5 h-5" />
              Sign in with Phone
            </Button>
          </div>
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
                title: "Phone Sign-In",
                desc: "Log in instantly with your phone number — no passwords or email required."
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

          <div className="mt-16 text-center">
            <Button
              size="lg"
              className="gap-2 text-base px-8 py-6 h-auto"
              onClick={() => { setShowLogin(true); window.scrollTo({ top: 0, behavior: "smooth" }); }}
              data-testid="button-features-signin"
            >
              <Phone className="w-5 h-5" />
              Sign in to get started
            </Button>
          </div>
        </div>
      </section>
    </div>
  );
}
