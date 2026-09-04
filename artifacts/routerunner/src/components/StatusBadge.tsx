import { cn } from "@/lib/utils";

interface StatusBadgeProps {
  status: string;
  className?: string;
}

export function StatusBadge({ status, className }: StatusBadgeProps) {
  const variants: Record<string, string> = {
    pending: "bg-yellow-100 text-yellow-800 border-yellow-200",
    assigned: "bg-blue-100 text-blue-800 border-blue-200",
    picked_up: "bg-purple-100 text-purple-800 border-purple-200",
    delivered: "bg-green-100 text-green-800 border-green-200",
  };

  const labels: Record<string, string> = {
    pending: "Pending",
    assigned: "Driver Assigned",
    picked_up: "Picked Up",
    delivered: "Delivered",
  };

  return (
    <span className={cn(
      "px-2.5 py-1 rounded-full text-xs font-semibold border uppercase tracking-wider",
      variants[status] || "bg-gray-100 text-gray-800",
      className
    )}>
      {labels[status] || status}
    </span>
  );
}
