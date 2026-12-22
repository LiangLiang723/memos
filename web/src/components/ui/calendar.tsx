import dayjs from "dayjs";
import { ChevronDownIcon, ChevronLeftIcon, ChevronRightIcon } from "lucide-react";
import { type KeyboardEvent, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useTodayDate, useWeekdayLabels } from "@/components/ActivityCalendar/hooks";
import { useCalendarMatrix } from "@/components/ActivityCalendar/useCalendar";
import { Action, Button } from "@/components/ui/button";
import { useInstance } from "@/contexts/InstanceContext";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/utils/i18n";

const DATE = "YYYY-MM-DD";
const MONTH = "YYYY-MM";
const empty: Record<string, number> = {};
type Panel = "days" | "months" | "years";
type Props = {
  value: string;
  onChange: (date: string) => void;
  mode?: "date" | "month";
  min?: string;
  max?: string;
  autoFocus?: boolean;
};

export function Calendar({ value, onChange, mode = "date", min = "1000-01-01", max = "9999-12-31", autoFocus }: Props) {
  const t = useTranslate();
  const { i18n } = useTranslation();
  const { generalSetting } = useInstance();
  const firstDay = generalSetting.weekStartDayOffset;
  const today = useTodayDate();
  const initial = mode === "month" ? "months" : "days";
  const [panel, setPanel] = useState<Panel>(initial);
  const clamp = (date: string) => (date > max ? max : date < min ? min : date);
  const [cursor, setCursor] = useState(() => clamp(value ? (mode === "month" ? value + "-01" : value) : today));
  const date = dayjs(cursor);
  const month = date.format(MONTH);
  const firstYear = Math.floor(date.year() / 12) * 12;
  const grid = useRef<HTMLDivElement>(null);
  const focus = useRef(!!autoFocus);
  const { weekDays, weeks } = useCalendarMatrix({
    month,
    data: empty,
    weekDays: useWeekdayLabels(),
    weekStartDayOffset: firstDay,
    today,
    selectedDate: value,
    fixedWeeks: true,
  });
  const move = (next: string, view: Panel = panel) => {
    const target = clamp(next);
    if (target === cursor && view === panel) return;
    focus.current = true;
    setCursor(target);
    setPanel(view);
  };
  useLayoutEffect(() => {
    if (focus.current) {
      focus.current = false;
      grid.current?.querySelector<HTMLButtonElement>('button[tabindex="0"]')?.focus({ preventScroll: true });
    }
  }, [cursor, panel]);
  const unit = panel === "days" ? "month" : "year";
  const step = panel === "years" ? 12 : 1;
  const previous = date.subtract(step, unit);
  const next = date.add(step, unit);
  const within = (other: dayjs.Dayjs) =>
    panel === "years"
      ? Math.floor(other.year() / 12) * 12 <= Number(max.slice(0, 4)) && Math.floor(other.year() / 12) * 12 + 11 >= Number(min.slice(0, 4))
      : other.endOf(unit).valueOf() >= dayjs(min).valueOf() && other.startOf(unit).valueOf() <= dayjs(max).valueOf();
  const change = (other: dayjs.Dayjs) => {
    if (within(other)) move(other.year() < 1000 ? min : other.year() > 9999 ? max : other.format(DATE));
  };
  const block = panel === "days" ? 7 : 3;
  const keyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const dayOffset = (date.day() - firstDay + 7) % 7;
    const offset = panel === "days" ? dayOffset : panel === "months" ? date.month() % 3 : date.year() % 3;
    const jumps: Record<string, number> = {
      ArrowLeft: -1,
      ArrowRight: 1,
      ArrowUp: -block,
      ArrowDown: block,
      Home: -offset,
      End: block - 1 - offset,
    };
    if (e.key in jumps) {
      e.preventDefault();
      const target = date.add(jumps[e.key], panel === "days" ? "day" : panel === "months" ? "month" : "year");
      if (target.year() >= 1000 && target.year() <= 9999) move(target.format(DATE));
    } else if (e.key === "PageUp" || e.key === "PageDown") {
      e.preventDefault();
      const sign = e.key === "PageDown" ? 1 : -1;
      change(e.shiftKey && panel === "days" ? date.add(sign, "year") : date.add(sign * step, unit));
    }
  };
  const title =
    panel === "years"
      ? firstYear + " – " + (firstYear + 11)
      : date
          .toDate()
          .toLocaleDateString(i18n.resolvedLanguage || i18n.language, { year: "numeric", month: panel === "days" ? "long" : undefined });
  const current = panel === "days" ? cursor : panel === "months" ? month : cursor.slice(0, 4);
  const cells =
    panel === "days"
      ? weeks
          .flatMap((w) => w.days)
          .map((d) => ({
            id: d.date,
            label: String(d.label),
            outside: !d.isCurrentMonth,
            disabled: d.date.length !== 10 || d.date < min || d.date > max,
          }))
      : Array.from({ length: 12 }, (_, i) => {
          const years = panel === "years";
          const id = years ? String(firstYear + i) : date.month(i).format(MONTH);
          const number = years ? firstYear + i : date.year();
          return {
            id,
            label: years
              ? id
              : date
                  .month(i)
                  .toDate()
                  .toLocaleDateString(i18n.resolvedLanguage || i18n.language, { month: "short" }),
            outside: false,
            disabled: number < 1000 || number > 9999 || id < min.slice(0, id.length) || id > max.slice(0, id.length),
          };
        });
  const choose = (id: string) => {
    if (panel === "years") move(date.year(Number(id)).format(DATE), "months");
    else if (panel === "months" && mode === "date") move(date.month(Number(id.slice(5)) - 1).format(DATE), "days");
    else onChange(id);
  };
  return (
    <div data-slot="calendar" className="w-[min(20rem,calc(100vw-2.5rem))] space-y-2 p-2">
      <div className="flex items-center justify-between">
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          disabled={!within(previous)}
          aria-label={t(panel === "days" ? "calendarView.prev" : "picker.prevYear")}
          onClick={() => change(previous)}
        >
          <ChevronLeftIcon />
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="font-semibold"
          onClick={() => move(cursor, panel === "years" ? initial : panel === "days" ? "months" : "years")}
        >
          <span aria-live="polite">{title}</span>
          <ChevronDownIcon className="size-3.5 text-muted-foreground" />
        </Button>
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          disabled={!within(next)}
          aria-label={t(panel === "days" ? "calendarView.next" : "picker.nextYear")}
          onClick={() => change(next)}
        >
          <ChevronRightIcon />
        </Button>
      </div>
      <div ref={grid} role="grid" aria-label={title} onKeyDown={keyDown} className="flex flex-col justify-start gap-0.5">
        {panel === "days" && (
          <div role="row" className="grid grid-cols-7">
            {weekDays.map((d) => (
              <span role="columnheader" key={d} className="py-1 text-center text-xs text-muted-foreground">
                {d}
              </span>
            ))}
          </div>
        )}
        {Array.from({ length: cells.length / block }, (_, row) => (
          <div role="row" key={row} className={cn("grid gap-0.5", panel === "days" ? "grid-cols-7" : "grid-cols-3")}>
            {cells.slice(row * block, (row + 1) * block).map(({ id, label, disabled, outside }) => {
              const selected = value.slice(0, id.length) === id;
              const now = today.slice(0, id.length) === id;
              return (
                <div key={id} role="gridcell" aria-selected={selected}>
                  <Action
                    aria-label={id}
                    data-value={id}
                    aria-current={now ? "date" : undefined}
                    disabled={disabled}
                    tabIndex={id === current ? 0 : -1}
                    onClick={() => choose(id)}
                    className={cn(
                      "grid w-full place-items-center rounded-lg text-sm tabular-nums hover:bg-muted focus-visible:ring-offset-0 disabled:opacity-30",
                      panel === "days" ? "h-10 [@media(max-height:700px)]:h-8" : "h-[4.25rem] [@media(max-height:700px)]:h-[3.5rem]",
                      outside && "text-muted-foreground/60",
                      now && !selected && "bg-primary/10 font-semibold text-primary",
                      selected && "bg-primary font-semibold text-primary-foreground hover:bg-primary/90",
                    )}
                  >
                    {label}
                  </Action>
                </div>
              );
            })}
          </div>
        ))}
      </div>
      <div className="flex items-center justify-between border-t pt-2">
        <span className="pl-1 text-xs text-muted-foreground tabular-nums">{value}</span>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={today > max || today < min}
          onClick={() => onChange(mode === "month" ? today.slice(0, 7) : today)}
        >
          {t("common.today")}
        </Button>
      </div>
    </div>
  );
}
