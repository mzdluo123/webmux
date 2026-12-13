// Generic reactive state holder for feature contributions so `context.ts`
// keeps a non-circular dependency graph while remaining reactive inside `$derived`.
export function createContributionSlot<T>(initial: T) {
  let value = $state.raw<T>(initial);
  return {
    get(): T {
      return value;
    },
    set(next: T): void {
      value = next;
    },
  };
}
