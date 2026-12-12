import { createElement } from "react";
import { isTrustedIframeSrc } from "./constants";

export const TrustedIframe = (props: React.ComponentProps<"iframe">) => {
  if (typeof props.src !== "string" || !isTrustedIframeSrc(props.src)) {
    return null;
  }

  const { src, title, width, height, allowFullScreen } = props;
  return createElement("iframe", { src, title, width, height, allowFullScreen, loading: "lazy", referrerPolicy: "no-referrer" });
};
