// Frontend architecture guard: import direction between layers.
// Run with `pnpm arch:deps`. See docs/frontend-architecture.md.
//
// Layers: App -> features (composition) -> pages/components -> hooks -> domains
// -> platform/contracts. Feature entries may compose existing views, never the reverse.
// Type-only dependencies obey the same boundaries as runtime imports.

const generatedUI = require("./ui-generated-files.json");
const GENERATED_UI = `^(?:${generatedUI
  .map((file) =>
    `src/lib/components/ui/${file}`.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"),
  )
  .join("|")})$`;

const PRIMITIVES = "node_modules/(bits-ui|vaul-svelte|paneforge)/";
const VARIANTS = "node_modules/(tailwind-variants|class-variance-authority)/";

// Explicit topic edges prevent an acyclic but ever-more-coupled domain graph.
const DOMAIN_DEPENDENCIES = {
  settings: [],
  sessions: ["settings"],
  workspace: ["settings", "sessions"],
  terminal: ["settings", "sessions"],
  notifications: ["sessions"],
  code: ["terminal"],
  chat: [],
};

/** @type {import('dependency-cruiser').IConfiguration} */
module.exports = {
  forbidden: [
    {
      name: "transcript-presentation-only",
      severity: "error",
      comment:
        "Shared transcript components receive display values, not session controllers, protocol documents or events.",
      from: {
        path: "^src/components/shared/(TranscriptRule|UserMessage)\\.svelte$",
      },
      to: {
        path: "^src/(hooks|platform|contracts|domains|components/(terminal|chat))/",
      },
    },
    {
      name: "independent-chat-transports",
      severity: "error",
      comment:
        "Only session coordination selects between ACP and the terminal stream.",
      from: { path: "^src/(hooks|components)/chat/" },
      to: {
        path: "^src/(hooks/terminal/(tern-|terminal-socket)|components/terminal/(Tern|picker/|charts/))",
      },
    },
    {
      name: "terminal-stream-is-not-acp",
      severity: "error",
      comment: "Tern, replay and terminal control do not depend on ACP.",
      from: {
        path: "^src/(hooks/terminal/|components/terminal/(Tern|picker/|charts/))",
      },
      to: { path: "^src/((components|hooks|domains)/chat/|platform/chat-api)" },
    },
    {
      name: "tern-renderers-use-view",
      severity: "error",
      comment:
        "Leaf views emit intents. The surface controller owns subscriptions, revision checks and acknowledgements.",
      from: {
        path: "^src/components/terminal/(Tern|tern-|picker/|charts/)",
        pathNot: "^src/components/terminal/TernSurface\\.svelte$",
      },
      to: {
        path: "^src/(hooks/(sessions/|terminal/(tern-(surface|transport)|terminal-socket))|platform/(api|ws))",
      },
    },
    {
      name: "replay-independent-of-surface",
      severity: "error",
      comment:
        "PTY replay consumes bytes and positions, independent of the structured overlay and socket lifetime.",
      from: { path: "^src/hooks/terminal/terminal-replay\\." },
      to: {
        path: "^src/(hooks/terminal/(tern-|terminal-socket\\.svelte)|platform/ws)",
      },
    },
    ...Object.entries(DOMAIN_DEPENDENCIES).map(([topic, dependencies]) => ({
      name: `${topic}-dependency-boundary`,
      severity: /** @type {const} */ ("error"),
      comment:
        "Keep domain dependencies explicit; coordinate unrelated topics in hooks.",
      from: { path: `^src/domains/${topic}/` },
      to: {
        path: "^src/domains/",
        pathNot: `^src/domains/(${[topic, ...dependencies].join("|")})/`,
      },
    })),
    {
      name: "no-circular",
      severity: "error",
      comment:
        "Import cycles blur ownership; move the shared part down a layer.",
      // shadcn-svelte barrels re-export their own parts; that cycle is generated.
      from: { pathNot: GENERATED_UI },
      to: { circular: true },
    },
    {
      name: "no-unresolved",
      severity: "error",
      comment: "Moved modules must resolve; update every consumer, not a shim.",
      from: {},
      // Vite resolves virtual icons, Paraglide virtual messages, and this package worker resource query.
      to: {
        couldNotResolve: true,
        pathNot: [
          "^~icons/",
          "^\\./\\$types$",
          "^\\$app/(navigation|state)$",
          "^virtual:paraglide/",
          "^@pierre/diffs/worker/worker\\.js\\?worker$",
        ],
      },
    },
    {
      name: "contracts-are-independent",
      severity: "error",
      comment: "Wire schemas cannot depend on runtime or business state.",
      from: { path: "^src/contracts/" },
      to: { path: "^src/", pathNot: "^src/(contracts/|lib/paraglide/)" },
    },
    {
      name: "platform-does-not-know-domains",
      severity: "error",
      comment:
        "Browser/network infrastructure must remain reusable across domains.",
      from: { path: "^src/platform/" },
      to: { path: "^src/", pathNot: "^src/(platform|contracts|lib)/" },
    },
    {
      name: "platform-does-not-render",
      severity: "error",
      comment: "Infrastructure owns browser I/O, not UI rendering.",
      from: { path: "^src/platform/" },
      to: { path: "\\.svelte$" },
    },
    {
      name: "ui-is-a-leaf",
      severity: "error",
      comment:
        "Design-system components must not depend on business code; " +
        "otherwise they cannot be reused or regenerated safely.",
      from: { path: "^src/lib/components/ui/" },
      to: { path: "^src/", pathNot: "^src/lib/" },
    },
    {
      name: "lib-is-framework-free",
      severity: "error",
      comment:
        "src/lib helpers must remain independent of application and domain code.",
      from: { path: "^src/lib/", pathNot: "^src/lib/components/ui/" },
      to: { path: "^src/", pathNot: "^src/lib/" },
    },
    {
      name: "only-app-composes-pages",
      severity: "error",
      comment:
        "Pages are composed by App or built-in feature entries; share state below composition.",
      from: { pathNot: "^src/(App\\.svelte|app/|routes/|pages/|features/)" },
      to: { path: "^src/pages/" },
    },
    {
      name: "components-do-not-know-pages",
      severity: "error",
      comment:
        "Shared components receive page state through props, not page imports.",
      from: { path: "^src/components/" },
      to: { path: "^src/pages/" },
    },
    {
      name: "components-do-not-know-app",
      severity: "error",
      comment: "Application orchestration belongs above reusable components.",
      from: { path: "^src/components/" },
      to: { path: "^src/app/" },
    },
    {
      name: "hooks-do-not-render",
      severity: "error",
      comment:
        "Hooks own resources and state; rendering belongs to components and pages.",
      from: { path: "^src/hooks/" },
      to: { path: "\\.svelte$" },
    },
    {
      name: "hooks-do-not-know-composition",
      severity: "error",
      comment:
        "Resource controllers cannot depend on app or visual composition.",
      from: { path: "^src/hooks/" },
      to: { path: "^src/(app|features|components|pages)/" },
    },
    {
      name: "domain-does-not-render",
      severity: "error",
      comment:
        "Domain algorithms and state must not depend on application composition.",
      from: { path: "^src/domains/" },
      to: { path: "(^src/(app|features|hooks|components|pages)/|\\.svelte$)" },
    },
    {
      name: "features-are-composition-only",
      severity: "error",
      comment:
        "Built-in feature UI is composed by the app and visual hosts, not infrastructure or domain code.",
      from: { path: "^src/(platform|contracts|domains|hooks|lib)/" },
      to: { path: "^src/features/" },
    },
    {
      name: "core-does-not-load-feature-implementations",
      severity: "error",
      comment:
        "Core visual hosts consume typed lazy contributions; optional implementations must remain behind the local import map.",
      from: {
        path: "^src/(App\\.svelte|pages/(SessionList|Terminal)\\.svelte|components/shell/(AppShell|AppSidebar|SidebarFooter|SessionSwitcher)\\.svelte|hooks/sessions/session-list\\.svelte\\.ts)$",
      },
      to: {
        path: "^src/(pages/(Handoff|GitWorkbench|WorkspaceSessionList|CodePopout|TailscaleSettingsPage|TunnelSettingsPage|ForwardAuth)\\.svelte|components/(chat|code|workspace|notifications)/|components/terminal/(Tern|picker/|charts/)|hooks/(workspace|chat)/|domains/(chat|notifications)/)",
        dependencyTypesNot: ["type-only"],
      },
    },
    {
      name: "primitives-only-in-ui",
      severity: "error",
      comment:
        "Headless primitives are wrapped only in src/lib/components/ui " +
        "(backs up the ESLint no-restricted-imports rule).",
      from: { pathNot: "^src/lib/components/ui/" },
      to: { path: PRIMITIVES },
    },
    {
      name: "variants-only-in-ui",
      severity: "error",
      comment:
        "Variant helpers define looks only in src/lib/components/ui; add a variant there.",
      from: { pathNot: "^src/lib/components/ui/" },
      to: { path: VARIANTS },
    },
    {
      name: "no-orphans",
      severity: "error",
      comment:
        "An unused module is usually a leftover after a rewrite; delete it.",
      from: {
        orphan: true,
        pathNot: [
          "\\.d\\.ts$",
          "^src/routes/.*\\+(layout|page)\\.(ts|svelte)$",
          GENERATED_UI, // registry components generated on demand
          "^src/lib/paraglide/", // generated by paraglide-js
          "\\.css$",
        ],
      },
      to: {},
    },
  ],
  options: {
    doNotFollow: { path: "node_modules" },
    exclude: { path: "^(dist|storybook-static)/" },
    tsConfig: { fileName: "tsconfig.arch.json" },
    tsPreCompilationDeps: true,
    enhancedResolveOptions: {
      exportsFields: ["exports"],
      conditionNames: [
        "import",
        "require",
        "node",
        "default",
        "types",
        "svelte",
      ],
      extensions: [".ts", ".js", ".svelte"],
    },
    reporterOptions: { text: { highlightFocused: true } },
  },
};
