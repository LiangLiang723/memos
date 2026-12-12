import { ChevronLeftIcon, ChevronRightIcon, ExternalLinkIcon, ImageOffIcon, PlayIcon } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import { cn } from "@/lib/utils";
import { getAttachmentThumbnailUrl } from "@/utils/attachment";
import { useTranslate } from "@/utils/i18n";
import { Age } from "./MemoryFeed";
import { byMonth, type Frame, frames, isPhoto, isVideo, type Memory } from "./model";

function Tile({ frame }: { frame: Frame }) {
  const [failed, setFailed] = useState(false);
  const { entry, file } = frame;
  return (
    <>
      {isVideo(file) ? (
        <div className="flex size-full flex-col items-center justify-center gap-2 bg-gradient-to-br from-emerald-950 via-teal-900 to-slate-800 px-2 text-white">
          <PlayIcon className="size-7 rounded-full bg-white/20 p-1.5 sm:size-10 sm:p-2.5" />
          <span className="hidden w-full truncate px-3 text-xs opacity-90 sm:block">{file.filename}</span>
        </div>
      ) : failed ? (
        <ImageOffIcon className="mx-auto size-6 text-muted-foreground" />
      ) : (
        <img
          src={getAttachmentThumbnailUrl(file)}
          alt=""
          decoding="async"
          loading="lazy"
          className="size-full object-cover transition-transform duration-300 group-hover:scale-105"
          onError={() => setFailed(true)}
        />
      )}
      <span className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/55 to-transparent px-2 pt-4 pb-1.5 text-left text-[11px] text-white tabular-nums">
        {entry.date.slice(5)}
      </span>
    </>
  );
}

export function Album({ entries, birthday }: { entries: Memory[]; birthday: string }) {
  const t = useTranslate();
  const [kind, setKind] = useState<"all" | "image" | "video">("all");
  const [selected, setSelected] = useState<string>();
  const [limit, setLimit] = useState(60);
  const media = useMemo(() => frames(entries), [entries]);
  const filtered = useMemo(
    () => media.filter(({ file }) => kind === "all" || (kind === "image" ? isPhoto(file) : isVideo(file))),
    [media, kind],
  );
  const index = filtered.findIndex((x) => x.file.name === selected);
  const current = filtered[index];
  const src = current ? `/file/${current.file.name}/${encodeURIComponent(current.file.filename)}` : undefined;
  const move = (direction: number) => setSelected(filtered[(index + direction + filtered.length) % filtered.length].file.name);
  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center gap-1.5">
        {(["all", "image", "video"] as const).map((key) => (
          <button
            type="button"
            key={key}
            aria-pressed={key === kind}
            onClick={() => {
              setKind(key);
              setLimit(60);
            }}
            className={cn(
              "rounded-full border px-3 py-1 text-xs font-medium",
              key === kind ? "border-primary/25 bg-primary/10 text-foreground" : "border-transparent text-muted-foreground hover:bg-muted",
            )}
          >
            {key === "all" ? t("common.all") : t(`usage.${key}`)}
          </button>
        ))}
        <span className="ml-auto text-xs text-muted-foreground">{t("memory.mediaCount", { count: filtered.length })}</span>
      </div>
      {byMonth(filtered.slice(0, limit), (item) => item.entry.date).map(([month, items]) => (
        <section key={month} className="space-y-2">
          <h3 className="text-sm font-semibold tabular-nums">{month}</h3>
          <div className="grid grid-cols-3 gap-1.5 sm:grid-cols-4 sm:gap-2 lg:grid-cols-5">
            {items.map((item) => (
              <button
                key={item.file.name}
                type="button"
                aria-label={item.file.filename}
                onClick={() => setSelected(item.file.name)}
                className="group relative aspect-square overflow-hidden rounded-xl bg-muted outline-offset-2"
              >
                <Tile frame={item} />
              </button>
            ))}
          </div>
        </section>
      ))}
      {!filtered.length && <p className="py-14 text-center text-sm text-muted-foreground">{t("memory.noMedia")}</p>}
      {filtered.length > limit && (
        <Button variant="outline" onClick={() => setLimit((n) => n + 60)} className="w-full">
          {t("memory.more")}
        </Button>
      )}
      {current && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) setSelected(undefined);
          }}
        >
          <DialogContent
            size="2xl"
            onKeyDown={(e) => {
              if (e.target instanceof HTMLVideoElement) return;
              if (e.key === "ArrowLeft") move(-1);
              if (e.key === "ArrowRight") move(1);
            }}
          >
            <DialogTitle className="flex flex-wrap items-center gap-2 pr-6">
              {current.entry.date}
              <Age birthday={birthday} date={current.entry.date} />
            </DialogTitle>
            <DialogDescription className="truncate">{current.file.filename}</DialogDescription>
            <div className="flex min-h-32 items-center justify-center overflow-hidden rounded-xl bg-black/95">
              {isVideo(current.file) ? (
                <video key={src} className="max-h-[58dvh] max-w-full" src={src} controls playsInline preload="metadata" />
              ) : (
                <img className="max-h-[58dvh] max-w-full object-contain" src={src} alt={current.file.filename} />
              )}
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Button
                  disabled={filtered.length <= 1}
                  size="icon"
                  variant="outline"
                  aria-label={t("memory.previous")}
                  onClick={() => move(-1)}
                >
                  <ChevronLeftIcon />
                </Button>
                <span className="text-xs tabular-nums">
                  {index + 1} / {filtered.length}
                </span>
                <Button disabled={filtered.length <= 1} size="icon" variant="outline" aria-label={t("memory.next")} onClick={() => move(1)}>
                  <ChevronRightIcon />
                </Button>
              </div>
              <Button asChild size="sm">
                <Link to={`/${current.entry.name}`}>
                  {t("diary.openOriginal")}
                  <ExternalLinkIcon />
                </Link>
              </Button>
            </div>
          </DialogContent>
        </Dialog>
      )}
    </div>
  );
}
