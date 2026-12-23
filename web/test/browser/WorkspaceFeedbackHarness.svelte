<script lang="ts">
  import RenderBoundary from "../../src/components/shared/RenderBoundary.svelte";
  import NoticeStack from "../../src/components/shared/NoticeStack.svelte";
  import { provideNoticeStack } from "../../src/components/shared/notice-stack";
  import AppOverlays from "../../src/components/shell/AppOverlays.svelte";
  import { createUploadFailures } from "../../src/components/shell/upload-failures";
  import FeatureLoadNotices from "../../src/features/FeatureLoadNotices.svelte";
  import LazyModule from "../../src/components/shared/LazyModule.svelte";
  import { StripNotice } from "$lib/components/ui/strip-notice";

  let { crash = false }: { crash?: boolean } = $props();
  const notices = provideNoticeStack();
  const uploads = createUploadFailures();
  let attempts = 0;
  function renderPage() {
    if (attempts++ === 0) throw new Error("secret-token");
    return "已恢复";
  }
  async function unavailable(): Promise<string> {
    throw new Error("unavailable");
  }
</script>

{#if crash}
  <nav>会话导航</nav>
  <RenderBoundary><main>{renderPage()}</main></RenderBoundary>
{:else}
  <AppOverlays ready {uploads} />
  <FeatureLoadNotices errors={{ workspace: "工作区不可用" }} />
  <LazyModule floating load={unavailable} label="扩展">
    {#snippet children(result)}{result}{/snippet}
  </LazyModule>
  <button
    onclick={() => {
      uploads.report("session1", "图片读取失败");
      uploads.report("session2", "目录读取失败");
      uploads.report("session1", "上传超时");
    }}>上传</button
  >
  <StripNotice error="地址已占用" label="转发">端口 8080</StripNotice>
  <div class="fixed inset-x-0 bottom-0 h-32" data-bottom-dock>输入区</div>
  <NoticeStack items={notices} />
{/if}
