// Set when a sync cancelled this browser's push subscription because the
// server's key changed. Later syncs find no subscription and report nothing,
// so the notice stays until the user dismisses it or turns push on again.
let visible = $state(false);

export const pushKeyNotice = {
  get visible(): boolean {
    return visible;
  },
};

export function showPushKeyNotice(): void {
  visible = true;
}

export function dismissPushKeyNotice(): void {
  visible = false;
}
