import { userPreferences } from "./settings.svelte";
import { defaultPreview } from "./settings-intent";

export const defaultPreviewSettings = defaultPreview;
export const previewSettings = {
  get lines() {
    return (userPreferences.values.preview ?? defaultPreview).lines;
  },
  get skip() {
    return (userPreferences.values.preview ?? defaultPreview).skip;
  },
};
