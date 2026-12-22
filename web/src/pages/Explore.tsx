import { PlusIcon } from "lucide-react";
import { useState } from "react";
import MemoEditor from "@/components/MemoEditor";
import MemoView from "@/components/MemoView/MemoView";
import PagedMemoList from "@/components/PagedMemoList";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useMemoFilters, useMemoSorting } from "@/hooks";
import useCurrentUser from "@/hooks/useCurrentUser";
import { State } from "@/types/proto/api/v1/common_pb";
import { Memo, Visibility } from "@/types/proto/api/v1/memo_service_pb";
import { useTranslate } from "@/utils/i18n";

const Explore = () => {
  const t = useTranslate();
  const currentUser = useCurrentUser();
  const [editorOpen, setEditorOpen] = useState(false);

  // Determine visibility filter based on authentication status
  // - Logged-in users: Can see PUBLIC and PROTECTED memos
  // - Visitors: Can only see PUBLIC memos
  // Note: The backend is responsible for filtering stats based on visibility permissions.
  const visibilities = currentUser ? [Visibility.PUBLIC, Visibility.PROTECTED] : [Visibility.PUBLIC];

  // Build filter using unified hook (no creator scoping for Explore)
  const memoFilter = useMemoFilters({
    includeShortcuts: false,
    includePinned: false,
    visibilities,
  });

  // Get sorting logic using unified hook (no pinned sorting)
  const { listSort, orderBy } = useMemoSorting({
    pinnedFirst: false,
    state: State.NORMAL,
  });

  return (
    <div className="relative min-h-full w-full">
      <PagedMemoList
        renderer={(memo: Memo) => <MemoView key={`${memo.name}-${memo.updateTime}`} memo={memo} showCreator showVisibility compact />}
        listSort={listSort}
        orderBy={orderBy}
        filter={memoFilter}
        showCreator
      />

      {currentUser && (
        <Dialog open={editorOpen} onOpenChange={setEditorOpen}>
          <DialogTrigger asChild>
            <Button
              size="icon-lg"
              className="fixed bottom-6 right-6 z-20 rounded-full shadow-lg md:bottom-12 md:right-12"
              aria-label={t("editor.any-thoughts")}
            >
              <PlusIcon className="w-8 h-8" strokeWidth={3} />
            </Button>
          </DialogTrigger>
          <DialogContent
            size="2xl"
            aria-describedby={undefined}
            showCloseButton={false}
            className="border-0 shadow-none bg-transparent p-0 sm:p-0 md:p-0"
          >
            <DialogTitle className="sr-only">{t("editor.any-thoughts")}</DialogTitle>
            <MemoEditor
              placeholder={t("editor.any-thoughts")}
              cacheKey="explore-memo-editor"
              autoFocus
              onConfirm={() => setEditorOpen(false)}
            />
          </DialogContent>
        </Dialog>
      )}
    </div>
  );
};

export default Explore;
