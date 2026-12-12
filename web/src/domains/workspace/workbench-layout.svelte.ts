import { SvelteSet } from "svelte/reactivity";
import { z } from "zod";
import { onActiveHostChange, store, stored } from "../../platform/storage";

const layoutSchema = z.enum(["queue", "workspaces"]);
type WorkbenchLayout = z.infer<typeof layoutSchema>;
type QueueView = "composer" | "queue";
export type QueueFilter = "all" | "unread" | "attention";
let layout = $state(
  layoutSchema.safeParse(stored("workbenchLayout")).data ?? "queue",
);
let queueView = $state<QueueView>("composer");
let queueFilter = $state<QueueFilter>("all");
const collapsedFilteredProjects = new SvelteSet<string>();

function setQueueFilter(value: QueueFilter) {
  if (value !== "all") queueView = "queue";
  if (value === queueFilter) return;
  queueFilter = value;
  collapsedFilteredProjects.clear();
}

const projectStorageKey = "workbenchCollapsedProjects";
const unifiedProjectStorageKey = "unifiedCollapsedProjects";
const collapsedProjectsSchema = z.array(z.string());

function readCollapsedProjects(key = projectStorageKey) {
  try {
    return new SvelteSet(
      collapsedProjectsSchema.parse(JSON.parse(stored(key, "[]"))),
    );
  } catch {
    return new SvelteSet<string>();
  }
}

let collapsedProjects = $state(readCollapsedProjects(projectStorageKey));
let unifiedCollapsedProjects = $state(
  readCollapsedProjects(unifiedProjectStorageKey),
);
onActiveHostChange(() => {
  collapsedProjects = readCollapsedProjects(projectStorageKey);
});

export const workbenchLayout = {
  get value() {
    return layout;
  },
  set value(next: WorkbenchLayout) {
    layout = next;
    store("workbenchLayout", next);
  },
  get queueView() {
    return queueView;
  },
  set queueView(next: QueueView) {
    queueView = next;
  },
  isProjectOpen(id: string, unified = false) {
    return !(
      queueFilter !== "all"
        ? collapsedFilteredProjects
        : unified
          ? unifiedCollapsedProjects
          : collapsedProjects
    ).has(id);
  },
  setProjectOpen(id: string, open: boolean, unified = false) {
    const projects =
      queueFilter !== "all"
        ? collapsedFilteredProjects
        : unified
          ? unifiedCollapsedProjects
          : collapsedProjects;
    if (open) projects.delete(id);
    else projects.add(id);
    if (queueFilter === "all")
      store(
        unified ? unifiedProjectStorageKey : projectStorageKey,
        JSON.stringify([...projects]),
      );
  },
  get queueFilter() {
    return queueFilter;
  },
  set queueFilter(value: QueueFilter) {
    setQueueFilter(value);
  },
  get attentionOnly() {
    return queueFilter === "attention";
  },
  set attentionOnly(value: boolean) {
    setQueueFilter(value ? "attention" : "all");
  },
  get unreadOnly() {
    return queueFilter === "unread";
  },
};
