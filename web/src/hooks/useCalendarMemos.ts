import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useQuery } from "@tanstack/react-query";
import dayjs from "dayjs";
import { memoServiceClient } from "@/connect";
import { extractUserIdFromName } from "@/helpers/resource-names";
import type { Memo } from "@/types/proto/api/v1/memo_service_pb";
import { memoKeys } from "./useMemoQueries";

export function useCalendarMemos(month: string, creator?: string, byUpdate = false) {
  // Local month boundaries also work in time zones with daylight saving changes.
  const from = dayjs(month).startOf("month");
  const to = from.add(1, "month");
  const field = byUpdate ? "updated_ts" : "created_ts";
  return useQuery({
    queryKey: [...memoKeys.lists(), "calendar", creator, field, from.unix(), to.unix()],
    enabled: !!creator,
    queryFn: async ({ signal }) => {
      const filter = `creator_id == ${extractUserIdFromName(creator!)} && ${field} >= ${from.unix()} && ${field} < ${to.unix()}`;
      const days: Record<string, Memo[]> = {};
      const counts: Record<string, number> = {};
      const seen = new Set<string>();
      let pageToken = "";
      do {
        const page = await memoServiceClient.listMemos({ filter, pageSize: 100, pageToken, orderBy: "display_time desc" }, { signal });
        for (const memo of page.memos) {
          const stamp = byUpdate ? memo.updateTime : memo.createTime;
          if (!stamp || memo.creator !== creator || seen.has(memo.name)) continue;
          seen.add(memo.name);
          const key = dayjs(timestampDate(stamp)).format("YYYY-MM-DD");
          const list = (days[key] ??= []);
          list.push(memo);
          counts[key] = list.length;
        }
        pageToken = page.nextPageToken;
      } while (pageToken);
      return { days, counts, total: seen.size };
    },
  });
}
