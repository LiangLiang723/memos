import { type ComponentProps, lazy, Suspense } from "react";

const MapView = lazy(() => import("./LocationPicker"));

export default function LazyLocationPicker(props: ComponentProps<typeof MapView>) {
  return (
    <Suspense fallback={<div aria-busy="true" className="h-72 w-full animate-pulse bg-muted" />}>
      <MapView {...props} />
    </Suspense>
  );
}
