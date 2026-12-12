import { useMutation, useQueryClient } from "@tanstack/react-query";
import { CheckCheckIcon, LoaderCircleIcon, SearchIcon } from "lucide-react";
import { useMemo, useState } from "react";
import toast from "react-hot-toast";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { diaryServiceClient } from "@/connect";
import { memoKeys } from "@/hooks/useMemoQueries";
import { userKeys } from "@/hooks/useUserQueries";
import { cn } from "@/lib/utils";
import { BatchUpdateDiaryEntriesRequest_Action as Action } from "@/types/proto/api/v1/diary_service_pb";
import { useTranslate } from "@/utils/i18n";
import { MemoryText } from "./MemoryFeed";
import type { Memory } from "./model";

const max = 100;
const clean = (s: string) => s.trim().replace(/^#/, "");

export function Manage({ entries, archived }: { entries: Memory[]; archived: boolean }) {
  const t = useTranslate();
  const cache = useQueryClient();
  const [filter, setFilter] = useState("");
  const [chosen, setChosen] = useState<string[]>([]);
  const [limit, setLimit] = useState(50);
  const [tag, setTag] = useState("");
  const [replacement, setReplacement] = useState("");
  const [action, setAction] = useState<Action>();
  const actions = archived
    ? [{ value: Action.RESTORE, title: t("memory.restore") }]
    : [
        { value: Action.ARCHIVE, title: t("common.archive") },
        { value: Action.ADD_TAG, title: t("memory.addTag") },
        { value: Action.RENAME_TAG, title: t("memory.renameTag") },
        { value: Action.REMOVE_TAG, title: t("memory.removeTag") },
      ];
  const filtered = useMemo(() => {
    const q = filter.toLocaleLowerCase().trim();
    return q
      ? entries.filter((item) => [item.date, item.excerpt, item.place, ...item.tags].some((label) => label.toLocaleLowerCase().includes(q)))
      : entries;
  }, [entries, filter]);
  const visible = filtered.slice(0, limit);
  const selected = filtered.filter((e) => chosen.includes(e.name));
  const names = selected.map((e) => e.name);
  const changeTag = action === Action.ADD_TAG || action === Action.RENAME_TAG || action === Action.REMOVE_TAG;
  const existingTags = Array.from(new Set(selected.flatMap((m) => m.tags)));
  const valid =
    names.length > 0 &&
    (!changeTag || !!clean(tag)) &&
    (action !== Action.RENAME_TAG || (!!clean(replacement) && clean(replacement) !== clean(tag)));
  const update = useMutation({
    mutationFn: () => diaryServiceClient.batchUpdateDiaryEntries({ names, action, tag: clean(tag), newTag: clean(replacement) }),
    onSuccess: async (res) => {
      toast.success(t("memory.changed", { count: res.changed }));
      setChosen([]);
      setAction(undefined);
      await Promise.all(
        [memoKeys.all, userKeys.stats(), userKeys.notifications()].map((queryKey) => cache.invalidateQueries({ queryKey })),
      );
    },
  });
  return (
    <div className="space-y-3">
      <label className="relative block">
        <SearchIcon className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          type="search"
          value={filter}
          className="pl-9"
          placeholder={t("memory.filter")}
          onChange={(e) => {
            setFilter(e.target.value);
            setChosen([]);
            setLimit(50);
          }}
        />
      </label>
      <div className="sticky top-12 z-10 flex flex-wrap items-center gap-2 rounded-xl border bg-card p-2 shadow-sm md:top-2">
        <Button
          variant="ghost"
          size="sm"
          className={cn("mr-auto", !archived && "max-sm:basis-full max-sm:justify-start")}
          disabled={!visible.length || update.isPending}
          onClick={() => setChosen(names.length ? [] : visible.slice(0, max).map((m) => m.name))}
        >
          <CheckCheckIcon />
          {names.length
            ? `${t("memory.clear")} · ${names.length}/${max}`
            : t("memory.choosePage", { count: Math.min(max, visible.length) })}
        </Button>
        {actions.map((item) => (
          <Button
            key={item.value}
            variant="outline"
            size="xs"
            onClick={() => {
              update.reset();
              setTag("");
              setReplacement("");
              setAction(item.value);
            }}
            disabled={names.length === 0 || update.isPending}
          >
            {item.title}
          </Button>
        ))}
      </div>
      <div className="divide-y rounded-2xl border bg-card">
        {visible.length === 0 && <p className="py-12 text-center text-sm text-muted-foreground">{t("memory.empty")}</p>}
        {visible.map((entry) => {
          const checked = chosen.includes(entry.name);
          return (
            <label
              key={entry.name}
              className={cn("flex cursor-pointer items-start gap-3 p-4 hover:bg-muted/30", checked && "bg-primary/5")}
            >
              <input
                className="mt-1 size-4 shrink-0 accent-primary"
                type="checkbox"
                checked={checked}
                disabled={!checked && names.length >= max}
                onChange={() => setChosen((current) => (checked ? current.filter((x) => x !== entry.name) : [...current, entry.name]))}
              />
              <div className="min-w-0 space-y-1.5">
                <time className="text-xs tabular-nums text-muted-foreground">{entry.date}</time>
                <div className="text-sm">
                  <MemoryText entry={entry} />
                </div>
              </div>
            </label>
          );
        })}
      </div>
      {filtered.length > limit && (
        <Button className="w-full" variant="outline" onClick={() => setLimit((n) => n + 50)}>
          {t("memory.more")}
        </Button>
      )}
      <Dialog
        open={action !== undefined}
        onOpenChange={(open) => {
          if (!open && !update.isPending) setAction(undefined);
        }}
      >
        <DialogContent showCloseButton={!update.isPending}>
          <DialogHeader>
            <DialogTitle>{actions.find((a) => a.value === action)?.title}</DialogTitle>
            <DialogDescription>
              {t(changeTag ? "memory.confirmTag" : action === Action.RESTORE ? "memory.confirmRestore" : "memory.confirm", {
                count: names.length,
              })}
            </DialogDescription>
          </DialogHeader>
          {changeTag && (
            <>
              <label className="space-y-2 text-sm">
                <span>{t("memory.tag")}</span>
                <Input value={tag} placeholder={t("memory.tagHint")} onChange={(e) => setTag(e.target.value)} disabled={update.isPending} />
              </label>
              {existingTags.length > 0 && (
                <div className="flex max-h-28 flex-wrap gap-2 overflow-y-auto">
                  {existingTags.map((value) => (
                    <button
                      type="button"
                      key={value}
                      className="max-w-full truncate rounded-full bg-muted px-3 py-1 text-xs"
                      onClick={() => setTag(value)}
                    >
                      #{value}
                    </button>
                  ))}
                </div>
              )}
              {action === Action.RENAME_TAG && (
                <label className="space-y-2 text-sm">
                  <span>{t("memory.newTag")}</span>
                  <Input value={replacement} disabled={update.isPending} onChange={(e) => setReplacement(e.target.value)} />
                </label>
              )}
            </>
          )}
          {update.isError && (
            <p role="alert" className="text-sm text-destructive">
              {t("memory.batchFailed")}
            </p>
          )}
          <DialogFooter>
            <Button variant="ghost" disabled={update.isPending} onClick={() => setAction(undefined)}>
              {t("common.cancel")}
            </Button>
            <Button disabled={!valid || update.isPending} onClick={() => update.mutate()}>
              {update.isPending && <LoaderCircleIcon className="animate-spin" />}
              {t("memory.apply")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
