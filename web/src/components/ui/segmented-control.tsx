import * as RadioGroup from "@radix-ui/react-radio-group";
import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

type Props<T extends string> = {
  label: string;
  value: T | "";
  options: readonly { value: T; label: ReactNode }[];
  onChange: (value: T) => void;
  disabled?: boolean;
  className?: string;
  size?: "sm" | "default";
};

// A single keyboard stop, arrow navigation and an accessible label for every group.
export function SegmentedControl<T extends string>({ label, value, options, onChange, disabled, className, size = "default" }: Props<T>) {
  return (
    <RadioGroup.Root
      aria-label={label}
      data-slot="segmented-control"
      orientation="horizontal"
      value={value}
      disabled={disabled}
      onValueChange={(next) => onChange(next as T)}
      className={cn("inline-flex min-w-0 max-w-full items-stretch gap-0.5 rounded-lg border border-border/70 bg-muted p-1", className)}
    >
      {options.map((item) => (
        <RadioGroup.Item
          key={item.value}
          value={item.value}
          className={cn(
            "inline-flex min-w-0 flex-1 items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium text-muted-foreground transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 disabled:opacity-60 data-[state=checked]:bg-card data-[state=checked]:font-semibold data-[state=checked]:text-primary data-[state=checked]:shadow-sm data-[state=checked]:[&_svg]:text-primary [&_svg]:size-4",
            size === "sm" ? "min-h-8 px-2.5 text-xs sm:text-sm" : "min-h-9 px-1.5 text-xs sm:px-3 sm:text-sm",
          )}
        >
          {item.label}
        </RadioGroup.Item>
      ))}
    </RadioGroup.Root>
  );
}
