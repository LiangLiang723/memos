import { CakeIcon, CalendarDaysIcon, MapIcon, PaperclipIcon, SproutIcon } from "lucide-react";
import { Card } from "@/components/ui/card";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { useAuth } from "@/contexts/AuthContext";
import { useUpdateUserGeneralSetting } from "@/hooks/useUserQueries";
import { changeScope, type DataScope, dataViews, type ScopedView, scopeFor } from "@/lib/view-scope";
import { useTranslate } from "@/utils/i18n";
import SettingGroup from "./SettingGroup";

const icons = { attachments: PaperclipIcon, map: MapIcon, calendar: CalendarDaysIcon, memories: SproutIcon, birthday: CakeIcon };

export default function ViewScopeSettings() {
  const t = useTranslate();
  const { currentUser, userGeneralSetting } = useAuth();
  const mutation = useUpdateUserGeneralSetting(currentUser?.name);
  const personal = userGeneralSetting?.personalViews ?? [];
  const choices = [
    { value: "workspace", label: t("scope.workspace") },
    { value: "mine", label: t("scope.mine") },
  ] as const;
  const labels = {
    attachments: t("common.attachments"),
    map: t("common.map"),
    calendar: t("common.calendar"),
    memories: t("memory.title"),
    birthday: t("scope.birthday"),
  };
  const update = (view: ScopedView | "all", scope: DataScope) => {
    const personalViews = changeScope(personal, view, scope);
    mutation.mutate({ generalSetting: { personalViews }, updateMask: ["personal_views"] });
  };
  const all = personal.length === 0 ? "workspace" : personal.length === dataViews.length ? "mine" : "";
  return (
    <SettingGroup title={t("scope.title")} description={t("scope.description")} showSeparator>
      <Card className="divide-y">
        <div className="flex items-center justify-between gap-2 rounded-t-xl bg-muted/40 px-3 py-2">
          <span className="text-sm font-medium">{t("scope.all")}</span>
          <SegmentedControl<DataScope>
            size="sm"
            label={t("scope.all")}
            value={all}
            options={choices}
            disabled={mutation.isPending}
            onChange={(value) => update("all", value)}
          />
        </div>
        {dataViews.map((view) => {
          const Icon = icons[view];
          return (
            <div key={view} className="flex items-center justify-between gap-2 px-3 py-2">
              <span className="flex min-w-0 items-center gap-2 text-sm">
                <Icon className="size-4 shrink-0 text-muted-foreground" />
                {labels[view]}
              </span>
              <SegmentedControl<DataScope>
                size="sm"
                label={labels[view]}
                value={scopeFor(personal, view)}
                options={choices}
                disabled={mutation.isPending}
                onChange={(value) => update(view, value)}
              />
            </div>
          );
        })}
      </Card>
      {mutation.isError && (
        <p role="alert" className="text-sm text-destructive">
          {t("diary.actionFailed")}
        </p>
      )}
    </SettingGroup>
  );
}
