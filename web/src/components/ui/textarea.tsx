import * as React from "react";
import { fieldStyles } from "@/components/ui/input";
import { cn } from "@/lib/utils";

export const Textarea = React.forwardRef<
  HTMLTextAreaElement,
  React.ComponentPropsWithoutRef<"textarea"> & { variant?: "default" | "editor" }
>(({ className, variant = "default", ...props }, ref) => (
  <textarea
    data-slot="textarea"
    ref={ref}
    className={cn(
      "w-full",
      variant === "editor"
        ? "text-base resize-none overflow-x-hidden overflow-y-auto bg-transparent outline-none placeholder:opacity-70 whitespace-pre-wrap wrap-break-word"
        : cn(fieldStyles, "flex field-sizing-content min-h-20 px-3 py-2"),
      className,
    )}
    {...props}
  />
));
Textarea.displayName = "Textarea";
