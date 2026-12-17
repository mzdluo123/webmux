/** Share the immutable module, but scope load errors to the committed target. */
export function createSessionPageLoader<T>(options: {
  load: () => Promise<T>;
  shouldLoad: () => boolean;
  revision: () => number;
  pageLabel: () => string;
}) {
  let loaded = $state.raw<T>();
  let error = $state("");
  $effect(() => {
    const revision = options.revision();
    error = "";
    if (!options.shouldLoad() || loaded) return;
    let live = true;
    void options.load().then(
      (mod) => {
        if (live && revision === options.revision()) loaded = mod;
      },
      () => {
        if (live && revision === options.revision())
          error = options.pageLabel();
      },
    );
    return () => {
      live = false;
    };
  });
  return {
    get module() {
      return loaded;
    },
    get error() {
      return error;
    },
    preload() {
      void options.load().catch(() => undefined);
    },
    retry() {
      // Browsers cache rejected dynamic imports for the lifetime of a document.
      location.reload();
    },
  };
}
