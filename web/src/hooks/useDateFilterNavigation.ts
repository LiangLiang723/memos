import { useCallback } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { stringifyFilters, useMemoFilterContext } from "@/contexts/MemoFilterContext";

export const useDateFilterNavigation = (targetPath?: string) => {
  const navigate = useNavigate();
  const location = useLocation();
  const { filters } = useMemoFilterContext();

  const filterByDate = useCallback(
    (date: string) => {
      const nextFilters = [...filters.filter((filter) => filter.factor !== "displayTime"), { factor: "displayTime" as const, value: date }];
      const basePath = targetPath ?? location.pathname;

      const params = new URLSearchParams(location.search);
      const query = stringifyFilters(nextFilters);
      if (basePath === location.pathname && params.get("filter") === query && !location.hash) return;
      params.set("filter", query);
      navigate(`${basePath}?${params.toString()}`);
    },
    [filters, targetPath, location.pathname, location.search, location.hash, navigate],
  );

  const jumpToDate = useCallback(
    (date: string) => {
      const basePath = targetPath ?? location.pathname;

      if (basePath !== location.pathname) {
        navigate(`${basePath}${location.search}#date=${date}`);
        return;
      }

      if (location.hash === `#date=${date}`) {
        window.dispatchEvent(new CustomEvent("memos:jump-to-date", { detail: { date, instant: true } }));
      } else {
        navigate({ pathname: basePath, search: location.search, hash: `date=${date}` }, { preventScrollReset: true });
      }
    },
    [navigate, location.pathname, location.search, location.hash, targetPath],
  );

  return {
    filterByDate,
    jumpToDate,
  };
};
