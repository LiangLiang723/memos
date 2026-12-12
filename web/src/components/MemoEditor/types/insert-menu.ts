import type { LatLngLiteral } from "leaflet";

export interface LocationState {
  placeholder: string;
  position?: LatLngLiteral;
  latInput: string;
  lngInput: string;
}
