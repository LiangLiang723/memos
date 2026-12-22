import { Slot } from "@radix-ui/react-slot";
import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";

export function Card({ asChild, className, ...props }: ComponentProps<"div"> & { asChild?: boolean }) {
  const Root = asChild ? Slot : "div";
  return (
    <Root
      data-slot="card"
      className={cn("min-w-0 rounded-xl border border-border bg-card text-card-foreground shadow-xs", className)}
      {...props}
    />
  );
}
