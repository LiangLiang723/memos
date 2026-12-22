import { timestampDate } from "@bufbuild/protobuf/wkt";
import dayjs from "dayjs";
import { countBy } from "lodash-es";
import { useMemo } from "react";
import type { MemoExplorerContext } from "@/components/MemoExplorer";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useMapMemos, useWorkspaceMapFilters } from "@/hooks/useMapMemos";
import { useMemos } from "@/hooks/useMemoQueries";
import { useUserStats } from "@/hooks/useUserQueries";
import type { StatisticsData } from "@/types/statistics";

export interface FilteredMemoStats {
  statistics: StatisticsData;
  tags: Record<string, number>;
  loading: boolean;
}

export interface UseFilteredMemoStatsOptions {
  userName?: string;
  context?: MemoExplorerContext;
}

const toDateString = (date: Date) => dayjs(date).format("YYYY-MM-DD");

export const useFilteredMemoStats = (options: UseFilteredMemoStatsOptions = {}): FilteredMemoStats => {
  const { userName, context } = options;
  const currentUser = useCurrentUser();

  const { data: userStats, isLoading: isLoadingUserStats } = useUserStats(userName);
  const mapFilters = useWorkspaceMapFilters();
  // Share the marker query. Tags and statistics reflect only matching geotagged notes.
  const { data: mapData, isLoading: isLoadingMap } = useMapMemos(mapFilters, context === "map" && !!currentUser);
  const exploreVisibilityFilter = currentUser != null ? 'visibility in ["PUBLIC", "PROTECTED"]' : 'visibility in ["PUBLIC"]';
  const memoQueryParams = context === "explore" ? { filter: exploreVisibilityFilter, pageSize: 1000 } : {};
  const { data: memosResponse, isLoading: isLoadingMemos } = useMemos(memoQueryParams, {
    enabled: context !== "map" && context !== "profile" && !userName,
  });

  const data = useMemo(() => {
    const loading = isLoadingUserStats || isLoadingMemos || isLoadingMap;
    if (userName || context === "profile") {
      const dates = userStats?.memoDisplayTimestamps.map((ts) => toDateString(timestampDate(ts))) ?? [];
      return { statistics: { activityStats: countBy(dates) }, tags: userStats?.tagCount ?? {}, loading };
    }
    const memos = context === "map" ? mapData?.pages.flatMap((page) => page.memos) : memosResponse?.memos;
    const dates: string[] = [];
    const tags: Record<string, number> = Object.create(null);
    for (const memo of memos ?? []) {
      if (memo.displayTime) dates.push(toDateString(timestampDate(memo.displayTime)));
      for (const tag of memo.tags) tags[tag] = (tags[tag] ?? 0) + 1;
    }
    return { statistics: { activityStats: countBy(dates) }, tags, loading };
  }, [context, userName, userStats, memosResponse, mapData, isLoadingUserStats, isLoadingMemos, isLoadingMap]);

  return data;
};
