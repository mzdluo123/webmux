/// <reference types="unplugin-icons/types/svelte" />
import "svelte/elements";

declare module "svelte/elements" {
  interface HTMLTextareaAttributes {
    autocorrect?: "on" | "off";
  }
}
declare module "svelte/elements" {
  interface SvelteWindowAttributes {
    "onwebmux:navigated"?: () => void;
  }
}

declare global {
  namespace App {
    interface PageData {
      target?: import("./hooks/shared/route").Route;
    }
  }
}
