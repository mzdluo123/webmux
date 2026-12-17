import type { PageLoad } from "./$types";
export const load: PageLoad = ({ params }) => ({
  target: { name: "handoff", sourceId: params.id },
});
