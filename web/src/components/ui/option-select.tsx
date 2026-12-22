import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { cn } from "@/lib/utils";

type Props = {
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: readonly { value: string; label: string }[];
  className?: string;
  disabled?: boolean;
};

// Radix reserves an empty string for clearing. Prefix every key, including "all".
export function OptionSelect({ label, value, options, onChange, className, disabled }: Props) {
  return (
    <Select value={"v:" + value} onValueChange={(key) => onChange(key.slice(2))} disabled={disabled || !options.length}>
      <SelectTrigger aria-label={label} className={cn("min-w-0 max-w-full", className)}>
        <SelectValue placeholder={label}>{options.find((option) => option.value === value)?.label ?? (value || label)}</SelectValue>
      </SelectTrigger>
      <SelectContent collisionPadding={8} className="max-w-[min(24rem,90vw)]">
        {options.map((option) => (
          <SelectItem key={option.value} value={"v:" + option.value}>
            <span className="truncate">{option.label}</span>
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
