/** Share the immutable module, but scope load errors to the committed target. */
export function createSessionPageLoader<T>(options: {
  load: () => Promise<T>;
  shouldLoad: () => boolean;
  revision: () => number;
  pageLabel: () => string;
}) {
  let pending: Promise<T> | undefined;
  let loaded = $state.raw<T>();
  let error = $state("");
  let attempt = $state(0);
  function fetchModule() {
    return (pending ??= options.load().catch((reason: unknown) => {
      pending = undefined;
      throw reason;
    }));
  }
  $effect(() => {
    void attempt;
    const revision = options.revision();
    error = "";
    if (!options.shouldLoad() || loaded) return;
    let live = true;
    void fetchModule().then(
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
      void fetchModule().catch(() => undefined);
    },
    retry() {
      attempt++;
    },
  };
}
