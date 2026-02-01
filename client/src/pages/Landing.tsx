import { useAuth } from "@/hooks/use-auth";
import { Button } from "@/components/ui/button";
import { Redirect } from "wouter";
import { Truck, MapPin, Shield, Clock } from "lucide-react";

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
          <div className="flex items-center gap-4">
            <Button variant="ghost" className="hidden sm:inline-flex" onClick={() => window.location.href = "/api/login"}>
              For Drivers
            </Button>
            <Button onClick={() => window.location.href = "/api/login"}>
              Sign In
            </Button>
          </div>
        </div>
      </nav>

      {/* Hero Section */}
      <section className="pt-32 pb-20 lg:pt-48 lg:pb-32 px-4 relative overflow-hidden">
        {/* Abstract Background Shapes */}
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
              Connect with local drivers instantly. Whether you need to send a package across town or pick up an item, we've got you covered.
            </p>
            <div className="flex flex-col sm:flex-row gap-4 pt-4">
              <Button size="lg" className="text-lg px-8 py-6 h-auto shadow-lg shadow-primary/20" onClick={() => window.location.href = "/api/login"}>
                Start Delivery
              </Button>
              <Button size="lg" variant="outline" className="text-lg px-8 py-6 h-auto">
                Become a Driver
              </Button>
            </div>
            <div className="flex items-center gap-6 text-sm text-muted-foreground pt-4">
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
              {/* Unsplash image for logistics/map concept */}
              {/* logistics map conceptual image */}
              <img 
                src="https://images.unsplash.com/photo-1580674285054-bed31e145f59?auto=format&fit=crop&q=80&w=800&h=800" 
                alt="Delivery Map" 
                className="rounded-xl object-cover w-full h-full"
              />
              
              {/* Floating UI Card Mockup */}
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
                desc: "Watch your delivery move in real-time from pickup to dropoff."
              },
              {
                icon: <Shield className="w-6 h-6" />,
                title: "Secure Handling",
                desc: "All drivers are vetted and deliveries are insured for peace of mind."
              },
              {
                icon: <Clock className="w-6 h-6" />,
                title: "Instant Matching",
                desc: "Our algorithm matches you with the nearest available driver in seconds."
              }
            ].map((feature, i) => (
              <div key={i} className="bg-background p-8 rounded-2xl border border-border/50 hover:border-primary/50 transition-colors shadow-sm">
                <div className="h-12 w-12 bg-primary/10 rounded-xl flex items-center justify-center text-primary mb-6">
                  {feature.icon}
                </div>
                <h3 className="text-xl font-bold mb-3">{feature.title}</h3>
                <p className="text-muted-foreground leading-relaxed">
                  {feature.desc}
                </p>
              </div>
            ))}
          </div>
        </div>
      </section>
    </div>
  );
}
