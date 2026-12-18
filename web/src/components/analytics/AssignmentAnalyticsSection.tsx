import { useEffect, useState } from "react";
import type { AssignmentAnalytics } from "../../types";
import { apiRequest } from "../../api/client";
import { Icon } from "../ui";
import "./analytics.css";

function bucketTone(key: string) {
  switch (key) {
    case "lt60":
      return "is-danger";
    case "60_69":
      return "is-warning";
    case "90_100":
      return "is-success";
    default:
      return "";
  }
}

function issueTone(category: string) {
  switch (category) {
    case "syntax":
    case "functionality":
      return "is-danger";
    case "robustness":
    case "compiler":
      return "is-warning";
    default:
      return "";
  }
}

function issueCategoryLabel(category: string) {
  switch (category) {
    case "functionality":
      return "功能";
    case "robustness":
      return "鲁棒性";
    case "efficiency":
      return "效率";
    case "maintainability":
      return "可维护性";
    case "syntax":
      return "语法";
    case "compiler":
      return "编译告警";
    default:
      return "静态检查";
  }
}

export default function AssignmentAnalyticsSection({
  assignmentId,
  token,
}: {
  assignmentId: string;
  token: string;
}) {
  const [data, setData] = useState<AssignmentAnalytics | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [retry, setRetry] = useState(0);

  useEffect(() => {
    let active = true;
    setLoading(true);
    setError("");
    apiRequest<AssignmentAnalytics>(
      `/assignments/${assignmentId}/analytics`,
      token,
    )
      .then((res) => {
        if (active) setData(res);
      })
      .catch((e) => {
        if (active)
          setError(e instanceof Error ? e.message : "作业成绩分析加载失败");
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [assignmentId, token, retry]);

  if (loading) {
    return (
      <section className="analytics-panel analytics-assignment-wrap" aria-busy="true">
        <p className="analytics-loading" role="status">
          正在汇总班级成绩与共性问题…
        </p>
      </section>
    );
  }

  if (error) {
    return (
      <section className="analytics-panel analytics-assignment-wrap">
        <div className="alert" role="alert">
          {error}
          <button
            type="button"
            className="text-action"
            onClick={() => setRetry((v) => v + 1)}
          >
            重新加载
          </button>
        </div>
      </section>
    );
  }

  if (!data) return null;

  const hasGrades = data.gradedCount > 0;
  const hasIssuesOrComplexity =
    data.commonIssues.length > 0 || Boolean(data.complexity);
  const maxBucketCount = Math.max(
    1,
    ...data.buckets.map((b) => b.count),
  );

  return (
    <section
      className="analytics-panel analytics-assignment-wrap"
      aria-label="作业成绩与共性问题分析"
    >
      <div className="analytics-section-head">
        <div>
          <h3>成绩分布与班级共性问题</h3>
          <p>
            仅统计已形成完整成绩的最新提交（优先教师复核）；未评分或失败提交不补零。
            {data.needsReviewCount > 0 &&
              ` 当前另有 ${data.needsReviewCount} 份待复核提交。`}
          </p>
        </div>
      </div>

      {hasGrades ? (
        <dl className="analytics-kpi-strip" aria-label="作业成绩核心统计">
          <div className="analytics-kpi analytics-kpi--brand">
            <dt>
              <span>班级均分</span>
              <i className="analytics-kpi-icon" aria-hidden="true">
                <Icon name="activity" />
              </i>
            </dt>
            <dd>
              <b>{data.mean!.toFixed(1)}</b>
              <small>/ 100</small>
            </dd>
            <span className="analytics-kpi-note">
              有效成绩 {data.gradedCount} 人
            </span>
          </div>

          <div className="analytics-kpi analytics-kpi--violet">
            <dt>
              <span>标准差 / 方差</span>
              <i className="analytics-kpi-icon" aria-hidden="true">
                <Icon name="code" />
              </i>
            </dt>
            <dd>
              <b>±{data.stdDev!.toFixed(1)}</b>
              <small>标准差</small>
            </dd>
            <span className="analytics-kpi-note">
              方差 {data.variance!.toFixed(1)}
            </span>
          </div>

          <div className="analytics-kpi analytics-kpi--warning">
            <dt>
              <span>最低 / 最高分</span>
              <i className="analytics-kpi-icon" aria-hidden="true">
                <Icon name="assignments" />
              </i>
            </dt>
            <dd>
              <b>
                {data.minScore!.toFixed(0)}–{data.maxScore!.toFixed(0)}
              </b>
              <small>/ 100</small>
            </dd>
            <span className="analytics-kpi-note">
              极差 {(data.maxScore! - data.minScore!).toFixed(0)} 分
            </span>
          </div>

          <div className="analytics-kpi analytics-kpi--success">
            <dt>
              <span>及格率 / 优秀率</span>
              <i className="analytics-kpi-icon" aria-hidden="true">
                <Icon name="check" />
              </i>
            </dt>
            <dd>
              <b>{data.passRate!.toFixed(1)}</b>
              <small>%</small>
            </dd>
            <span className="analytics-kpi-note">
              优秀率 (≥85) {data.excellentRate!.toFixed(1)}%
            </span>
          </div>
        </dl>
      ) : (
        <div className="analytics-empty-note" role="status">
          <strong>暂无完整成绩统计</strong>
          <span>
            {data.submittedStudents > 0
              ? `已收到 ${data.submittedStudents} 份提交，待自动评估或教师复核形成完整总分后展示均分、标准差与分布。`
              : "尚无学生提交本次作业。"}
          </span>
        </div>
      )}

      {(hasGrades || hasIssuesOrComplexity) && (
        <div className="analytics-grid">
          <div className="analytics-block">
            <div className="analytics-section-head">
              <div>
                <h3>分数段分布与各维度均分</h3>
                <p>查看班级整体分层、量规各维度得分率（含标准差）与代码复杂度。</p>
              </div>
            </div>

            {hasGrades ? (
              <>
                <div className="score-histogram" aria-label="分数段分布">
                  {data.buckets.map((b) => {
                    const heightPct =
                      b.count > 0
                        ? Math.max(12, Math.round((b.count / maxBucketCount) * 100))
                        : 0;
                    const tone = bucketTone(b.key);
                    return (
                      <div className="histogram-col" key={b.key}>
                        <span className="histogram-count">
                          {b.count > 0 ? (
                            <>
                              <b>{b.count}</b>
                              <small>{b.ratio.toFixed(0)}%</small>
                            </>
                          ) : (
                            <small>0</small>
                          )}
                        </span>
                        <div className="histogram-track" aria-hidden="true">
                          {b.count > 0 && (
                            <i
                              className={`histogram-bar ${tone}`}
                              style={{ height: `${heightPct}%` }}
                            />
                          )}
                        </div>
                        <span className="histogram-label">{b.label}</span>
                      </div>
                    );
                  })}
                </div>

                {data.dimensions.length > 0 && (
                  <>
                    <hr className="analytics-divider" />
                    <div className="analytics-bars" aria-label="各评分维度均分">
                      {data.dimensions.map((d, idx) => (
                        <div
                          className="analytics-bar-row"
                          data-palette={idx % 6}
                          key={d.key}
                        >
                          <div className="analytics-bar-head">
                            <span className="analytics-dim-name">
                              <i
                                className="analytics-dim-dot"
                                aria-hidden="true"
                              />
                              <strong>{d.name}</strong>
                            </span>
                            <span>
                              {d.count > 0
                                ? `${d.mean.toFixed(1)} / ${d.maxScore} · ${d.rate.toFixed(1)}% · ±${d.stdDev.toFixed(1)}`
                                : `0 / ${d.maxScore} · 暂无数据`}
                            </span>
                          </div>
                          <div
                            className="analytics-bar-track"
                            aria-hidden="true"
                          >
                            <span
                              className="analytics-bar-fill"
                              style={{
                                width: `${d.count > 0 ? Math.max(0, Math.min(100, d.rate)) : 0}%`,
                              }}
                            />
                          </div>
                        </div>
                      ))}
                    </div>
                  </>
                )}
              </>
            ) : (
              <p className="analytics-scope-note">
                待形成完整成绩后自动呈现分数段与量规各维度均值。
              </p>
            )}

            {data.complexity && (
              <>
                <hr className="analytics-divider" />
                <div className="analytics-subhead">
                  <h4>静态复杂度概览</h4>
                  <span>
                    {data.language} · 已分析 {data.complexity.analyzedCount} 份
                  </span>
                </div>
                <dl className="complexity-mini-grid" aria-label="代码复杂度汇总">
                  <div>
                    <dt>平均 / 最高圈复杂度</dt>
                    <dd>
                      {data.complexity.meanCyclomatic.toFixed(1)}
                      <small>/ {data.complexity.maxCyclomatic}</small>
                    </dd>
                  </div>
                  <div>
                    <dt>平均最大嵌套深度</dt>
                    <dd>
                      {data.complexity.meanNesting.toFixed(1)}
                      <small>层</small>
                    </dd>
                  </div>
                  <div>
                    <dt>含静态 / 编译提示</dt>
                    <dd>
                      {data.complexity.warningSubmissions}
                      <small>/ {data.complexity.analyzedCount} 份</small>
                    </dd>
                  </div>
                  <div>
                    <dt>语言与分析覆盖</dt>
                    <dd>
                      {data.language}
                      <small>· {data.complexity.analyzedCount} 份</small>
                    </dd>
                  </div>
                </dl>
              </>
            )}
          </div>

          <div className="analytics-block">
            <div className="analytics-section-head">
              <div>
                <h3>全班高频共性问题</h3>
                <p>
                  聚合最新提交中的代码分析发现与静态工具告警，辅助课堂集中讲评。
                </p>
              </div>
              {data.commonIssues.length > 0 && (
                <span className="analytics-count-tag">
                  Top {data.commonIssues.length}
                </span>
              )}
            </div>

            {data.commonIssues.length > 0 ? (
              <ul className="common-issue-list">
                {data.commonIssues.map((issue) => {
                  const tone = issueTone(issue.category);
                  return (
                    <li
                      key={`${issue.category}-${issue.label}`}
                      className={`common-issue-item ${tone}`}
                    >
                      <div className="common-issue-top">
                        <span className="common-issue-title">
                          <span className={`analytics-pill ${tone}`}>
                            {issueCategoryLabel(issue.category)}
                          </span>
                          <strong>{issue.label}</strong>
                        </span>
                        <span className="common-issue-count">
                          {issue.count} 人 · {issue.ratio.toFixed(0)}%
                        </span>
                      </div>
                      {issue.sample && (
                        <p
                          className="common-issue-sample"
                          title={issue.sample}
                        >
                          {issue.sample}
                        </p>
                      )}
                    </li>
                  );
                })}
              </ul>
            ) : (
              <p className="analytics-scope-note">
                当前提交中暂未聚合成高频共性缺陷。
              </p>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
