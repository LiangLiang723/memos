import { clearAccessToken } from "@/auth-state";
import { ROUTES, workspaceBirthdayPath } from "@/router/routes";

const PUBLIC_ROUTES = [
  ROUTES.AUTH, // Authentication pages
  ROUTES.EXPLORE, // Explore page
  "/u/", // User profile pages (dynamic)
  "/memos/", // Individual memo detail pages (dynamic)
] as const;

function isPublicRoute(path: string): boolean {
  return PUBLIC_ROUTES.some((route) => path.startsWith(route));
}

// Only accept known internal destinations after login.
export function postLoginRoute() {
  return new URLSearchParams(window.location.search).get("birthday") === "workspace" ? workspaceBirthdayPath : ROUTES.ROOT;
}

export function redirectOnAuthFailure(forceRedirect = false): void {
  const currentPath = window.location.pathname;

  // Already on auth page, nothing to do.
  if (currentPath.startsWith(ROUTES.AUTH)) {
    return;
  }

  // Don't redirect if it's a public route (unless forced, e.g. public visibility is disallowed).
  if (!forceRedirect && isPublicRoute(currentPath)) {
    return;
  }

  clearAccessToken();
  const birthday = currentPath === ROUTES.MEMORIES && new URLSearchParams(window.location.search).get("birthday") === "workspace";
  window.location.replace(birthday ? ROUTES.AUTH + "?birthday=workspace" : ROUTES.AUTH);
}
