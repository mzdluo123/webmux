import type { Attachment } from "svelte/attachments";
import {
  extendReveal,
  revealDelay,
  type RevealPlan,
} from "../../domains/chat/text-reveal";
import { reducedMotionPreferred } from "../../platform/browser-chrome";

// Fades streaming prose in word by word. New text is wrapped in
// `[data-reveal]` spans whose staggered animation-delay follows the plan;
// layout is final at once, so auto-follow scrolling never waits on it.

// Plans outlive a row unmounting and remounting while the reply streams.
const plans = new Map<string, RevealPlan>();
const PLAN_LIMIT = 8;
// Code blocks and controls appear as they are; their text is not counted.
const SKIP = "pre, svg, button, [data-reveal-skip]";
const segmenter = new Intl.Segmenter(undefined, { granularity: "word" });
const blank = /^\s+$/;

function planFor(key: string): RevealPlan {
  let plan = plans.get(key);
  if (plan) return plan;
  plan = { shown: 0, ranges: [] };
  plans.set(key, plan);
  if (plans.size > PLAN_LIMIT) plans.delete(plans.keys().next().value!);
  return plan;
}

function textNodes(root: HTMLElement): Text[] {
  const walker = document.createTreeWalker(
    root,
    NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT,
    {
      acceptNode: (node) =>
        node instanceof Element
          ? node.matches(SKIP)
            ? NodeFilter.FILTER_REJECT
            : NodeFilter.FILTER_SKIP
          : NodeFilter.FILTER_ACCEPT,
    },
  );
  const nodes: Text[] = [];
  while (walker.nextNode()) nodes.push(walker.currentNode as Text);
  return nodes;
}

function wrap(node: Text, at: number, plan: RevealPlan, now: number) {
  const fragment = document.createDocumentFragment();
  let plain = "";
  let wrapped = false;
  for (const { segment, index } of segmenter.segment(node.data)) {
    const delay = revealDelay(plan, at + index, now);
    if (delay === undefined || blank.test(segment)) {
      plain += segment;
      continue;
    }
    if (plain) fragment.append(plain);
    plain = "";
    const span = document.createElement("span");
    span.dataset.reveal = "";
    span.style.animationDelay = `${Math.round(delay)}ms`;
    span.textContent = segment;
    fragment.append(span);
    wrapped = true;
  }
  if (!wrapped) return;
  if (plain) fragment.append(plain);
  node.replaceWith(fragment);
}

function reveal(root: HTMLElement, plan: RevealPlan) {
  const nodes = textNodes(root);
  const now = performance.now();
  let total = 0;
  for (const node of nodes) total += node.data.length;
  extendReveal(plan, total, now);
  const first = plan.ranges[0]?.from;
  if (first === undefined) return;
  let offset = 0;
  for (const node of nodes) {
    const at = offset;
    offset += node.data.length;
    // Spans already scheduled keep animating; re-rendered text is rewrapped
    // with the same schedule, so a fade in progress continues.
    if (offset <= first || node.parentElement?.hasAttribute("data-reveal"))
      continue;
    wrap(node, at, plan, now);
  }
}

/**
 * Attachment for a streaming reply: text present on first sight of `key`
 * and every later addition fades in. Disabled under reduced motion.
 */
export function revealStreamingText(key: string): Attachment<HTMLElement> {
  return (root) => {
    if (reducedMotionPreferred()) return;
    const plan = planFor(key);
    // Runs before paint, so new text never flashes in at full opacity.
    const observer = new MutationObserver(() => {
      reveal(root, plan);
      observer.takeRecords();
    });
    reveal(root, plan);
    observer.observe(root, {
      childList: true,
      subtree: true,
      characterData: true,
    });
    return () => observer.disconnect();
  };
}
