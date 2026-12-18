import { useEffect, useState } from "react";
import type { AssignmentAnalytics } from "../../types";
import { apiRequest } from "../../api/client";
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

function dimensionTone(rate: number) {
  if (rate < 60) return "is-danger";
  if (rate < 75) return "is-warning";
  if (rate >= 85) return "is-success";
  return "";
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
      <section className="panel analytics-panel" aria-busy="true">
        <p role="status">正在汇总班级成绩与共性问题…</p>
      </section>
    );
  }

  if (error) {
    return (
      <section className="panel analytics-panel">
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

  return (
    <section className="panel analytics-panel" aria-label="作业成绩与共性问题分析">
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
        <dl className="analytics-strip" aria-label="作业成绩核心统计">
          <div>
            <dt>班级均分</dt>
            <dd>
              {data.mean!.toFixed(1)}
              <small>/ 100</small>
              <span className="analytics-sub">
                有效成绩 {data.gradedCount} 人
              </span>
            </dd>
          </div>
          <div>
            <dt>标准差 / 方差</dt>
            <dd>
              ±{data.stdDev!.toFixed(1)}
              <span className="analytics-sub">
                方差 {data.variance!.toFixed(1)}
              </span>
            </dd>
          </div>
          <div>
            <dt>最低 / 最高分</dt>
            <dd>
              {data.minScore!.toFixed(0)}–{data.maxScore!.toFixed(0)}
              <small>/ 100</small>
            </dd>
          </div>
          <div>
            <dt>及格率 / 优秀率</dt>
            <dd>
              {data.passRate!.toFixed(1)}
              <small>%</small>
              <span className="analytics-sub">
                优秀率 (≥85) {data.excellentRate!.toFixed(1)}%
              </span>
            </dd>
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
                <p>查看班级整体分层与量规各维度得分率（含标准差）。</p>
              </div>
            </div>

            {hasGrades ? (
              <>
                <div className="analytics-bars" aria-label="分数段分布">
                  {data.buckets.map((b) => (
                    <div className="analytics-bar-row" key={b.key}>
                      <div className="analytics-bar-head">
                        <strong>{b.label}</strong>
                        <span>
                          {b.count} 人 · {b.ratio.toFixed(1)}%
                        </span>
                      </div>
                      <div className="analytics-bar-track" aria-hidden="true">
                        <span
                          className={`analytics-bar-fill ${bucketTone(b.key)}`}
                          style={{
                            width: `${Math.max(0, Math.min(100, b.ratio))}%`,
                          }}
                        />
                      </div>
                    </div>
                  ))}
                </div>

                {data.dimensions.length > 0 && (
                  <>
                    <hr className="analytics-divider" />
                    <div className="analytics-bars" aria-label="各评分维度均分">
                      {data.dimensions.map((d) => (
                        <div className="analytics-bar-row" key={d.key}>
                          <div className="analytics-bar-head">
                            <strong>{d.name}</strong>
                            <span>
                              {d.count > 0
                                ? `${d.mean.toFixed(1)} / ${d.maxScore}（${d.rate.toFixed(1)}%，±${d.stdDev.toFixed(1)}）`
                                : `0 / ${d.maxScore} · 暂无数据`}
                            </span>
                          </div>
                          <div
                            className="analytics-bar-track"
                            aria-hidden="true"
                          >
                            <span
                              className={`analytics-bar-fill ${dimensionTone(d.rate)}`}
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
          </div>

          <div className="analytics-block">
            <div className="analytics-section-head">
              <div>
                <h3>全班高频共性问题与复杂度</h3>
                <p>聚合最新提交中的代码分析发现与静态工具告警，辅助集中讲评。</p>
              </div>
            </div>

            {data.commonIssues.length > 0 ? (
              <ul className="common-issue-list">
                {data.commonIssues.map((issue) => (
                  <li
                    key={`${issue.category}-${issue.label}`}
                    className={`common-issue-item ${issueTone(issue.category)}`}
                  >
                    <div className="common-issue-top">
                      <strong>{issue.label}</strong>
                      <span>
                        {issue.count} 人 · {issue.ratio.toFixed(1)}%
                      </span>
                    </div>
                    {issue.sample && (
                      <p className="common-issue-sample">{issue.sample}</p>
                    )}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="analytics-scope-note">
                当前提交中暂未聚合成高频共性缺陷。
              </p>
            )}

            {data.complexity && (
              <>
                <hr className="analytics-divider" />
                <dl className="complexity-mini-grid" aria-label="代码复杂度汇总">
                  <div>
                    <dt>平均 / 最高圈复杂度</dt>
                    <dd>
                      {data.complexity.meanCyclomatic.toFixed(1)} /{" "}
                      {data.complexity.maxCyclomatic}
                    </dd>
                  </div>
                  <div>
                    <dt>平均最大嵌套深度</dt>
                    <dd>{data.complexity.meanNesting.toFixed(1)} 层</dd>
                  </div>
                  <div>
                    <dt>含静态/编译提示提交</dt>
                    <dd>
                      {data.complexity.warningSubmissions} /{" "}
                      {data.complexity.analyzedCount} 份
                    </dd>
                  </div>
                  <div>
                    <dt>语言与分析覆盖</dt>
                    <dd>
                      {data.language} · {data.complexity.analyzedCount} 份
                    </dd>
                  </div>
                </dl>
              </>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
