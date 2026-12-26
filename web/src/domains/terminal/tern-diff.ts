type Line = { number: number; text: string };
export type DiffRow = {
  header?: string;
  before?: Line;
  after?: Line;
  changed?: boolean;
};

// omp sends a unified patch even in split mode. Pair each deletion run
// with the additions immediately following it, never across a hunk boundary.
export function ternDiff(text: string, split: boolean) {
  const rows: DiffRow[] = [];
  let oldLine = 1;
  let newLine = 1;
  let pair = 0;
  for (const line of text.split("\n")) {
    if (line.startsWith("@@")) {
      const start = /^@@ -(\d+)(?:,\d+)? \+(\d+)/.exec(line);
      if (start) {
        oldLine = Number(start[1]);
        newLine = Number(start[2]);
      }
      rows.push({ header: line });
    } else if (line.startsWith("-")) {
      rows.push({
        before: { number: oldLine++, text: line.slice(1) },
        changed: true,
      });
      continue;
    } else if (line.startsWith("+")) {
      const after = { number: newLine++, text: line.slice(1) };
      const deletion = split && rows[pair];
      if (deletion) deletion.after = after;
      else rows.push({ after, changed: true });
      pair++;
      continue;
    } else if (line.startsWith(" ")) {
      const content = line.slice(1);
      rows.push({
        before: { number: oldLine++, text: content },
        after: { number: newLine++, text: content },
      });
    } else if (line) {
      rows.push({ header: line });
    }
    pair = rows.length;
  }
  return rows;
}
