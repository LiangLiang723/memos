import { SearchIcon } from "lucide-react";
import * as React from "react";
import { cn } from "@/lib/utils";

export const fieldStyles =
  "min-w-0 rounded-lg border border-border bg-card text-card-foreground text-base md:text-sm shadow-xs outline-none transition-[color,background-color,border-color,box-shadow] placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50 focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/20 aria-invalid:border-destructive";

type InputProps = React.ComponentPropsWithoutRef<"input">;
export const Input = React.forwardRef<HTMLInputElement, InputProps>(({ className, ...props }, ref) => (
  <input
    ref={ref}
    data-slot="input"
    className={cn(fieldStyles, "flex h-9 w-full px-3 py-1.5 selection:bg-primary selection:text-primary-foreground", className)}
    {...props}
  />
));
Input.displayName = "Input";

export const SearchInput = React.forwardRef<HTMLInputElement, InputProps>(({ className, ...props }, ref) => (
  <div className={cn("relative min-w-0 w-full", className)} data-slot="search">
    <SearchIcon className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
    <Input ref={ref} className="pl-9 pr-3" type="search" aria-label={props.placeholder} {...props} />
  </div>
));
SearchInput.displayName = "SearchInput";

// A separate file input keeps upload capture and imperative file pickers out of the text-field styles.
export const FileInput = React.forwardRef<HTMLInputElement, Omit<InputProps, "type">>((props, ref) => (
  <input {...props} hidden data-slot="file-input" ref={ref} type="file" />
));
FileInput.displayName = "FileInput";
