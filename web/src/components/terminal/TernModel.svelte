<script lang="ts">
  import { onMount } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { Button } from "$lib/components/ui/button";
  import {
    AmbientLight,
    DirectionalLight,
    PerspectiveCamera,
    Scene,
    WebGLRenderer,
  } from "three";
  import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js";
  import { loadModel, disposeModel } from "../../domains/terminal/tern-model";
  let {
    blob,
    path,
    read,
  }: { blob: Blob; path: string; read: (path: string) => Promise<Blob> } =
    $props();
  let canvas: HTMLCanvasElement = $state()!;
  let controls = $state.raw<OrbitControls>();
  let failed = $state(false);
  onMount(() => {
    const controller = new AbortController();
    const { signal } = controller;
    let renderer: WebGLRenderer | undefined;
    let observer: ResizeObserver | undefined;
    let model: Awaited<ReturnType<typeof loadModel>> | undefined;
    function clear() {
      observer?.disconnect();
      controls?.dispose();
      if (model) {
        model.release();
        disposeModel(model.group);
        model = undefined;
      }
      renderer?.dispose();
      renderer = undefined;
    }
    void (async () => {
      try {
        model = await loadModel(path, blob, read, signal);
        if (signal.aborted) {
          clear();
          return;
        }
        const scene = new Scene();
        const camera = new PerspectiveCamera(45, 1, 0.01, 100);
        const light = new DirectionalLight(undefined, 2);
        light.position.set(3, 5, 4);
        scene.add(model.group, new AmbientLight(undefined, 1.6), light);
        renderer = new WebGLRenderer({ canvas, alpha: true, antialias: true });
        renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
        camera.position.set(0, 0, 3);
        controls = new OrbitControls(camera, canvas);
        controls.minDistance = 0.1;
        controls.maxDistance = 50;
        const draw = () => renderer?.render(scene, camera);
        controls.addEventListener("change", draw);
        observer = new ResizeObserver(() => {
          if (!canvas.clientWidth || !canvas.clientHeight) return;
          camera.aspect = canvas.clientWidth / canvas.clientHeight;
          camera.zoom = Math.min(1, camera.aspect);
          camera.updateProjectionMatrix();
          renderer?.setSize(canvas.clientWidth, canvas.clientHeight, false);
          draw();
        });
        observer.observe(canvas);
      } catch {
        clear();
        if (!signal.aborted) failed = true;
      }
    })();
    return () => {
      controller.abort();
      clear();
    };
  });
</script>

{#if failed}<span role="alert" class="text-xs text-destructive"
    >{m.s4_tern_no_preview()}</span
  >
{:else}
  <div class="relative size-full">
    <canvas bind:this={canvas} class="size-full touch-none" aria-label={path}
    ></canvas>
    <div class="absolute top-1 right-1">
      {#if controls}<Button
          variant="outline"
          size="sm"
          onclick={() => controls?.reset()}>{m.s5_reset()}</Button
        >{:else}<span role="status">{m.s5_loading()}</span>{/if}
    </div>
  </div>
{/if}
