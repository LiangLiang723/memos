import MemoFilters from "@/components/MemoFilters";
import UserMemoMap from "@/components/UserMemoMap";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useWorkspaceMapFilters } from "@/hooks/useMapMemos";

const WorkspaceMap = () => {
  const user = useCurrentUser();
  const filters = useWorkspaceMapFilters();
  if (!user) return null;

  return (
    <div className="flex flex-col w-full h-[calc(100dvh-3rem)] md:h-[calc(100dvh-4rem)]">
      <MemoFilters />
      <UserMemoMap key={user.name + (filters.creator ?? "")} {...filters} className="flex-1" />
    </div>
  );
};

export default WorkspaceMap;
