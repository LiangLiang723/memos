import { useQuery } from "@tanstack/react-query";
import { HardDriveIcon, RefreshCwIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { diaryServiceClient } from "@/connect";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useViewScope } from "@/hooks/useViewScope";
import { cn } from "@/lib/utils";
import { formatFileSize } from "@/utils/format";
import { useTranslate } from "@/utils/i18n";

const kinds = ["image", "video", "audio", "other"] as const;
const colors = { image: "bg-chart-1", video: "bg-chart-2", audio: "bg-chart-3", other: "bg-chart-4" };

export default function StorageUsage({ instance = false }: { instance?: boolean }) {
  const t = useTranslate();
  const user = useCurrentUser();
  const workspace = useViewScope("attachments") === "workspace" && !instance;
  const { data, isFetching, isError, refetch } = useQuery({
    queryKey: ["storage-usage", user?.name, instance, workspace],
    enabled: !!user,
    queryFn: ({ signal }) => diaryServiceClient.getStorageUsage({ instance, workspace }, { signal }),
    staleTime: 15_000,
  });
  const items = kinds.map((kind) => {
    const row = data?.categories.find((c) => c.kind === kind);
    return { kind, count: Number(row?.count ?? 0), size: Number(row?.bytes ?? 0) };
  });
  const total = items.reduce((sum, row) => sum + row.size, 0);
  const count = items.reduce((sum, row) => sum + row.count, 0);
  const capacity = Number(data?.capacityBytes);
  const available = Number(data?.availableBytes);
  return (
    <Card className="w-full p-4">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-sm font-medium">
          <HardDriveIcon className="size-4 text-primary" />
          {t(instance ? "usage.all" : workspace ? "scope.usage" : "usage.mine")}
        </div>
        <Button
          size="icon"
          variant="ghost"
          disabled={isFetching}
          onClick={() => refetch()}
          title={t("usage.refresh")}
          aria-label={t("usage.refresh")}
        >
          <RefreshCwIcon className={cn("size-4", isFetching && "animate-spin")} />
        </Button>
      </div>
      {isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t("diary.actionFailed")}
        </p>
      ) : !data ? (
        <div className="h-24 animate-pulse rounded-lg bg-muted" />
      ) : (
        <>
          <div className="mb-3 flex flex-wrap items-baseline gap-x-2">
            <strong className="text-2xl tracking-tight tabular-nums">{formatFileSize(total)}</strong>
            <span className="text-xs text-muted-foreground">{t("usage.count", { count })}</span>
          </div>
          <div className="mb-3 flex h-2 overflow-hidden rounded-full bg-muted">
            {items.map(({ kind, size }) => (
              <div key={kind} className={colors[kind]} style={{ width: `${total ? (size / total) * 100 : 0}%` }} />
            ))}
          </div>
          <div className="grid gap-x-5 gap-y-2 text-xs sm:grid-cols-2">
            {items.map(({ kind, count, size }) => (
              <div key={kind} className="flex items-center gap-2">
                <div className={cn("size-2 rounded-full", colors[kind])} />
                {t(`usage.${kind}`)} <span className="text-muted-foreground">{count}</span>
                <span className="ml-auto tabular-nums">{formatFileSize(size)}</span>
              </div>
            ))}
          </div>
          <div className="mt-3 space-y-1 border-t pt-3 text-xs text-muted-foreground">
            <p>{t("usage.unlinked", { count: Number(data.unlinkedCount), size: formatFileSize(Number(data.unlinkedBytes)) })}</p>
            {instance && capacity > 0 && (
              <p className={cn(available / capacity < 0.1 && "font-medium text-destructive")}>
                {t("usage.disk", { free: formatFileSize(available), total: formatFileSize(capacity) })}
              </p>
            )}
            <p>{t("usage.note")}</p>
          </div>
        </>
      )}
    </Card>
  );
}
