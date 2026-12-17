export function sessionEffects(start: () => void) {
  return $effect.root(start);
}
