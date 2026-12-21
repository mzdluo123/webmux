import { createContext, type Snippet } from "svelte";
export const [routeViews, provideRouteViews] = createContext<{
  shell: Snippet;
  standalone: Snippet;
  leaveShell: () => void;
}>();
