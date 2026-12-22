export const ROUTES = {
  ROOT: "/",
  ATTACHMENTS: "/attachments",
  INBOX: "/inbox",
  ARCHIVED: "/archived",
  SETTING: "/setting",
  EXPLORE: "/explore",
  MAP: "/map",
  CALENDAR: "/calendar",
  MEMORIES: "/memories",
  AUTH: "/auth",
} as const;

export const workspaceBirthdayPath = ROUTES.MEMORIES + "?birthday=workspace";

export type RouteKey = keyof typeof ROUTES;
export type RoutePath = (typeof ROUTES)[RouteKey];
