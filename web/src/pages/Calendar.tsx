import dayjs from "dayjs";
import { CalendarDaysIcon, ChevronLeftIcon, ChevronRightIcon, LoaderCircleIcon, PenLineIcon } from "lucide-react";
import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useTodayDate, useWeekdayLabels } from "@/components/ActivityCalendar/hooks";
import { useCalendarMatrix } from "@/components/ActivityCalendar/useCalendar";
import MemoEditor from "@/components/MemoEditor";
import MemoView from "@/components/MemoView/MemoView";
import MobileHeader from "@/components/MobileHeader";
import { Button } from "@/components/ui/button";
import { useInstance } from "@/contexts/InstanceContext";
import { useCalendarMemos, useDayMemos } from "@/hooks/useCalendarMemos";
import useCurrentUser from "@/hooks/useCurrentUser";
import i18n from "@/i18n";
import { cn } from "@/lib/utils";
import { Routes } from "@/router";
import type { DiaryEntry } from "@/types/proto/api/v1/diary_service_pb";
import { getAttachmentThumbnailUrl } from "@/utils/attachment";
import { useTranslate } from "@/utils/i18n";

const DATE = "YYYY-MM-DD";
const emptyCounts: Record<string, number> = {};

function DaySnapshot({ memos }: { memos: DiaryEntry[] }) {
  const visible = memos.filter((m) => !m.hidden);
  const photo = visible.flatMap((m) => m.media).find((a) => /^image\/(jpeg|png)$/.test(a.type));
  if (photo) return <img loading="lazy" src={getAttachmentThumbnailUrl(photo)} alt="" className="h-9 w-full rounded-md object-cover" />;
  return <span className="line-clamp-2 break-all text-xs leading-4 text-muted-foreground">{visible[0]?.excerpt}</span>;
}

export default function Calendar() {
  const user = useCurrentUser();
  const t = useTranslate();
  const { generalSetting, memoRelatedSetting } = useInstance();
  const [params, setParams] = useSearchParams();
  const today = useTodayDate();
  const input = params.get("date") ?? today;
  const selected = /^\d{4}-\d{2}-\d{2}$/.test(input) && dayjs(input).format(DATE) === input ? input : today;
  const day = dayjs(selected);
  const month = day.format("YYYY-MM");
  const [editing, setEditing] = useState(false);
  const { data, isLoading, isError, refetch } = useCalendarMemos(month, user?.name, memoRelatedSetting.displayWithUpdateTime);
  const { weeks, weekDays } = useCalendarMatrix({
    month,
    data: data?.counts ?? emptyCounts,
    weekDays: useWeekdayLabels(),
    weekStartDayOffset: generalSetting.weekStartDayOffset,
    today,
    selectedDate: selected,
  });
  const {
    data: memos = [],
    isLoading: dayLoading,
    isError: dayError,
    refetch: retryDay,
  } = useDayMemos(selected, user?.name, memoRelatedSetting.displayWithUpdateTime);
  const go = (date: string) => {
    if (!dayjs(date).isValid()) return;
    setEditing(false);
    setParams({ date }, { replace: true, preventScrollReset: true });
  };
  const locale = i18n.resolvedLanguage || i18n.language;
  const monthLabel = day.toDate().toLocaleDateString(locale, { year: "numeric", month: "long" });
  const dayLabel = day.toDate().toLocaleDateString(locale, { month: "long", day: "numeric", weekday: "short" });
  const now = dayjs();
  const initialDate = day.hour(now.hour()).minute(now.minute()).second(now.second()).toDate();
  return (
    <section className="w-full max-w-7xl min-w-0 pb-12 sm:pt-5">
      <MobileHeader>
        <span className="text-sm font-medium">{t("common.calendar")}</span>
      </MobileHeader>
      <div className="mx-auto grid w-full min-w-0 gap-5 px-3 sm:px-6 lg:grid-cols-[minmax(0,1.15fr)_minmax(0,1fr)] lg:items-start lg:gap-8">
        <div className="min-w-0 lg:sticky lg:top-5">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <label className="group relative flex cursor-pointer items-center gap-2 rounded-lg py-1 focus-within:ring-2 focus-within:ring-ring">
              <CalendarDaysIcon className="size-5 text-primary" />
              <span className="text-lg font-semibold tracking-tight sm:text-xl">{monthLabel}</span>
              <input
                type="month"
                aria-label={t("calendarView.month")}
                value={month}
                className="absolute inset-0 h-full w-full cursor-pointer opacity-0"
                onClick={(event) => event.currentTarget.showPicker?.()}
                onChange={(e) => {
                  if (e.target.value) go(`${e.target.value}-01`);
                }}
              />
            </label>
            <div className="flex items-center gap-1">
              <Button
                variant="ghost"
                size="icon"
                aria-label={t("calendarView.prev")}
                onClick={() => go(day.subtract(1, "month").format(DATE))}
              >
                <ChevronLeftIcon className="size-4" />
              </Button>
              <Button variant="outline" size="sm" onClick={() => go(today)}>
                {t("common.today")}
              </Button>
              <Button variant="ghost" size="icon" aria-label={t("calendarView.next")} onClick={() => go(day.add(1, "month").format(DATE))}>
                <ChevronRightIcon className="size-4" />
              </Button>
            </div>
          </div>
          <div className="rounded-2xl border border-border bg-card p-2 shadow-sm sm:p-3">
            <div className="grid grid-cols-7 gap-1 sm:gap-1.5">
              {weekDays.map((weekday) => (
                <div key={weekday} className="py-1.5 text-center text-xs font-medium text-muted-foreground">
                  {weekday}
                </div>
              ))}
              {weeks
                .flatMap((week) => week.days)
                .map((cell) => (
                  <button
                    key={cell.date}
                    type="button"
                    data-date={cell.date}
                    aria-label={`${cell.date} · ${t("calendarView.entries", { count: cell.count })}`}
                    aria-pressed={cell.isSelected}
                    aria-current={cell.isToday ? "date" : undefined}
                    onClick={() => go(cell.date)}
                    className={cn(
                      "flex min-w-0 flex-col items-center gap-1 rounded-lg border border-transparent px-0.5 py-1.5 transition-colors hover:bg-muted sm:min-h-20 sm:items-stretch sm:px-1.5",
                      !cell.isCurrentMonth && "text-muted-foreground/50",
                      cell.count > 0 && "bg-primary/5",
                      cell.isSelected && "border-primary/60 bg-primary/10 hover:bg-primary/10",
                    )}
                  >
                    <span className="flex items-center justify-between gap-0.5">
                      <span
                        className={cn(
                          "grid size-6 place-items-center rounded-full text-sm tabular-nums",
                          cell.isToday && "bg-primary font-semibold text-primary-foreground",
                          cell.isSelected && !cell.isToday && "font-bold text-primary",
                        )}
                      >
                        {cell.label}
                      </span>
                      {cell.count > 0 && <span className="hidden text-xs font-medium text-primary sm:inline">{cell.count}</span>}
                    </span>
                    <span className={cn("size-1.5 rounded-full sm:hidden", cell.count > 0 && "bg-primary")} />
                    {cell.count > 0 && (
                      <span className="hidden w-full text-left sm:block">
                        <DaySnapshot memos={data?.days[cell.date] ?? []} />
                      </span>
                    )}
                  </button>
                ))}
            </div>
            <div role="status" className="mt-2 flex min-h-6 items-center justify-between gap-2 px-1 text-xs text-muted-foreground">
              {isLoading ? (
                <LoaderCircleIcon className="size-4 animate-spin" />
              ) : isError ? (
                <Button variant="ghost" size="sm" onClick={() => refetch()}>
                  {t("calendarView.retry")}
                </Button>
              ) : (
                <span>{t("calendarView.summary", { days: Object.keys(data?.days ?? {}).length, total: data?.total ?? 0 })}</span>
              )}
              <span>{t(memoRelatedSetting.displayWithUpdateTime ? "calendarView.updated" : "calendarView.created")}</span>
            </div>
          </div>
        </div>
        <div className="flex min-w-0 flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex flex-wrap items-baseline gap-2">
              <h2 className="font-semibold">{dayLabel}</h2>
              {data && (
                <span className="text-xs text-muted-foreground">
                  {t("calendarView.entries", { count: data.counts[selected] ?? memos.length })}
                </span>
              )}
            </div>
            {!editing && (
              <Button size="sm" onClick={() => setEditing(true)}>
                <PenLineIcon className="size-4" />
                {t("calendarView.write")}
              </Button>
            )}
          </div>
          {editing && (
            <MemoEditor
              key={selected}
              initialDate={initialDate}
              cacheKey={`calendar-${selected}`}
              autoFocus
              onCancel={() => setEditing(false)}
              onConfirm={() => setEditing(false)}
            />
          )}
          {dayLoading && <LoaderCircleIcon className="mx-auto size-5 animate-spin" />}
          {dayError && (
            <Button variant="ghost" onClick={() => retryDay()}>
              {t("calendarView.retry")}
            </Button>
          )}
          {!dayLoading && !dayError && memos.length === 0 && !editing && (
            <div className="rounded-xl border border-dashed px-3 py-9 text-center text-sm text-muted-foreground">
              {t("calendarView.empty")}
            </div>
          )}
          {memos.map((memo) => (
            <MemoView key={memo.name} memo={memo} parentPage={`${Routes.CALENDAR}?date=${selected}`} showVisibility compact />
          ))}
        </div>
      </div>
    </section>
  );
}
