export type DiffRowKind = "equal" | "add" | "del" | "change" | "skip";

export type SideBySideDiffRow = {
  kind: DiffRowKind;
  leftLine?: number;
  rightLine?: number;
  leftText: string;
  rightText: string;
  skippedCount?: number;
};

export type DiffSummary = {
  rows: SideBySideDiffRow[];
  added: number;
  removed: number;
  unchanged: number;
};

type RawOp = {
  kind: "equal" | "add" | "del";
  leftLine?: number;
  rightLine?: number;
  text: string;
};

function splitLines(code: string): string[] {
  const normalized = code.replace(/\r\n/g, "\n");
  if (normalized === "") return [];
  const parts = normalized.split("\n");
  if (parts.length > 0 && parts[parts.length - 1] === "") {
    parts.pop();
  }
  return parts;
}

export function computeSideBySideDiff(
  beforeCode: string,
  afterCode: string,
): DiffSummary {
  const a = splitLines(beforeCode);
  const b = splitLines(afterCode);

  // Trim identical prefix & suffix before DP to stay instant on large files.
  let prefix = 0;
  while (prefix < a.length && prefix < b.length && a[prefix] === b[prefix]) {
    prefix++;
  }
  let suffix = 0;
  while (
    suffix < a.length - prefix &&
    suffix < b.length - prefix &&
    a[a.length - 1 - suffix] === b[b.length - 1 - suffix]
  ) {
    suffix++;
  }

  const midA = a.slice(prefix, a.length - suffix);
  const midB = b.slice(prefix, b.length - suffix);

  const ops: RawOp[] = [];
  for (let i = 0; i < prefix; i++) {
    ops.push({ kind: "equal", leftLine: i + 1, rightLine: i + 1, text: a[i] });
  }

  const m = midA.length;
  const n = midB.length;
  if (m * n <= 1_500_000) {
    // Classic LCS dynamic programming over trimmed middle window.
    const dp = new Int32Array((m + 1) * (n + 1));
    const stride = n + 1;
    for (let i = m - 1; i >= 0; i--) {
      for (let j = n - 1; j >= 0; j--) {
        if (midA[i] === midB[j]) {
          dp[i * stride + j] = dp[(i + 1) * stride + (j + 1)] + 1;
        } else {
          const down = dp[(i + 1) * stride + j];
          const right = dp[i * stride + (j + 1)];
          dp[i * stride + j] = down >= right ? down : right;
        }
      }
    }
    let i = 0;
    let j = 0;
    while (i < m && j < n) {
      if (midA[i] === midB[j]) {
        ops.push({
          kind: "equal",
          leftLine: prefix + i + 1,
          rightLine: prefix + j + 1,
          text: midA[i],
        });
        i++;
        j++;
      } else if (dp[(i + 1) * stride + j] >= dp[i * stride + (j + 1)]) {
        ops.push({ kind: "del", leftLine: prefix + i + 1, text: midA[i] });
        i++;
      } else {
        ops.push({ kind: "add", rightLine: prefix + j + 1, text: midB[j] });
        j++;
      }
    }
    while (i < m) {
      ops.push({ kind: "del", leftLine: prefix + i + 1, text: midA[i] });
      i++;
    }
    while (j < n) {
      ops.push({ kind: "add", rightLine: prefix + j + 1, text: midB[j] });
      j++;
    }
  } else {
    // Bounded fallback for very large files.
    for (let i = 0; i < m; i++) {
      ops.push({ kind: "del", leftLine: prefix + i + 1, text: midA[i] });
    }
    for (let j = 0; j < n; j++) {
      ops.push({ kind: "add", rightLine: prefix + j + 1, text: midB[j] });
    }
  }

  for (let i = 0; i < suffix; i++) {
    const li = a.length - suffix + i + 1;
    const ri = b.length - suffix + i + 1;
    ops.push({ kind: "equal", leftLine: li, rightLine: ri, text: a[li - 1] });
  }

  // Pair contiguous del+add runs into side-by-side rows.
  const rows: SideBySideDiffRow[] = [];
  let added = 0;
  let removed = 0;
  let unchanged = 0;
  let idx = 0;

  while (idx < ops.length) {
    if (ops[idx].kind === "equal") {
      rows.push({
        kind: "equal",
        leftLine: ops[idx].leftLine,
        rightLine: ops[idx].rightLine,
        leftText: ops[idx].text,
        rightText: ops[idx].text,
      });
      unchanged++;
      idx++;
      continue;
    }
    const dels: RawOp[] = [];
    const adds: RawOp[] = [];
    while (idx < ops.length && ops[idx].kind !== "equal") {
      if (ops[idx].kind === "del") dels.push(ops[idx]);
      else adds.push(ops[idx]);
      idx++;
    }
    removed += dels.length;
    added += adds.length;
    const count = Math.max(dels.length, adds.length);
    for (let k = 0; k < count; k++) {
      const d = dels[k];
      const ad = adds[k];
      if (d && ad) {
        rows.push({
          kind: "change",
          leftLine: d.leftLine,
          rightLine: ad.rightLine,
          leftText: d.text,
          rightText: ad.text,
        });
      } else if (d) {
        rows.push({
          kind: "del",
          leftLine: d.leftLine,
          leftText: d.text,
          rightText: "",
        });
      } else if (ad) {
        rows.push({
          kind: "add",
          rightLine: ad.rightLine,
          leftText: "",
          rightText: ad.text,
        });
      }
    }
  }

  return { rows, added, removed, unchanged };
}

export function collapseUnchangedRows(
  rows: SideBySideDiffRow[],
  context = 3,
): SideBySideDiffRow[] {
  const keep = new Array<boolean>(rows.length).fill(false);
  let hasChange = false;
  for (let i = 0; i < rows.length; i++) {
    if (rows[i].kind !== "equal") {
      hasChange = true;
      for (
        let k = Math.max(0, i - context);
        k <= Math.min(rows.length - 1, i + context);
        k++
      ) {
        keep[k] = true;
      }
    }
  }
  if (!hasChange) return rows;

  const out: SideBySideDiffRow[] = [];
  let i = 0;
  while (i < rows.length) {
    if (keep[i]) {
      out.push(rows[i]);
      i++;
    } else {
      let skipped = 0;
      while (i < rows.length && !keep[i]) {
        skipped++;
        i++;
      }
      out.push({
        kind: "skip",
        leftText: "",
        rightText: "",
        skippedCount: skipped,
      });
    }
  }
  return out;
}
