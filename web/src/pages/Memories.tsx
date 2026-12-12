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
import { Link, useSearchParams } from "react-router-dom";
import { Album } from "@/components/Memories/Album";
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
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useDiaryEntries } from "@/hooks/useCalendarMemos";
import useCurrentUser from "@/hooks/useCurrentUser";
import { cn } from "@/lib/utils";
import { ROUTES } from "@/router/routes";
import { useTranslate } from "@/utils/i18n";

const icons = { today: CalendarClockIcon, album: ImagesIcon, timeline: SproutIcon, year: BarChart3Icon };
const field = "h-9 min-w-0 max-w-full rounded-lg border bg-card px-2 text-sm text-foreground outline-offset-2";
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
      <div className="relative overflow-hidden rounded-3xl border border-primary/20 bg-gradient-to-br from-primary/10 via-card to-amber-300/10 p-5 lg:sticky lg:top-4">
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
          <label className="relative flex cursor-pointer items-center gap-2 rounded-lg px-1 py-1 text-sm font-medium focus-within:ring-2 focus-within:ring-primary">
            <CalendarClockIcon className="size-4 text-primary" />
            {t("memory.chooseDate")}
            <input
              className="absolute inset-0 h-full w-full cursor-pointer opacity-0"
              aria-label={t("memory.chooseDate")}
              type="date"
              value={date}
              onClick={(e) => e.currentTarget.showPicker?.()}
              onChange={(e) => {
                if (validDate(e.target.value)) setDate(e.target.value);
              }}
            />
          </label>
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
      </div>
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

function Birthday({ value, save }: { value: string; save: (value: string) => void }) {
  const t = useTranslate();
  const [open, setOpen] = useState(false);
  const [next, setNext] = useState(value);
  const now = localDate(new Date());
  return (
    <>
      <Button
        variant="ghost"
        size="sm"
        aria-label={t("memory.birthday")}
        title={t("memory.birthday")}
        onClick={() => {
          setNext(value);
          setOpen(true);
        }}
      >
        <CakeIcon />
        <span className="hidden sm:inline">{t("memory.birthday")}</span>
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("memory.birthday")}</DialogTitle>
            <DialogDescription>{t("memory.privacy")}</DialogDescription>
          </DialogHeader>
          <Input type="date" value={next} max={now} aria-label={t("memory.birthday")} onChange={(e) => setNext(e.target.value)} />
          <DialogFooter>
            <Button
              variant="ghost"
              onClick={() => {
                save("");
                setOpen(false);
              }}
            >
              {t("memory.clearBirthday")}
            </Button>
            <Button
              disabled={!validDate(next) || next > now}
              onClick={() => {
                save(next);
                setOpen(false);
              }}
            >
              {t("common.save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}

function Journal({ account, storageID }: { account: string; storageID: string }) {
  const t = useTranslate();
  const [params, setParams] = useSearchParams();
  const tab = tabs.find((x) => x === params.get("view")) ?? "today";
  const managing = params.get("view") === "manage";
  const [archived, setArchived] = useState(false);
  const [year, setYear] = useState("");
  const [month, setMonth] = useState("");
  const [tag, setTag] = useState("");
  const [age, setAge] = useState("");
  const key = `memos.birthday.${storageID}`;
  const [birthday, setBirthday] = useState(() => {
    try {
      const v = localStorage.getItem(key) ?? "";
      return validDate(v) ? v : "";
    } catch {
      return "";
    }
  });
  const [temporary, setTemporary] = useState(false);
  const save = (value: string) => {
    setBirthday(value);
    setAge("");
    try {
      if (value) localStorage.setItem(key, value);
      else localStorage.removeItem(key);
      setTemporary(false);
    } catch {
      setTemporary(true);
    }
  };
  const query = useDiaryEntries(account, undefined, false, managing && archived);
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
    setParams({ view: next }, { replace: true });
    setYear(y);
    setMonth(m);
    setTag(label);
    setAge("");
    setArchived(false);
  }
  const actions = (
    <div className="flex items-center gap-1">
      {!managing && <Birthday value={birthday} save={save} />}
      <Button variant="outline" size="sm" onClick={() => go(managing ? "timeline" : "manage")}>
        {managing ? <XIcon /> : <ListChecksIcon />}
        {t(managing ? "memory.done" : "memory.manage")}
      </Button>
    </div>
  );
  return (
    <section className="w-full min-w-0 max-w-6xl pb-16 sm:pt-4">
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
          <nav className="grid grid-cols-4 rounded-xl border bg-muted/50 p-1" aria-label={t("memory.title")}>
            {tabs.map((view) => {
              const Icon = icons[view];
              return (
                <button
                  type="button"
                  key={view}
                  aria-current={tab === view ? "page" : undefined}
                  onClick={() => go(view)}
                  className={cn(
                    "flex items-center justify-center gap-1.5 rounded-lg px-0.5 py-2 text-xs font-medium transition sm:text-sm",
                    tab === view ? "bg-card text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  <Icon className={cn("hidden size-4 sm:block", tab === view && "text-primary")} />
                  {t(`memory.${view}`)}
                </button>
              );
            })}
          </nav>
        )}
        {(managing || tab !== "today") && (
          <div className="flex flex-wrap items-center gap-2">
            {managing && (
              <div className="flex gap-1">
                {[false, true].map((a) => (
                  <Button
                    key={String(a)}
                    variant={a === archived ? "secondary" : "ghost"}
                    aria-pressed={a === archived}
                    size="sm"
                    onClick={() => {
                      setArchived(a);
                      setYear("");
                      setMonth("");
                    }}
                  >
                    {t(a ? "common.archived" : "memory.notes")}
                  </Button>
                ))}
              </div>
            )}
            <select className={field} aria-label={t("memory.selectYear")} value={activeYear} onChange={(e) => setYear(e.target.value)}>
              {(tab !== "year" || managing) && <option value="">{t("memory.allYears")}</option>}
              {years.map((y) => (
                <option key={y} value={y}>
                  {y}
                </option>
              ))}
            </select>
            {(tab !== "year" || managing) && (
              <select className={field} aria-label={t("memory.selectMonth")} value={month} onChange={(e) => setMonth(e.target.value)}>
                <option value="">{t("memory.allMonths")}</option>
                {Array.from({ length: 12 }, (_, i) => (
                  <option key={i + 1} value={String(i + 1).padStart(2, "0")}>
                    {t("memory.month", { month: i + 1 })}
                  </option>
                ))}
              </select>
            )}
            {tab === "timeline" && !managing && (
              <>
                <select className={field} aria-label={t("memory.tag")} value={tag} onChange={(e) => setTag(e.target.value)}>
                  <option value="">{t("memory.allTags")}</option>
                  <option value="!">{t("memory.milestones")}</option>
                  {tags.map(([value]) => (
                    <option key={value} value={value}>
                      #{value}
                    </option>
                  ))}
                </select>
                {birthday && (
                  <select className={field} aria-label={t("memory.selectAge")} value={age} onChange={(e) => setAge(e.target.value)}>
                    <option value="">{t("memory.allAges")}</option>
                    {ages.map((n) => (
                      <option key={n} value={n}>
                        {t("memory.ageRange", { age: n })}
                      </option>
                    ))}
                  </select>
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
          <Manage key={`${archived}:${year}:${month}`} entries={period} archived={archived} />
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
  if (!user) return null;
  const storageID = `${user.name}.${user.username}.${user.createTime?.seconds ?? ""}`;
  return <Journal key={storageID} account={user.name} storageID={storageID} />;
}
