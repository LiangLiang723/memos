import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useQuery } from "@tanstack/react-query";
import dayjs from "dayjs";
import { useMemo } from "react";
import { diaryServiceClient, memoServiceClient } from "@/connect";
import { extractUserIdFromName } from "@/helpers/resource-names";
import type { DiaryEntry } from "@/types/proto/api/v1/diary_service_pb";
import type { Memo } from "@/types/proto/api/v1/memo_service_pb";
import { memoKeys } from "./useMemoQueries";
import { useViewScope } from "./useViewScope";

// Local calendar boundaries are computed separately so DST changes are respected.
export function useDiaryEntries(view: "calendar" | "memories", viewer?: string, month?: string, byUpdate = false, archived = false) {
  const scope = useViewScope(view);
  const workspace = scope === "workspace" && !archived;
  const from = month ? dayjs(month).startOf("month") : undefined;
  const to = from?.add(1, "month").startOf("month");
  return useQuery({
    queryKey: [...memoKeys.lists(), "diary", viewer, workspace, from?.unix(), to?.unix(), byUpdate, archived],
    enabled: !!viewer,
    queryFn: async ({ signal }) => {
      const items = new Map<string, DiaryEntry>();
      let pageToken = "";
      do {
        const page = await diaryServiceClient.listDiaryEntries(
          {
            pageSize: 300,
            pageToken,
            byUpdate,
            archived,
            workspace,
            startTime: from && timestampFromDate(from.toDate()),
            endTime: to && timestampFromDate(to.toDate()),
          },
          { signal },
        );
        for (const item of page.entries) items.set(item.name, item);
        pageToken = page.nextPageToken;
      } while (pageToken);
      return Array.from(items.values());
    },
  });
}

export function useCalendarMemos(month: string, viewer?: string, byUpdate = false) {
  const query = useDiaryEntries("calendar", viewer, month, byUpdate);
  const data = useMemo(() => {
    if (!query.data) return;
    const days: Record<string, DiaryEntry[]> = {};
    const counts: Record<string, number> = {};
    for (const item of query.data) {
      const stamp = byUpdate ? item.updateTime : item.createTime;
      if (!stamp) continue;
      const key = dayjs(timestampDate(stamp)).format("YYYY-MM-DD");
      const list = (days[key] ??= []);
      list.push(item);
      counts[key] = list.length;
    }
    return { days, counts, total: query.data.length };
  }, [query.data, byUpdate]);
  return { ...query, data };
}

export function useDayMemos(date: string, viewer?: string, byUpdate = false) {
  const scope = useViewScope("calendar");
  const from = dayjs(date).startOf("day");
  const to = from.add(1, "day").startOf("day");
  return useQuery({
    queryKey: [...memoKeys.lists(), "calendarDay", viewer, scope, from.unix(), to.unix(), byUpdate],
    enabled: !!viewer,
    queryFn: async ({ signal }) => {
      const field = byUpdate ? "updated_ts" : "created_ts";
      const author = scope === "mine" ? `creator_id == ${extractUserIdFromName(viewer!)} && ` : "";
      const filter = `${author}${field} >= ${from.unix()} && ${field} < ${to.unix()}`;
      const items = new Map<string, Memo>();
      let pageToken = "";
      do {
        const page = await memoServiceClient.listMemos({ filter, pageSize: 100, pageToken, orderBy: "display_time desc" }, { signal });
        for (const m of page.memos) items.set(m.name, m);
        pageToken = page.nextPageToken;
      } while (pageToken);
      return Array.from(items.values());
    },
  });
}
