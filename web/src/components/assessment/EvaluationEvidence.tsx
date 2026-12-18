import { useState } from "react";
import type { Evaluation, StaticEvidence } from "../../types";
import Dialog from "../ui/Dialog";
import TestResults from "./TestResults";
import { Icon } from "../ui";

function StaticEvidenceDetails({ evidence }: { evidence: StaticEvidence }) {
  const compilerWarnings = evidence.compilerWarnings ?? [];
  const syntaxErrors = evidence.syntaxErrors ?? [];
  const warnings = evidence.warnings ?? [];
  const functions = evidence.functions ?? [];
  const limitations = evidence.limitations ?? [];
  const commentPercent = Math.round((evidence.commentRatio ?? 0) * 100);
  const syntaxText = !evidence.syntaxChecked
    ? "未执行语法检查"
    : evidence.syntaxValid
      ? "通过"
      : "发现语法问题";
  const syntaxTone = !evidence.syntaxChecked
    ? "neutral"
    : evidence.syntaxValid
      ? "passed"
      : "failed";

  return (
    <div className="static-evidence-panel">
      <div className="static-evidence-meta">
        <span>
          语言：<b>{evidence.language}</b>
        </span>
        {evidence.analyzer && (
          <span>
            分析器：<code>{evidence.analyzer}</code>
          </span>
        )}
        <span className={`test-outcome ${syntaxTone}`}>
          语法检查：{syntaxText}
        </span>
      </div>

      <dl className="static-metric-grid" aria-label="代码规模与复杂度指标">
        <div>
          <dt>圈复杂度</dt>
          <dd>{evidence.cyclomaticComplexity}</dd>
        </div>
        <div>
          <dt>最大嵌套深度</dt>
          <dd>{evidence.maxNestingDepth} 层</dd>
        </div>
        <div>
          <dt>函数数量</dt>
          <dd>{evidence.functionCount}</dd>
        </div>
        <div>
          <dt>最长函数</dt>
          <dd>{evidence.maxFunctionLines} 行</dd>
        </div>
        <div>
          <dt>分支 / 循环</dt>
          <dd>
            {evidence.branchCount} / {evidence.loopCount}
          </dd>
        </div>
        <div>
          <dt>有效代码 / 注释率</dt>
          <dd>
            {evidence.codeLines} 行 · {commentPercent}%
          </dd>
        </div>
      </dl>

      {functions.length > 0 && (
        <section className="static-section">
          <h3>函数复杂度分布</h3>
          <div className="static-func-table-wrap">
            <table className="static-func-table">
              <thead>
                <tr>
                  <th>函数名</th>
                  <th>行范围</th>
                  <th>行数</th>
                  <th>圈复杂度</th>
                  <th>最大嵌套</th>
                </tr>
              </thead>
              <tbody>
                {functions.map((fn, idx) => (
                  <tr key={`${fn.name}-${fn.startLine}-${idx}`}>
                    <td>
                      <code>{fn.name}</code>
                    </td>
                    <td>
                      L{fn.startLine}–L{fn.endLine}
                    </td>
                    <td>{fn.lineCount}</td>
                    <td className={fn.cyclomatic > 10 ? "static-flag-warn" : ""}>
                      {fn.cyclomatic}
                    </td>
                    <td className={fn.maxNesting >= 4 ? "static-flag-warn" : ""}>
                      {fn.maxNesting}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {syntaxErrors.length > 0 && (
        <section className="static-section">
          <h3>语法错误（{syntaxErrors.length}）</h3>
          <ul className="static-diag-list static-diag-list--danger">
            {syntaxErrors.map((item, i) => (
              <li key={i}>
                <code>{item}</code>
              </li>
            ))}
          </ul>
        </section>
      )}

      {compilerWarnings.length > 0 && (
        <section className="static-section">
          <h3>编译器 / 工具链告警（{compilerWarnings.length}）</h3>
          <ul className="static-diag-list static-diag-list--warn">
            {compilerWarnings.map((item, i) => (
              <li key={i}>
                <code>{item}</code>
              </li>
            ))}
          </ul>
        </section>
      )}

      {warnings.length > 0 && (
        <section className="static-section">
          <h3>静态结构与规范提示（{warnings.length}）</h3>
          <ul className="static-diag-list">
            {warnings.map((item, i) => (
              <li key={i}>{item}</li>
            ))}
          </ul>
        </section>
      )}

      {limitations.length > 0 && (
        <section className="static-section static-limitations">
          <h3>分析边界说明</h3>
          <ul>
            {limitations.map((item, i) => (
              <li key={i}>{item}</li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

export default function EvaluationEvidence({
  evaluation,
}: {
  evaluation: Evaluation;
}) {
  const [view, setView] = useState<"tests" | "static" | "analysis" | null>(
    null,
  );
  const execution = evaluation.execution;
  const staticEvidence = evaluation.static;
  const findings = evaluation.analysis ?? [];
  const calibrationVersion = evaluation.calibrationVersion ?? 0;
  const staticWarningCount = staticEvidence
    ? (staticEvidence.syntaxErrors?.length ?? 0) +
      (staticEvidence.compilerWarnings?.length ?? 0) +
      (staticEvidence.warnings?.length ?? 0)
    : 0;

  if (!execution && !staticEvidence && !findings.length && !calibrationVersion) {
    return null;
  }

  return (
    <>
      <div className="report-evidence-actions" aria-label="评估证据">
        {calibrationVersion > 0 && (
          <span>
            <Icon name="activity" />
            校准记忆 <b>v{calibrationVersion}</b>
          </span>
        )}
        {execution && (
          <>
            <span>
              <Icon name="code" />
              沙箱测试{" "}
              <b>
                {execution.passed} / {execution.total} 通过
              </b>
            </span>
            <button
              type="button"
              className="submission-action"
              aria-haspopup="dialog"
              onClick={() => setView("tests")}
            >
              查看测试用例
            </button>
          </>
        )}
        {staticEvidence && (
          <button
            type="button"
            className="submission-action"
            aria-haspopup="dialog"
            onClick={() => setView("static")}
          >
            <Icon name="activity" />
            静态与复杂度 · CC {staticEvidence.cyclomaticComplexity}
            {staticWarningCount > 0 ? ` · ${staticWarningCount} 项提示` : ""}
          </button>
        )}
        {findings.length > 0 && (
          <button
            type="button"
            className="submission-action"
            aria-haspopup="dialog"
            onClick={() => setView("analysis")}
          >
            <Icon name="eye" />
            分析证据 · {findings.length} 项
          </button>
        )}
      </div>
      {view && (
        <Dialog
          title={
            view === "tests"
              ? "测试用例详情"
              : view === "static"
                ? "静态分析与复杂度证据"
                : "详细分析证据"
          }
          note={
            view === "tests" && execution
              ? "查看每个用例的运行状态，对照期望输出与实际结果。"
              : view === "static" && staticEvidence
                ? "基于语法、控制流复杂度及工具链诊断提取的客观静态线索。"
                : `共 ${findings.length} 项代码分析记录`
          }
          wide={view === "tests" || view === "static"}
          className={view === "tests" ? "test-results-dialog" : undefined}
          onClose={() => setView(null)}
        >
          {view === "tests" && execution ? (
            <TestResults execution={execution} />
          ) : view === "static" && staticEvidence ? (
            <StaticEvidenceDetails evidence={staticEvidence} />
          ) : (
            <div className="evaluation-evidence-list">
              {findings.map((finding, index) => (
                <article key={`${finding.category}-${index}`}>
                  <header>
                    <h3>{finding.category}</h3>
                    <small>
                      {finding.severity} · {finding.location || "未标注位置"}
                    </small>
                  </header>
                  <pre className="evidence-text">{finding.evidence}</pre>
                  <p>{finding.explanation}</p>
                </article>
              ))}
            </div>
          )}
        </Dialog>
      )}
    </>
  );
}
