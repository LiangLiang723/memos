import { BookHeartIcon, CameraIcon, ClapperboardIcon, HashIcon, MapPinIcon, MicIcon } from "lucide-react";
import { useMemo } from "react";
import { Link } from "react-router-dom";
import { cn } from "@/lib/utils";
import { getAttachmentThumbnailUrl } from "@/utils/attachment";
import { useTranslate } from "@/utils/i18n";
import { frames, isPhoto, type Memory, summarize } from "./model";

export function YearSummary({
  entries,
  year,
  showMonth,
  showTag,
}: {
  entries: Memory[];
  year: string;
  showMonth: (month: string) => void;
  showTag: (tag: string) => void;
}) {
  const t = useTranslate();
  const stats = useMemo(() => summarize(entries), [entries]);
  const highlights = useMemo(() => {
    const photos = frames(entries).filter(({ file }) => isPhoto(file));
    // Spread the covers through the year so one burst cannot fill the whole strip.
    const count = Math.min(3, photos.length);
    return Array.from({ length: count }, (_, i) => photos[Math.floor((photos.length * i) / count)]);
  }, [entries]);
  const max = Math.max(...stats.months, 1);
  const metrics = [
    { label: t("memory.notes"), value: entries.length, icon: BookHeartIcon },
    { label: t("usage.image"), value: stats.photos, icon: CameraIcon },
    { label: t("usage.video"), value: stats.videos, icon: ClapperboardIcon },
    { label: t("usage.audio"), value: stats.voices, icon: MicIcon },
    { label: t("memory.places"), value: stats.places.length, icon: MapPinIcon },
  ];
  return (
    <div className="space-y-5">
      <section className="relative overflow-hidden rounded-3xl border border-primary/15 bg-gradient-to-br from-primary/10 via-card to-amber-400/10 p-5 sm:p-8">
        <div className="flex flex-wrap items-center justify-between gap-5">
          <div className="space-y-2">
            <p className="text-sm font-medium text-muted-foreground">{t("memory.yearTitle", { year })}</p>
            <h2 className="flex items-baseline gap-2 text-xl font-semibold tracking-tight">
              <span className="text-5xl font-bold tracking-tighter tabular-nums sm:text-6xl">{stats.days}</span>
              {t("memory.days")}
            </h2>
            {entries.length > 0 && (
              <p className="text-xs tabular-nums text-muted-foreground">
                {entries[entries.length - 1].date} — {entries[0].date}
              </p>
            )}
          </div>
          <div className="isolate flex px-3 py-2">
            {highlights.map(({ entry, file }, index) => (
              <Link
                key={file.name}
                to={`/${entry.name}`}
                className={cn(
                  "relative -ml-3 size-20 rounded-xl border-4 border-card bg-card shadow-md transition hover:z-10 hover:scale-105 sm:size-24 lg:size-32",
                  ["-rotate-6", "translate-y-2 rotate-3", "-translate-y-1 rotate-6"][index],
                )}
              >
                <img src={getAttachmentThumbnailUrl(file)} className="size-full rounded-lg object-cover" alt={entry.date} loading="lazy" />
              </Link>
            ))}
          </div>
        </div>
        <div className="mt-6 grid grid-cols-5 gap-1 border-t border-foreground/10 pt-5 sm:gap-3">
          {metrics.map(({ icon: Icon, label, value }) => (
            <div key={label} className="flex min-w-0 flex-col items-center gap-1 sm:items-start">
              <Icon className="size-4 text-primary" />
              <span className="text-lg font-semibold tabular-nums sm:text-2xl">{value.toLocaleString()}</span>
              <span className="break-words text-center text-xs text-muted-foreground">{label}</span>
            </div>
          ))}
        </div>
      </section>
      <section className="rounded-2xl border bg-card p-4 sm:p-6">
        <h3 className="mb-4 font-semibold">{t("memory.monthly")}</h3>
        <div className="flex items-end justify-between gap-1 sm:gap-3">
          {stats.months.map((count, index) => {
            const month = String(index + 1).padStart(2, "0");
            const label = t("memory.monthLabel", { month: index + 1, count });
            return (
              <button
                type="button"
                key={month}
                disabled={count === 0}
                onClick={() => showMonth(month)}
                title={label}
                aria-label={label}
                className="group flex min-w-0 flex-1 flex-col items-center gap-2 rounded-md transition hover:bg-muted/50 disabled:cursor-default"
              >
                <div className="flex h-32 w-full flex-col justify-end gap-1 sm:h-40">
                  <span className="text-center text-[10px] tabular-nums sm:text-xs">{count || ""}</span>
                  <div
                    className={cn(
                      "mx-auto min-h-1 w-4/5 max-w-10 rounded-t-md transition",
                      count === max ? "bg-primary" : count ? "bg-primary/35 group-hover:bg-primary/70" : "bg-muted",
                    )}
                    style={{ height: `${(count / max) * 76}%` }}
                  />
                </div>
                <span className="text-xs text-muted-foreground tabular-nums">{index + 1}</span>
              </button>
            );
          })}
        </div>
      </section>
      <div className="grid gap-4 sm:grid-cols-2">
        {(
          [
            ["tags", HashIcon],
            ["places", MapPinIcon],
          ] as const
        ).map(([kind, Icon]) => (
          <section key={kind} className="min-w-0 rounded-2xl border bg-card p-4 sm:p-6">
            <h3 className="mb-3 flex items-center gap-2 font-semibold">
              <Icon className="size-4 text-primary" />
              {t(kind === "tags" ? "memory.tags" : "memory.visited")}
            </h3>
            {stats[kind].length === 0 && <span className="text-sm text-muted-foreground">{t("memory.none")}</span>}
            {stats[kind].slice(0, 6).map(([label, count], i) => {
              const row = (
                <>
                  <span className="w-4 shrink-0 text-xs text-muted-foreground">{i + 1}</span>
                  <span className="min-w-0 flex-1 truncate text-left">{label}</span>
                  <span className="text-xs tabular-nums text-muted-foreground">{count}</span>
                </>
              );
              const classes = "flex w-full items-center gap-2 rounded-md py-2 text-sm hover:text-primary";
              if (kind === "tags")
                return (
                  <button type="button" key={label} className={classes} onClick={() => showTag(label)}>
                    {row}
                  </button>
                );
              return (
                <Link key={label} className={classes} to={`/${entries.find((item) => item.place.trim() === label)?.name}`}>
                  {row}
                </Link>
              );
            })}
          </section>
        ))}
      </div>
    </div>
  );
}
