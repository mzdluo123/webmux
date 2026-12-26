<script lang="ts" module>
  import IconAdjustments from "~icons/tabler/adjustments";
  import IconArrowRight from "~icons/tabler/arrow-right";
  import IconBolt from "~icons/tabler/bolt";
  import IconBrain from "~icons/tabler/brain";
  import IconBug from "~icons/tabler/bug";
  import IconCheck from "~icons/tabler/check";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import IconChevronUp from "~icons/tabler/chevron-up";
  import IconChevronDown from "~icons/tabler/chevron-down";
  import IconTextWrap from "~icons/tabler/text-wrap";
  import IconSpace from "~icons/tabler/space";
  import IconClipboard from "~icons/tabler/clipboard";
  import IconClock from "~icons/tabler/clock";
  import IconCode from "~icons/tabler/code";
  import IconCopy from "~icons/tabler/copy";
  import IconCpu from "~icons/tabler/cpu";
  import IconDatabase from "~icons/tabler/database";
  import IconEdit from "~icons/tabler/edit";
  import IconFiles from "~icons/tabler/files";
  import IconFolder from "~icons/tabler/folder";
  import IconGauge from "~icons/tabler/gauge";
  import IconGitBranch from "~icons/tabler/git-branch";
  import IconHistory from "~icons/tabler/history";
  import IconKeyboard from "~icons/tabler/keyboard";
  import IconList from "~icons/tabler/list";
  import IconLock from "~icons/tabler/lock";
  import IconMathPi from "~icons/tabler/math-pi";
  import IconMessage from "~icons/tabler/message";
  import IconPackage from "~icons/tabler/package";
  import IconPalette from "~icons/tabler/palette";
  import IconPlug from "~icons/tabler/plug";
  import IconPlus from "~icons/tabler/plus";
  import IconRobot from "~icons/tabler/robot";
  import IconSearch from "~icons/tabler/search";
  import IconSettings from "~icons/tabler/settings";
  import IconSparkles from "~icons/tabler/sparkles";
  import IconRefresh from "~icons/tabler/refresh";
  import IconRewindBackward from "~icons/tabler/player-track-prev";
  import IconTerminal from "~icons/tabler/terminal-2";
  import IconTool from "~icons/tabler/tool";
  import IconWorld from "~icons/tabler/world";
  import IconX from "~icons/tabler/x";

  const glyphs = {
    action: IconArrowRight,
    advisor: IconBrain,
    agents: IconRobot,
    appearance: IconPalette,
    bash: IconTerminal,
    branch: IconGitBranch,
    bug: IconBug,
    check: IconCheck,
    chev: IconChevronRight,
    "chev-up": IconChevronUp,
    "chev-down": IconChevronDown,
    "corner-down-right": IconTextWrap,
    type: IconSpace,
    clipboard: IconClipboard,
    clock: IconClock,
    close: IconX,
    code: IconCode,
    context: IconGauge,
    copy: IconCopy,
    cpu: IconCpu,
    edit: IconEdit,
    extension: IconPlug,
    fast: IconBolt,
    files: IconFiles,
    folder: IconFolder,
    gauge: IconGauge,
    gear: IconSettings,
    globe: IconWorld,
    hammer: IconTool,
    history: IconHistory,
    interaction: IconMessage,
    keyboard: IconKeyboard,
    list: IconList,
    lock: IconLock,
    mcp: IconPlug,
    memory: IconDatabase,
    model: IconCpu,
    omp: IconMathPi,
    package: IconPackage,
    path: IconFolder,
    pencil: IconEdit,
    plan: IconList,
    plugins: IconPlug,
    plus: IconPlus,
    prompt: IconMessage,
    provider: IconCpu,
    refresh: IconRefresh,
    rewind: IconRewindBackward,
    scratch: IconFolder,
    search: IconSearch,
    settings: IconAdjustments,
    shell: IconTerminal,
    terminal: IconTerminal,
    thinking: IconBrain,
    tool: IconTool,
    tools: IconTool,
    web: IconWorld,
    x: IconX,
  };
</script>

<script lang="ts">
  let { name }: { name: string } = $props();
  const key = $derived(name.split(/[.:]/, 1)[0] ?? "");
  const Glyph = $derived(
    Object.hasOwn(glyphs, key)
      ? glyphs[key as keyof typeof glyphs]
      : IconSparkles,
  );
</script>

<Glyph class="size-4 shrink-0" aria-hidden="true" />
