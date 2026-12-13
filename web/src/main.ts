import { initializeLocale } from "$lib/locale";
import { mount } from "svelte";
import App from "./App.svelte";
import { initializeTheme } from "./hooks/settings/theme";
import { watchFrontendBuild } from "./platform/build-version";
import { trackInstallation } from "./platform/install.svelte";
import "./styles.css";

initializeLocale();
initializeTheme();
trackInstallation();
watchFrontendBuild();
mount(App, { target: document.getElementById("app")! });
