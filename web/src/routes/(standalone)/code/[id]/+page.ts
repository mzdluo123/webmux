import type { PageLoad } from "./$types";
export const load: PageLoad = ({ params }) => ({
  target: { name: "code", id: params.id },
});
