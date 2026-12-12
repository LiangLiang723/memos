import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useQuery } from "@tanstack/react-query";
import dayjs from "dayjs";
import { useMemo } from "react";
import { diaryServiceClient, memoServiceClient } from "@/connect";
import { extractUserIdFromName } from "@/helpers/resource-names";
import type { DiaryEntry } from "@/types/proto/api/v1/diary_service_pb";
import type { Memo } from "@/types/proto/api/v1/memo_service_pb";
import { memoKeys } from "./useMemoQueries";

// Local calendar boundaries are computed separately so DST changes are respected.
export function useDiaryEntries(creator?: string, month?: string, byUpdate = false, archived = false) {
  const from = month ? dayjs(month).startOf("month") : undefined;
  const to = from?.add(1, "month").startOf("month");
  return useQuery({
    queryKey: [...memoKeys.lists(), "diary", creator, from?.unix(), to?.unix(), byUpdate, archived],
    enabled: !!creator,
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

export function useCalendarMemos(month: string, creator?: string, byUpdate = false) {
  const query = useDiaryEntries(creator, month, byUpdate);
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

export function useDayMemos(date: string, creator?: string, byUpdate = false) {
  const from = dayjs(date).startOf("day");
  const to = from.add(1, "day").startOf("day");
  return useQuery({
    queryKey: [...memoKeys.lists(), "calendarDay", creator, from.unix(), to.unix(), byUpdate],
    enabled: !!creator,
    queryFn: async ({ signal }) => {
      const field = byUpdate ? "updated_ts" : "created_ts";
      const filter = `creator_id == ${extractUserIdFromName(creator!)} && ${field} >= ${from.unix()} && ${field} < ${to.unix()}`;
      const items = new Map<string, Memo>();
      let pageToken = "";
      do {
        const page = await memoServiceClient.listMemos({ filter, pageSize: 100, pageToken, orderBy: "display_time desc" }, { signal });
        for (const m of page.memos) if (m.creator === creator) items.set(m.name, m);
        pageToken = page.nextPageToken;
      } while (pageToken);
      return Array.from(items.values());
    },
  });
}
