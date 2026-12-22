import dayjs from "dayjs";
import { CalendarDaysIcon, ChevronDownIcon, ClockIcon } from "lucide-react";
import { type ReactNode, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/utils/i18n";

type DatePickerProps = {
  label: string;
  value: string;
  onChange: (value: string) => void;
  mode?: "date" | "month";
  min?: string;
  max?: string;
  disabled?: boolean;
  variant?: "field" | "compact" | "heading";
  children?: ReactNode;
  className?: string;
};
export function DatePicker({
  label,
  value,
  onChange,
  mode = "date",
  min,
  max,
  disabled,
  variant = "field",
  children,
  className,
}: DatePickerProps) {
  const [open, setOpen] = useState(false);
  const { i18n } = useTranslation();
  const text =
    mode === "month" && value
      ? dayjs(value)
          .toDate()
          .toLocaleDateString(i18n.resolvedLanguage || i18n.language, { year: "numeric", month: "long" })
      : value;
  return (
    <Popover open={open} onOpenChange={setOpen} modal>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant={variant === "field" ? "outline" : "ghost"}
          disabled={disabled}
          size={variant === "compact" ? "sm" : "default"}
          aria-label={label}
          aria-description={text || undefined}
          title={text || label}
          className={cn(
            "min-w-0 gap-2 tabular-nums",
            variant === "field" ? "w-full justify-start px-3 font-normal" : variant === "heading" ? "px-1 text-lg font-semibold" : "px-1.5",
            !value && "text-muted-foreground",
            className,
          )}
        >
          <CalendarDaysIcon aria-hidden className={cn("text-primary", variant === "heading" && "size-5")} />
          <span className="truncate">{children ?? (text || label)}</span>
          <ChevronDownIcon aria-hidden className={cn("size-3.5 text-muted-foreground", variant === "field" && "ml-auto")} />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        aria-label={label}
        collisionPadding={10}
        align={variant === "heading" ? "start" : "center"}
        onOpenAutoFocus={(e) => e.preventDefault()}
        className="max-h-[var(--radix-popover-content-available-height)] overflow-y-auto rounded-xl p-0"
      >
        <Calendar
          value={value}
          mode={mode}
          min={min}
          max={max}
          autoFocus
          onChange={(next) => {
            onChange(next);
            setOpen(false);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}

type TimePart = "hour" | "minute" | "second";
function TimeSegment({ part, value, onChange }: { part: TimePart; value: number; onChange: (n: number) => void }) {
  const t = useTranslate();
  const [draft, setDraft] = useState<string>();
  const max = part === "hour" ? 23 : 59;
  const apply = (next: number) => {
    setDraft(undefined);
    onChange(next);
  };
  return (
    <Input
      inputMode="numeric"
      maxLength={2}
      aria-label={t(`picker.${part}`)}
      value={draft ?? String(value).padStart(2, "0")}
      className="w-9 rounded-md border-0 bg-transparent px-0 text-center tabular-nums shadow-none"
      aria-invalid={draft !== undefined && Number(draft) > max}
      onFocus={(e) => e.currentTarget.select()}
      onChange={(e) => {
        const text = e.target.value;
        if (/^\d{0,2}$/.test(text)) {
          setDraft(text);
        }
      }}
      onBlur={() => {
        if (draft && Number(draft) <= max && Number(draft) !== value) apply(Number(draft));
        else setDraft(undefined);
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          e.currentTarget.blur();
        }
        if (e.key === "ArrowUp" || e.key === "ArrowDown") {
          e.preventDefault();
          const current = draft && Number(draft) <= max ? Number(draft) : value;
          apply((current + (e.key === "ArrowUp" ? 1 : max)) % (max + 1));
        }
      }}
    />
  );
}

export function DateTimePicker({ label, value, onChange }: { label: string; value: Date; onChange: (next: Date) => void }) {
  const t = useTranslate();
  const date = dayjs(value);
  const [invalid, setInvalid] = useState(false);
  const update = (day: string, time: string) => {
    const local = day + "T" + time;
    const next = dayjs(local);
    // Reject a non-existent wall time in a daylight-saving gap instead of shifting it.
    if (!next.isValid() || next.format("YYYY-MM-DDTHH:mm:ss") !== local) {
      setInvalid(true);
      return;
    }
    setInvalid(false);
    onChange(next.toDate());
  };
  return (
    <div role="group" aria-label={label} className="space-y-1">
      <div className="flex flex-wrap items-center gap-2">
        <DatePicker
          className="min-w-36 flex-1 px-2"
          value={date.format("YYYY-MM-DD")}
          label={label}
          onChange={(day) => update(day, date.format("HH:mm:ss"))}
        />
        <div className="flex h-9 items-center rounded-lg border bg-card px-1 text-sm text-muted-foreground shadow-xs focus-within:border-ring">
          <ClockIcon className="mx-1 size-4" />
          {(["hour", "minute", "second"] as const).map((part, i) => (
            <span className="inline-flex items-center" key={part}>
              {i > 0 && ":"}
              <TimeSegment
                value={date.get(part)}
                part={part}
                onChange={(n) => {
                  const units = [date.hour(), date.minute(), date.second()];
                  units[i] = n;
                  update(date.format("YYYY-MM-DD"), units.map((v) => String(v).padStart(2, "0")).join(":"));
                }}
              />
            </span>
          ))}
        </div>
      </div>
      {invalid && (
        <div role="alert" className="text-xs text-destructive">
          {t("picker.invalidTime")}
        </div>
      )}
    </div>
  );
}
