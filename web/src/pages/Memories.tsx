import dayjs from "dayjs";
import {
  BarChart3Icon,
  CakeIcon,
  CalendarClockIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  ImagesIcon,
  ListChecksIcon,
  LoaderCircleIcon,
  NotebookPenIcon,
  SproutIcon,
  XIcon,
} from "lucide-react";
import { useMemo, useState } from "react";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { Album } from "@/components/Memories/Album";
import { BirthdayDialog, useBirthday } from "@/components/Memories/Birthday";
import { Manage } from "@/components/Memories/Manage";
import { MemoryFeed } from "@/components/Memories/MemoryFeed";
import {
  ageInMonths,
  filterPeriod,
  localDate,
  type Memory,
  type MemoryTab,
  memories,
  onThisDay,
  summarize,
  tabs,
  validDate,
} from "@/components/Memories/model";
import { YearSummary } from "@/components/Memories/YearSummary";
import MobileHeader from "@/components/MobileHeader";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { DatePicker } from "@/components/ui/date-picker";
import { OptionSelect } from "@/components/ui/option-select";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { useDiaryEntries } from "@/hooks/useCalendarMemos";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useViewScope } from "@/hooks/useViewScope";

import { ROUTES } from "@/router/routes";
import { useTranslate } from "@/utils/i18n";

const icons = { today: CalendarClockIcon, album: ImagesIcon, timeline: SproutIcon, year: BarChart3Icon };
const milestones = /^(里程碑|第一次|重要|紀念日|纪念日|milestone|first)(\/|$)/i;

function Today({ entries, birthday }: { entries: Memory[]; birthday: string }) {
  const t = useTranslate();
  const now = localDate(new Date());
  const [date, setDate] = useState(now);
  const items = onThisDay(entries, date);
  const day = dayjs(date);
  const count = new Set(items.map((item) => item.year)).size;
  return (
    <div className="grid items-start gap-5 lg:grid-cols-[16rem_minmax(0,1fr)]">
      <Card className="relative overflow-hidden bg-gradient-to-br from-primary/10 to-card p-5 lg:sticky lg:top-4">
        <div aria-hidden className="pointer-events-none absolute -top-8 -right-8 size-36 rounded-full border-[24px] border-primary/5" />
        <div className="flex items-center justify-between gap-2 lg:mb-1">
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={t("memory.prevDay")}
            onClick={() => setDate(day.subtract(1, "day").format("YYYY-MM-DD"))}
          >
            <ChevronLeftIcon />
          </Button>
          <DatePicker label={t("memory.chooseDate")} variant="compact" value={date} onChange={setDate}>
            {t("memory.chooseDate")}
          </DatePicker>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={t("memory.nextDay")}
            onClick={() => setDate(day.add(1, "day").format("YYYY-MM-DD"))}
          >
            <ChevronRightIcon />
          </Button>
        </div>
        <div className="my-4 flex items-baseline justify-center gap-2 text-4xl font-semibold tracking-tight tabular-nums lg:my-7 lg:text-5xl">
          {day.format("MM")}
          <span className="font-light text-primary/50">/</span>
          {day.format("DD")}
        </div>
        <p className="text-center text-sm text-muted-foreground">
          {t("memory.sameDay", { year: day.year(), years: count, count: items.length })}
        </p>
        <div className="mt-4 flex flex-wrap justify-center gap-2">
          {date !== now && (
            <Button variant="outline" size="sm" onClick={() => setDate(now)}>
              {t("common.today")}
            </Button>
          )}
          <Button size="sm" variant="outline" asChild>
            <Link to={`${ROUTES.CALENDAR}?date=${date}`}>
              <NotebookPenIcon />
              {t("memory.openDay")}
            </Link>
          </Button>
        </div>
      </Card>
      {items.length ? (
        <MemoryFeed entries={items} birthday={birthday} />
      ) : (
        <div className="flex min-h-56 flex-col items-center justify-center gap-3 rounded-2xl border border-dashed p-6 text-center">
          <CalendarClockIcon className="size-8 text-muted-foreground/60" />
          <p className="font-medium">{t("memory.noToday")}</p>
          <p className="max-w-sm text-sm leading-relaxed text-muted-foreground">{t("memory.pickOther")}</p>
          <OtherDay entries={entries} year={day.year()} onPick={setDate} />
        </div>
      )}
    </div>
  );
}

function OtherDay({ entries, year, onPick }: { entries: Memory[]; year: number; onPick: (date: string) => void }) {
  const t = useTranslate();
  const dates = new Set<string>();
  for (const item of entries) {
    const target = year + item.date.slice(4);
    if (Number(item.year) < year && validDate(target)) dates.add(target);
    if (dates.size === 3) break;
  }
  if (!dates.size) return null;
  return (
    <div className="flex flex-wrap justify-center gap-1">
      {Array.from(dates).map((item) => (
        <Button variant="secondary" key={item} size="xs" onClick={() => onPick(item)}>
          {t("memory.revisit", { date: item.slice(5) })}
        </Button>
      ))}
    </div>
  );
}

interface JournalFilters {
  archived?: boolean;
  year?: string;
  month?: string;
  tag?: string;
  age?: string;
}

function Journal({ account, storageID }: { account: string; storageID: string }) {
  const t = useTranslate();
  const [params, setParams] = useSearchParams();
  const tab = tabs.find((x) => x === params.get("view")) ?? "today";
  const managing = params.get("view") === "manage";
  const location = useLocation();
  // Keep each view's filters in its own history entry, off the shared URL.
  const filters: JournalFilters = location.state?.journal ?? {};
  const { archived = false, year = "", month = "", tag = "", age = "" } = filters;
  const changeFilters = (update: JournalFilters) => {
    setParams(params, { replace: true, preventScrollReset: true, state: { ...location.state, journal: { ...filters, ...update } } });
  };
  const [editingBirthday, setEditingBirthday] = useState(false);
  const sharedLink = params.get("birthday") === "workspace";
  const settings = useBirthday(storageID, sharedLink);
  const { birthday, temporary } = settings;
  const closeBirthday = () => {
    setEditingBirthday(false);
    if (sharedLink || age) {
      const next = new URLSearchParams(params);
      next.delete("birthday");
      setParams(next, { replace: true, preventScrollReset: true, state: { ...location.state, journal: { ...filters, age: "" } } });
    }
  };
  const query = useDiaryEntries("memories", account, undefined, false, managing && archived);
  const entries = useMemo(() => memories(query.data ?? []), [query.data]);
  const years = useMemo(() => Array.from(new Set(entries.map((e) => e.year))), [entries]);
  const activeYear = year || (tab === "year" && !managing ? years[0] || String(new Date().getFullYear()) : "");
  const period = useMemo(
    () => filterPeriod(entries, { year: activeYear, month: tab === "year" && !managing ? "" : month }),
    [entries, activeYear, month, tab, managing],
  );
  const tags = useMemo(() => summarize(entries).tags, [entries]);
  const ages = useMemo(() => {
    if (!birthday) return [];
    const values = new Set<number>();
    for (const item of entries) {
      const n = ageInMonths(birthday, item.date);
      if (n !== undefined) values.add(Math.floor(n / 12));
    }
    return [...values].sort((a, b) => a - b);
  }, [entries, birthday]);
  const timeline = useMemo(
    () =>
      period.filter((item) => {
        if (tag === "!" && !item.tags.some((name) => milestones.test(name))) return false;
        if (tag && tag !== "!" && !item.tags.includes(tag)) return false;
        if (age) {
          const n = ageInMonths(birthday, item.date);
          if (n === undefined || Math.floor(n / 12) !== Number(age)) return false;
        }
        return true;
      }),
    [period, tag, age, birthday],
  );
  function go(next: MemoryTab | "manage", y = "", m = "", label = "") {
    const sameView = managing ? next === "manage" : next === tab;
    setParams({ view: next }, { replace: sameView, state: { journal: { year: y, month: m, tag: label } } });
  }
  const actions = (
    <div className="flex items-center gap-1">
      {!managing && (
        <Button
          variant="ghost"
          size="sm"
          aria-label={t(settings.shared ? "scope.sharedBirthday" : "memory.birthday")}
          title={t(settings.shared ? "scope.sharedBirthday" : "memory.birthday")}
          onClick={() => setEditingBirthday(true)}
        >
          <CakeIcon />
          <span className="hidden sm:inline">{t(settings.shared ? "scope.sharedBirthday" : "memory.birthday")}</span>
        </Button>
      )}
      <Button variant="outline" size="sm" onClick={() => go(managing ? "timeline" : "manage")}>
        {managing ? <XIcon /> : <ListChecksIcon />}
        {t(managing ? "memory.done" : "memory.manage")}
      </Button>
    </div>
  );
  return (
    <section className="w-full min-w-0 max-w-6xl pb-16 sm:pt-4">
      {(editingBirthday || sharedLink) && <BirthdayDialog settings={settings} close={closeBirthday} />}
      <MobileHeader>
        <h1 className="mr-auto pl-2 text-sm font-semibold">{t(managing ? "memory.manage" : "memory.title")}</h1>
        {actions}
      </MobileHeader>
      <div className="space-y-5 px-3 sm:px-6">
        <header className="hidden flex-wrap items-center justify-between gap-2 md:flex">
          <h1 className="flex items-center gap-2 text-lg font-semibold tracking-tight sm:text-xl">
            <SproutIcon className="size-5 text-primary" />
            {t(managing ? "memory.manage" : "memory.title")}
          </h1>
          {actions}
        </header>
        {temporary && (
          <p role="status" className="text-xs text-muted-foreground">
            {t("memory.temporary")}
          </p>
        )}
        {!managing && (
          <SegmentedControl<MemoryTab>
            label={t("memory.title")}
            className="flex w-full"
            value={tab}
            onChange={(view) => go(view)}
            options={tabs.map((view) => {
              const Icon = icons[view];
              return {
                value: view,
                label: (
                  <>
                    <Icon className="hidden sm:block" />
                    {t(`memory.${view}`)}
                  </>
                ),
              };
            })}
          />
        )}
        {(managing || tab !== "today") && (
          <div className="flex flex-wrap items-center gap-2">
            {managing && (
              <SegmentedControl<"active" | "archived">
                label={t("memory.manage")}
                value={archived ? "archived" : "active"}
                size="sm"
                options={[
                  { value: "active", label: t("memory.notes") },
                  { value: "archived", label: t("common.archived") },
                ]}
                onChange={(next) => {
                  changeFilters({ archived: next === "archived", year: "", month: "" });
                }}
              />
            )}
            <OptionSelect
              label={t("memory.selectYear")}
              value={activeYear}
              onChange={(year) => changeFilters({ year })}
              options={[
                ...(tab !== "year" || managing ? [{ value: "", label: t("memory.allYears") }] : []),
                ...years.map((value) => ({ label: value, value })),
              ]}
            />
            {(tab !== "year" || managing) && (
              <OptionSelect
                label={t("memory.selectMonth")}
                value={month}
                onChange={(month) => changeFilters({ month })}
                options={[
                  { value: "", label: t("memory.allMonths") },
                  ...Array.from({ length: 12 }, (_, i) => ({
                    value: String(i + 1).padStart(2, "0"),
                    label: t("memory.month", { month: i + 1 }),
                  })),
                ]}
              />
            )}
            {tab === "timeline" && !managing && (
              <>
                <OptionSelect
                  label={t("memory.tag")}
                  value={tag}
                  onChange={(tag) => changeFilters({ tag })}
                  className="max-w-52"
                  options={[
                    { value: "", label: t("memory.allTags") },
                    { value: "!", label: t("memory.milestones") },
                    ...tags.map(([value]) => ({ value, label: "#" + value })),
                  ]}
                />
                {birthday && (
                  <OptionSelect
                    label={t("memory.selectAge")}
                    value={age}
                    onChange={(age) => changeFilters({ age })}
                    options={[
                      { value: "", label: t("memory.allAges") },
                      ...ages.map((n) => ({ value: String(n), label: t("memory.ageRange", { age: n }) })),
                    ]}
                  />
                )}
                <span className="ml-auto text-xs text-muted-foreground">{t("calendarView.entries", { count: timeline.length })}</span>
              </>
            )}
          </div>
        )}
        {query.isLoading ? (
          <div className="flex justify-center py-16" role="status">
            <LoaderCircleIcon className="size-6 animate-spin text-primary" />
          </div>
        ) : query.isError ? (
          <Button variant="outline" onClick={() => query.refetch()}>
            {t("calendarView.retry")}
          </Button>
        ) : managing ? (
          <Manage account={account} key={`${archived}:${year}:${month}`} entries={period} archived={archived} />
        ) : tab === "today" ? (
          <Today entries={entries} birthday={birthday} />
        ) : tab === "album" ? (
          <Album entries={period} birthday={birthday} />
        ) : tab === "year" ? (
          <YearSummary
            entries={period}
            year={activeYear}
            showMonth={(m) => go("timeline", activeYear, m)}
            showTag={(name) => go("timeline", activeYear, "", name)}
          />
        ) : (
          <>
            {tag === "!" && <p className="rounded-xl bg-primary/5 p-3 text-sm">{t("memory.milestoneHint")}</p>}
            {timeline.length ? (
              <MemoryFeed entries={timeline} birthday={birthday} />
            ) : (
              <p className="py-16 text-center text-sm text-muted-foreground">{t("memory.empty")}</p>
            )}
          </>
        )}
      </div>
    </section>
  );
}

export default function Memories() {
  const user = useCurrentUser();
  const scope = useViewScope("memories");
  if (!user) return null;
  const storageID = `${user.name}.${user.username}.${user.createTime?.seconds ?? ""}`;
  return <Journal key={storageID + scope} account={user.name} storageID={storageID} />;
}
