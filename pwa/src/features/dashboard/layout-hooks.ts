import { useDomain } from "../../shared/react/use-domain";
import { layoutStore } from "./layout-store";

/** React snapshot of the tab layouts. */
export function useLayouts() {
  return useDomain(layoutStore);
}
