import { m } from "$lib/paraglide/messages.js";

export type SearchSpec = {
  search: string;
  caseSensitive: boolean;
  regexp: boolean;
  wholeWord: boolean;
};

export function emptySearchSpec(): SearchSpec {
  return {
    search: "",
    caseSensitive: false,
    regexp: false,
    wholeWord: false,
  };
}

/** Matching stops here; the status then reads `n / 5000+`. */
export const MATCH_LIMIT = 5000;

const WORD_CHAR = /[\p{L}\p{N}_]/u;

function isWordAt(text: string, index: number): boolean {
  if (index < 0 || index >= text.length) return false;
  return WORD_CHAR.test(text[index]!);
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function compileSearchRegExp(spec: SearchSpec): RegExp | undefined {
  let source = spec.regexp ? spec.search : escapeRegExp(spec.search);
  if (spec.regexp) {
    // Validate the raw pattern before wrapping with word boundaries.
    try {
      new RegExp(source);
    } catch {
      return undefined;
    }
  }
  if (spec.wholeWord) {
    source = `\\b(?:${source})\\b`;
  }
  const flags = spec.caseSensitive ? "gmu" : "gmiu";
  try {
    return new RegExp(source, flags);
  } catch {
    try {
      return new RegExp(source, spec.caseSensitive ? "gm" : "gmi");
    } catch {
      return undefined;
    }
  }
}

/**
 * The 1-based line of every match of `spec` in `lines` (each keeping its own
 * line terminator, as in FileDiffMetadata), in document order and capped at
 * MATCH_LIMIT. Empty or invalid queries match nothing.
 */
export function findMatchLines(
  lines: readonly string[],
  spec: SearchSpec,
): number[] {
  if (!spec.search) return [];
  const result: number[] = [];

  if (
    !spec.regexp &&
    !spec.search.includes("\n") &&
    !spec.search.includes("\r")
  ) {
    const needle = spec.caseSensitive ? spec.search : spec.search.toLowerCase();
    const step = needle.length;
    for (let i = 0; i < lines.length && result.length < MATCH_LIMIT; i++) {
      const rawLine = lines[i]!;
      const hay = spec.caseSensitive ? rawLine : rawLine.toLowerCase();
      let from = 0;
      while (result.length < MATCH_LIMIT) {
        const idx = hay.indexOf(needle, from);
        if (idx === -1) break;
        if (
          !spec.wholeWord ||
          (!isWordAt(hay, idx - 1) && !isWordAt(hay, idx + step))
        ) {
          result.push(i + 1);
        }
        from = idx + step;
      }
    }
    return result;
  }

  const re = compileSearchRegExp(spec);
  if (!re) return [];
  const text = lines.join("");
  let lineNum = 1;
  let scanPos = 0;
  while (result.length < MATCH_LIMIT) {
    const match = re.exec(text);
    if (!match) break;
    const at = match.index;
    while (scanPos < at) {
      const nl = text.indexOf("\n", scanPos);
      if (nl === -1 || nl >= at) break;
      lineNum++;
      scanPos = nl + 1;
    }
    scanPos = at;
    result.push(lineNum);
    if (match[0].length === 0) {
      re.lastIndex = at + 1;
      if (re.lastIndex > text.length) break;
    }
  }
  return result;
}

/**
 * The current position within one particular match list. A cursor only
 * applies to the list it was created for: once the query or searched text
 * changes, a new list is computed and the position starts over.
 */
export type MatchCursor = { matches: readonly number[]; index: number };

/** The current match index in `matches`, or -1 before the first step. */
export function matchIndex(
  cursor: MatchCursor | undefined,
  matches: readonly number[],
): number {
  return cursor?.matches === matches ? cursor.index : -1;
}

/**
 * Moves to the next (1) or previous (-1) match, wrapping at both ends. Before
 * the first step, next selects the first match and previous the last one.
 * Returns undefined when there is nothing to move to.
 */
export function stepMatch(
  cursor: MatchCursor | undefined,
  matches: readonly number[],
  direction: 1 | -1,
): MatchCursor | undefined {
  if (!matches.length) return;
  const index = matchIndex(cursor, matches);
  const current = index < 0 && direction < 0 ? 0 : index;
  return {
    matches,
    index: (current + direction + matches.length) % matches.length,
  };
}

/** `n / total` (with `+` once capped), or 无匹配. */
export function matchStatus(
  cursor: MatchCursor | undefined,
  matches: readonly number[],
): string {
  if (!matches.length) return m.s5_no_search_matches();
  const capped = matches.length === MATCH_LIMIT ? "+" : "";
  return `${matchIndex(cursor, matches) + 1} / ${matches.length}${capped}`;
}

/** Moves one step and returns the line to reveal, when there is one. */
export function stepMatchLine(
  cursor: MatchCursor | undefined,
  matches: readonly number[],
  direction: 1 | -1,
): { cursor: MatchCursor; line: number } | undefined {
  const next = stepMatch(cursor, matches, direction);
  if (!next) return;
  const line = matches[next.index];
  if (line === undefined) return;
  return { cursor: next, line };
}

/** The plain cursor fields a reader state stores for this match list. */
export function captureCursor(
  cursor: MatchCursor | undefined,
  matches: readonly number[],
) {
  return cursor && cursor.matches === matches
    ? { cursor: { matches: [...cursor.matches], index: cursor.index } }
    : {};
}

/** A stored cursor only applies to the match list it was made for. */
export function restoreCursor(
  cursor: MatchCursor | undefined,
  matches: readonly number[],
): MatchCursor | undefined {
  return cursor &&
    cursor.matches.length === matches.length &&
    cursor.matches.every((line, index) => line === matches[index])
    ? { matches, index: cursor.index }
    : undefined;
}
