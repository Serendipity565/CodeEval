import { useMemo, useState } from "react";
import type { IssueResolution, Submission } from "../../types";
import { finalScore } from "../../assessment";
import Dialog from "../ui/Dialog";
import { Icon } from "../ui";
import { collapseUnchangedRows, computeSideBySideDiff } from "./code-diff";
import "./submission-diff.css";

function fmtDate(iso: string) {
  return new Date(iso).toLocaleString("zh-CN", {
    month: "numeric",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function effectiveDimensions(sub: Submission) {
  if (sub.review?.dimensions?.length) {
    return sub.review.dimensions.map((d) => ({
      key: d.key,
      name: d.name,
      score: d.score as number | null,
      maxScore: d.maxScore,
    }));
  }
  return (sub.evaluation?.dimensions ?? []).map((d) => ({
    key: d.key,
    name: d.name,
    score: d.unscored ? null : d.score,
    maxScore: d.maxScore,
  }));
}

function resolutionMeta(status: IssueResolution["status"]) {
  switch (status) {
    case "resolved":
      return { label: "已修复", cls: "is-resolved" };
    case "partially_resolved":
      return { label: "部分修复", cls: "is-partial" };
    default:
      return { label: "未修复", cls: "is-unresolved" };
  }
}

function deltaBadge(delta: number) {
  if (delta > 0) return { text: `+${delta}`, cls: "is-up" };
  if (delta < 0) return { text: `${delta}`, cls: "is-down" };
  return { text: "0", cls: "is-flat" };
}

export function IssueResolutionList({
  items,
}: {
  items: IssueResolution[];
}) {
  if (!items.length) return null;
  const resolvedCount = items.filter((i) => i.status === "resolved").length;
  return (
    <section className="issue-resolution-card" aria-label="问题修复追踪">
      <header className="issue-resolution-head">
        <div>
          <h4>较上次提交的问题修复追踪</h4>
          <p>
            逐项核查上一版指出的问题在本次代码中的修复情况（仅作进步参考，不改变本次评分标准）。
          </p>
        </div>
        <span className="issue-resolution-summary">
          已修复 {resolvedCount} / {items.length} 项
        </span>
      </header>
      <ul className="issue-resolution-list">
        {items.map((item, idx) => {
          const meta = resolutionMeta(item.status);
          return (
            <li
              key={`${item.issue}-${idx}`}
              className={`issue-resolution-item ${meta.cls}`}
            >
              <div className="issue-resolution-top">
                <span className={`resolution-badge ${meta.cls}`}>
                  {meta.label}
                </span>
                <strong>{item.issue}</strong>
              </div>
              <p>{item.evidence}</p>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

export default function SubmissionDiffDialog({
  current,
  attempts,
  language,
  onClose,
}: {
  current: Submission;
  attempts: Submission[]; // chronological order (oldest first)
  language: string;
  onClose: () => void;
}) {
  const currentIndex = attempts.findIndex((s) => s.id === current.id);
  const candidateBaselines = attempts.filter((s) => s.id !== current.id);
  const defaultBaseline =
    currentIndex > 0
      ? attempts[currentIndex - 1]
      : candidateBaselines[candidateBaselines.length - 1];

  const [baselineId, setBaselineId] = useState(defaultBaseline?.id ?? "");
  const [changesOnly, setChangesOnly] = useState(true);
  const [wrap, setWrap] = useState(false);

  const baseline =
    attempts.find((s) => s.id === baselineId) ?? defaultBaseline;
  const baselineIndex = attempts.findIndex((s) => s.id === baseline?.id);

  const diff = useMemo(
    () => computeSideBySideDiff(baseline?.code ?? "", current.code),
    [baseline?.code, current.code],
  );
  const visibleRows = useMemo(
    () => (changesOnly ? collapseUnchangedRows(diff.rows, 3) : diff.rows),
    [diff.rows, changesOnly],
  );

  if (!baseline) return null;

  const baseTotal = finalScore(baseline);
  const currTotal = finalScore(current);
  const totalDelta =
    baseTotal !== undefined && currTotal !== undefined
      ? currTotal - baseTotal
      : null;

  const baseDims = new Map(
    effectiveDimensions(baseline).map((d) => [d.key, d]),
  );
  const currDims = effectiveDimensions(current);

  const baseExec = baseline.evaluation?.execution;
  const currExec = current.evaluation?.execution;
  const baseStatic = baseline.evaluation?.static;
  const currStatic = current.evaluation?.static;

  const resolutions = current.evaluation?.issueResolutions ?? [];
  const baseIssues = baseline.evaluation?.issues ?? [];
  const currIssues = current.evaluation?.issues ?? [];

  const baselineLabel = `第 ${baselineIndex + 1} 次提交`;
  const currentLabel = `第 ${currentIndex + 1} 次提交`;

  return (
    <Dialog
      title="提交版本对比与进步追踪"
      note={`对比 ${baselineLabel}（${fmtDate(baseline.submittedAt)}）与 ${currentLabel}（${fmtDate(current.submittedAt)}）的代码修改及评分变化`}
      wide
      className="submission-diff-dialog"
      onClose={onClose}
    >
      <div className="diff-workspace">
        <div className="diff-toolbar">
          <label className="diff-baseline-select">
            <span>基线版本</span>
            <select
              value={baseline.id}
              onChange={(e) => setBaselineId(e.target.value)}
            >
              {candidateBaselines.map((s) => {
                const idx = attempts.findIndex((x) => x.id === s.id);
                const sc = finalScore(s);
                return (
                  <option key={s.id} value={s.id}>
                    第 {idx + 1} 次提交 · {fmtDate(s.submittedAt)}
                    {sc !== undefined ? `（${sc} 分）` : ""}
                  </option>
                );
              })}
            </select>
          </label>

          <div className="diff-stat-pills">
            <span className="diff-stat-pill is-add">+{diff.added} 行新增</span>
            <span className="diff-stat-pill is-del">
              -{diff.removed} 行删除
            </span>
          </div>

          <div className="diff-toggles">
            <button
              type="button"
              className="submission-action"
              aria-pressed={changesOnly}
              onClick={() => setChangesOnly((v) => !v)}
            >
              {changesOnly ? "显示完整代码" : "仅看改动行"}
            </button>
            <button
              type="button"
              className="submission-action"
              aria-pressed={wrap}
              onClick={() => setWrap((v) => !v)}
            >
              {wrap ? "关闭换行" : "自动换行"}
            </button>
          </div>
        </div>

        <section className="diff-score-summary" aria-label="评分与证据变化">
          <div className="diff-score-main">
            <span className="diff-score-label">综合成绩变化</span>
            <div className="diff-score-values">
              <strong>
                {baseTotal !== undefined ? `${baseTotal}` : "未评分"}
                <Icon name="arrowRight" />
                {currTotal !== undefined ? `${currTotal} / 100` : "未评分"}
              </strong>
              {totalDelta !== null && (
                <span className={`diff-delta ${deltaBadge(totalDelta).cls}`}>
                  {deltaBadge(totalDelta).text} 分
                </span>
              )}
            </div>
            <div className="diff-meta-badges">
              {baseExec && currExec && (
                <span>
                  沙箱测试：{baseExec.passed}/{baseExec.total} →{" "}
                  <b>
                    {currExec.passed}/{currExec.total}
                  </b>
                </span>
              )}
              {baseStatic && currStatic && (
                <span>
                  圈复杂度：{baseStatic.cyclomaticComplexity} →{" "}
                  <b>{currStatic.cyclomaticComplexity}</b>
                </span>
              )}
            </div>
          </div>

          {currDims.length > 0 && (
            <div className="diff-dim-deltas">
              {currDims.map((dim) => {
                const prev = baseDims.get(dim.key);
                const d =
                  prev?.score !== null &&
                  prev?.score !== undefined &&
                  dim.score !== null
                    ? dim.score - prev.score
                    : null;
                return (
                  <div className="diff-dim-chip" key={dim.key}>
                    <span>{dim.name}</span>
                    <b>
                      {prev?.score !== null && prev?.score !== undefined
                        ? prev.score
                        : "—"}
                      {" → "}
                      {dim.score !== null ? dim.score : "未评"}
                      <small>/{dim.maxScore}</small>
                    </b>
                    {d !== null && (
                      <em className={`diff-delta ${deltaBadge(d).cls}`}>
                        {deltaBadge(d).text}
                      </em>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </section>

        {resolutions.length > 0 ? (
          <IssueResolutionList items={resolutions} />
        ) : (baseIssues.length > 0 || currIssues.length > 0) ? (
          <section className="diff-issues-compare" aria-label="前后问题对比">
            <div>
              <h4>{baselineLabel}指出的问题</h4>
              {baseIssues.length > 0 ? (
                <ul>
                  {baseIssues.map((it, i) => (
                    <li key={i}>{it}</li>
                  ))}
                </ul>
              ) : (
                <p className="muted">无记录问题</p>
              )}
            </div>
            <div>
              <h4>{currentLabel}仍存问题</h4>
              {currIssues.length > 0 ? (
                <ul>
                  {currIssues.map((it, i) => (
                    <li key={i}>{it}</li>
                  ))}
                </ul>
              ) : (
                <p className="muted">无记录问题</p>
              )}
            </div>
          </section>
        ) : null}

        <section
          className={`diff-code-frame${wrap ? " is-wrapped" : ""}`}
          aria-label="代码行级差异对照"
        >
          <div className="diff-code-head">
            <span>
              {baselineLabel} · {language}
            </span>
            <span>
              {currentLabel} · {language}
            </span>
          </div>
          {diff.added === 0 && diff.removed === 0 ? (
            <div className="diff-identical">
              两次提交的源代码内容完全一致，无行级差异。
            </div>
          ) : (
            <div className="diff-code-scroll">
              <table className="diff-table">
                <tbody>
                  {visibleRows.map((row, idx) => {
                    if (row.kind === "skip") {
                      return (
                        <tr className="diff-row is-skip" key={`skip-${idx}`}>
                          <td colSpan={4}>
                            … 已折叠 {row.skippedCount} 行未改动代码 …
                          </td>
                        </tr>
                      );
                    }
                    const leftCls =
                      row.kind === "del" || row.kind === "change"
                        ? "is-del"
                        : row.kind === "add"
                          ? "is-empty"
                          : "";
                    const rightCls =
                      row.kind === "add" || row.kind === "change"
                        ? "is-add"
                        : row.kind === "del"
                          ? "is-empty"
                          : "";
                    return (
                      <tr className="diff-row" key={idx}>
                        <td className={`diff-ln ${leftCls}`}>
                          {row.leftLine ?? ""}
                        </td>
                        <td className={`diff-cell ${leftCls}`}>
                          <span className="diff-sign" aria-hidden="true">
                            {row.kind === "del" || row.kind === "change"
                              ? "−"
                              : " "}
                          </span>
                          <code>{row.leftText}</code>
                        </td>
                        <td className={`diff-ln ${rightCls}`}>
                          {row.rightLine ?? ""}
                        </td>
                        <td className={`diff-cell ${rightCls}`}>
                          <span className="diff-sign" aria-hidden="true">
                            {row.kind === "add" || row.kind === "change"
                              ? "+"
                              : " "}
                          </span>
                          <code>{row.rightText}</code>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>
    </Dialog>
  );
}
