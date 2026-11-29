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
const collapsedProjectsSchema = z.array(z.string());

function readCollapsedProjects() {
  try {
    return new SvelteSet(
      collapsedProjectsSchema.parse(
        JSON.parse(stored(projectStorageKey, "[]")),
      ),
    );
  } catch {
    return new SvelteSet<string>();
  }
}

let collapsedProjects = $state(readCollapsedProjects());
onActiveHostChange(() => {
  collapsedProjects = readCollapsedProjects();
  setQueueFilter("all");
  queueView = "composer";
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
  isProjectOpen(id: string) {
    return !(
      queueFilter !== "all" ? collapsedFilteredProjects : collapsedProjects
    ).has(id);
  },
  setProjectOpen(id: string, open: boolean) {
    const projects =
      queueFilter !== "all" ? collapsedFilteredProjects : collapsedProjects;
    if (open) projects.delete(id);
    else projects.add(id);
    if (queueFilter === "all")
      store(projectStorageKey, JSON.stringify([...projects]));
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
