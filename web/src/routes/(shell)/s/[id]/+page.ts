import type { PageLoad } from "./$types";
export const load: PageLoad = ({ params }) => ({
  target: { name: "terminal", id: params.id },
});
