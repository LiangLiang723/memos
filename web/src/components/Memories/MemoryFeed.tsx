import { ArrowUpRightIcon, AudioLinesIcon, CalendarIcon, EyeOffIcon, ImagesIcon, MapPinIcon, VideoIcon } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { Button } from "@/components/ui/button";
import { Card as Surface } from "@/components/ui/card";
import { VideoThumbnail } from "@/components/ui/video-thumbnail";
import { ROUTES } from "@/router/routes";
import { getAttachmentThumbnailUrl } from "@/utils/attachment";
import { useTranslate } from "@/utils/i18n";
import { ageInMonths, byMonth, isPhoto, isVideo, type Memory } from "./model";

export function Age({ birthday, date }: { birthday: string; date: string }) {
  const t = useTranslate();
  const months = ageInMonths(birthday, date);
  if (months === undefined) return null;
  return (
    <span className="rounded-full bg-primary/10 px-2 py-0.5 text-xs font-medium text-foreground">
      {months < 12 ? t("memory.monthAge", { count: months }) : t("memory.age", { years: Math.floor(months / 12), months: months % 12 })}
    </span>
  );
}

export function MemoryText({ entry }: { entry: Memory }) {
  const t = useTranslate();
  return entry.hidden ? (
    <span className="inline-flex items-center gap-1 text-sm text-muted-foreground">
      <EyeOffIcon className="size-4" />
      {t("memory.hidden")}
    </span>
  ) : (
    <span className="line-clamp-3 whitespace-pre-line break-words">{entry.excerpt || t("diary.mediaOnly")}</span>
  );
}

function Card({ entry, birthday }: { entry: Memory; birthday: string }) {
  const t = useTranslate();
  const photos = entry.media.filter(isPhoto);
  const videos = entry.media.filter(isVideo);
  const voices = entry.media.filter((a) => a.type.startsWith("audio/"));
  return (
    <Surface asChild>
      <Link to={`/${entry.name}`} className="group flex min-w-0 items-center gap-3 p-3 transition hover:border-primary/50 sm:gap-5 sm:p-5">
        <div className="min-w-0 flex-1 space-y-2">
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <time className="font-medium tabular-nums">{entry.date}</time>
            <span className="max-w-40 truncate">{entry.creatorDisplayName}</span>
            <Age birthday={birthday} date={entry.date} />
          </div>
          <div className="text-[15px] leading-relaxed">
            <MemoryText entry={entry} />
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            {photos.length > 0 && (
              <span className="inline-flex items-center gap-1">
                <ImagesIcon className="size-3.5" />
                {photos.length}
              </span>
            )}
            {videos.length > 0 && (
              <span className="inline-flex items-center gap-1">
                <VideoIcon className="size-3.5" />
                {videos.length}
              </span>
            )}
            {voices.length > 0 && (
              <span className="inline-flex items-center gap-1">
                <AudioLinesIcon className="size-3.5" />
                {voices.length}
              </span>
            )}
            {entry.place && (
              <span className="inline-flex min-w-0 items-center gap-1">
                <MapPinIcon className="size-3.5 shrink-0" />
                <span className="truncate">{entry.place}</span>
              </span>
            )}
            {!entry.hidden &&
              entry.tags.slice(0, 3).map((tag) => (
                <span key={tag} className="max-w-48 truncate text-primary">
                  #{tag}
                </span>
              ))}
          </div>
        </div>
        {photos.length > 0 && (
          <div className="grid size-20 shrink-0 grid-cols-2 gap-0.5 overflow-hidden rounded-xl bg-muted sm:size-28">
            {photos.slice(0, photos.length > 3 ? 4 : 1).map((a) => (
              <img
                key={a.name}
                loading="lazy"
                decoding="async"
                alt=""
                className={photos.length > 3 ? "h-full min-h-0 w-full object-cover" : "col-span-2 h-full min-h-0 w-full object-cover"}
                src={getAttachmentThumbnailUrl(a)}
              />
            ))}
          </div>
        )}
        {!photos.length && videos.length > 0 && (
          <VideoThumbnail
            src={`/file/${videos[0].name}/${encodeURIComponent(videos[0].filename)}`}
            poster={getAttachmentThumbnailUrl(videos[0])}
            className="size-20 shrink-0 rounded-xl sm:size-28"
          />
        )}
        <ArrowUpRightIcon
          aria-label={t("diary.openOriginal")}
          className="hidden size-4 shrink-0 text-muted-foreground opacity-50 group-hover:opacity-100 sm:block"
        />
      </Link>
    </Surface>
  );
}

export function MemoryFeed({ entries, birthday }: { entries: Memory[]; birthday: string }) {
  const t = useTranslate();
  const [limit, setLimit] = useState(36);
  const groups = byMonth(entries.slice(0, limit), (x) => x.date);
  return (
    <div className="space-y-5">
      {groups.map(([month, items]) => (
        <section key={month} className="grid items-start gap-x-5 gap-y-2 md:grid-cols-[7rem_minmax(0,1fr)]">
          <Link
            className="inline-flex items-center gap-1 text-sm font-medium tabular-nums text-muted-foreground hover:text-primary md:sticky md:top-5"
            to={`${ROUTES.CALENDAR}?date=${items[0].date}`}
          >
            <CalendarIcon className="size-4" />
            {month}
          </Link>
          <div className="relative min-w-0 space-y-3 border-l border-primary/25 pl-3 sm:pl-5">
            {items.map((entry) => (
              <div key={entry.name} className="relative">
                <span className="absolute top-7 -left-[17px] size-2 rounded-full bg-primary ring-4 ring-background sm:-left-[25px]" />
                <Card entry={entry} birthday={birthday} />
              </div>
            ))}
          </div>
        </section>
      ))}
      {entries.length > limit && (
        <Button variant="outline" className="w-full" onClick={() => setLimit((n) => n + 36)}>
          {t("memory.more")}
        </Button>
      )}
    </div>
  );
}
