import useCurrentUser from "@/hooks/useCurrentUser";
import { useMemoFilters } from "@/hooks/useMemoFilters";
import { useInfiniteMemos } from "@/hooks/useMemoQueries";
import { useViewScope } from "@/hooks/useViewScope";
import { State } from "@/types/proto/api/v1/common_pb";

export function useWorkspaceMapFilters() {
  const user = useCurrentUser();
  const scope = useViewScope("map");
  const filter = useMemoFilters();
  return { creator: scope === "mine" ? user?.name : undefined, filter };
}

export function useMapMemos({ creator, filter }: { creator?: string; filter?: string }, enabled = true) {
  const viewer = useCurrentUser();
  const creatorId = creator?.match(/^users\/(\d+)$/)?.[1];
  const conditions = ["has_location"];
  if (creatorId) conditions.push(`creator_id == ${creatorId}`);
  if (filter) conditions.push(`(${filter})`);
  return useInfiniteMemos(
    { state: State.NORMAL, orderBy: "display_time desc", pageSize: 1000, filter: conditions.join(" && ") },
    { enabled: enabled && (!creator || !!creatorId), viewer: viewer?.name ?? "anonymous" },
  );
}
