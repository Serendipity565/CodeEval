import { useEffect, useState } from "react";
import type { CourseAnalytics } from "../../types";
import { apiRequest } from "../../api/client";
import { Empty, Icon, Title } from "../ui";
import ScoreTrendChart, { type TrendPoint } from "./ScoreTrendChart";
import "./analytics.css";

function formatShortDate(iso: string) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const nowYear = new Date().getFullYear();
  return d.toLocaleDateString("zh-CN", {
    ...(d.getFullYear() !== nowYear ? { year: "numeric" } : {}),
    month: "numeric",
    day: "numeric",
  });
}

function scorePillTone(score: number | null) {
  if (score === null) return "is-neutral";
  if (score < 60) return "is-danger";
  if (score < 75) return "is-warning";
  if (score >= 85) return "is-success";
  return "is-brand";
}

export default function CourseAnalyticsPanel({
  courseId,
  token,
  openAssignment,
}: {
  courseId: string;
  token: string;
  openAssignment?: (id: string) => void;
}) {
  const [data, setData] = useState<CourseAnalytics | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [retry, setRetry] = useState(0);

  useEffect(() => {
    let active = true;
    setLoading(true);
    setError("");
    apiRequest<CourseAnalytics>(`/courses/${courseId}/analytics`, token)
      .then((res) => {
        if (active) setData(res);
      })
      .catch((e) => {
        if (active)
          setError(e instanceof Error ? e.message : "课程成绩统计加载失败");
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [courseId, token, retry]);

  if (loading) {
    return (
      <section className="analytics-panel" aria-busy="true">
        <p className="analytics-loading" role="status">
          正在加载课程成绩分析…
        </p>
      </section>
    );
  }

  if (error) {
    return (
      <section className="analytics-panel">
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

  if (!data || data.assignmentCount === 0) {
    return (
      <section className="analytics-panel">
        <Empty text="当前课程尚未发布作业，发布作业并收到学生评估结果后将在此展示班级均分与纵向趋势。" />
      </section>
    );
  }

  const trendPoints: TrendPoint[] = data.assignments
    .filter((a) => a.mean !== null)
    .map((a, idx) => ({
      id: a.assignmentId,
      label: a.title,
      shortLabel: `第 ${idx + 1} 次`,
      value: a.mean!,
      stdDev: a.stdDev ?? undefined,
      meta: `${a.language} · 截止 ${formatShortDate(a.dueAt)}`,
      details: [
        {
          label: "标准差",
          value: a.stdDev !== null ? `±${a.stdDev.toFixed(1)}` : "—",
        },
        {
          label: "方差",
          value: a.variance !== null ? a.variance.toFixed(1) : "—",
        },
        {
          label: "区间",
          value:
            a.minScore !== null && a.maxScore !== null
              ? `${a.minScore.toFixed(0)}–${a.maxScore.toFixed(0)}`
              : "—",
        },
        {
          label: "及格率",
          value: a.passRate !== null ? `${a.passRate.toFixed(1)}%` : "—",
        },
        {
          label: "有效人数",
          value: `${a.gradedCount} 人`,
        },
      ],
      onOpen: openAssignment
        ? () => openAssignment(a.assignmentId)
        : undefined,
      openLabel: "查看该作业",
    }));

  const meanDelta =
    trendPoints.length >= 2
      ? trendPoints[trendPoints.length - 1].value -
        trendPoints[trendPoints.length - 2].value
      : null;

  return (
    <section className="analytics-panel" aria-label="课程成绩统计与趋势">
      <Title
        title="课程成绩分析"
        note="优先采用教师复核最终成绩，其次采用完整自动评估；未评分或失败提交不补零、不计入均分与方差。"
      >
        <button
          type="button"
          className="course-button"
          onClick={() => setRetry((v) => v + 1)}
        >
          <Icon name="refresh" />
          刷新统计
        </button>
      </Title>

      <dl className="analytics-kpi-strip" aria-label="课程成绩核心指标">
        <div className="analytics-kpi analytics-kpi--brand">
          <dt>
            <span>课程综合均分</span>
            <i className="analytics-kpi-icon" aria-hidden="true">
              <Icon name="activity" />
            </i>
          </dt>
          <dd>
            {data.overallMean !== null ? (
              <>
                <b>{data.overallMean.toFixed(1)}</b>
                <small>/ 100</small>
              </>
            ) : (
              <b>—</b>
            )}
          </dd>
          <span className="analytics-kpi-note">
            {meanDelta !== null
              ? `较上次作业 ${meanDelta >= 0 ? "+" : ""}${meanDelta.toFixed(1)} 分`
              : "基于全部完整成绩计算"}
          </span>
        </div>

        <div className="analytics-kpi analytics-kpi--violet">
          <dt>
            <span>成绩离散度</span>
            <i className="analytics-kpi-icon" aria-hidden="true">
              <Icon name="code" />
            </i>
          </dt>
          <dd>
            {data.overallStdDev !== null ? (
              <>
                <b>±{data.overallStdDev.toFixed(1)}</b>
                <small>标准差</small>
              </>
            ) : (
              <b>—</b>
            )}
          </dd>
          <span className="analytics-kpi-note">
            {data.overallVariance !== null
              ? `方差 ${data.overallVariance.toFixed(1)}`
              : "暂无有效成绩样本"}
          </span>
        </div>

        <div className="analytics-kpi analytics-kpi--success">
          <dt>
            <span>平均提交率</span>
            <i className="analytics-kpi-icon" aria-hidden="true">
              <Icon name="check" />
            </i>
          </dt>
          <dd>
            {data.averageSubmissionRate !== null ? (
              <>
                <b>{data.averageSubmissionRate.toFixed(1)}</b>
                <small>%</small>
              </>
            ) : (
              <b>—</b>
            )}
          </dd>
          <span className="analytics-kpi-note">
            当前 {data.studentCount} 人选课
          </span>
        </div>

        <div className="analytics-kpi analytics-kpi--warning">
          <dt>
            <span>已出成绩作业</span>
            <i className="analytics-kpi-icon" aria-hidden="true">
              <Icon name="assignments" />
            </i>
          </dt>
          <dd>
            <b>{data.gradedAssignmentCount}</b>
            <small>/ {data.assignmentCount} 项</small>
          </dd>
          <span className="analytics-kpi-note">按作业截止顺序统计</span>
        </div>
      </dl>

      <ScoreTrendChart
        title="班级平均分纵向变化趋势"
        subtitle="按作业截止时间顺序展示历次作业班级均分及 ±1 标准差波动区间；点击或聚焦节点查看单次详情。"
        points={trendPoints}
        showBand
        minPoints={2}
        ariaLabel={`课程「${data.courseTitle}」历次作业班级平均分趋势图，共 ${trendPoints.length} 项有效作业。`}
        emptyTitle={
          trendPoints.length === 1
            ? `当前仅 1 项作业形成有效成绩（${trendPoints[0].label}：${trendPoints[0].value.toFixed(1)} / 100）`
            : "暂无足够数据绘制纵向趋势"
        }
        emptyDescription="课程内至少有 2 项作业形成完整有效成绩后，将自动绘制班级平均分与标准差变化趋势折线图。"
      />

      {data.dimensions.length > 0 && (
        <section className="analytics-block" aria-label="课程维度得分率对比">
          <div className="analytics-section-head">
            <div>
              <h3>课程各评分维度表现</h3>
              <p>
                按平均得分率由低到高排列，便于快速定位全班普遍薄弱的能力维度。
              </p>
            </div>
          </div>
          <div className="analytics-dimension-grid">
            {data.dimensions.map((dim, idx) => {
              const needsAttention = idx === 0 && dim.meanRate < 75;
              return (
                <div
                  className="analytics-dim-item"
                  data-palette={idx % 6}
                  key={dim.key}
                >
                  <div className="analytics-bar-head">
                    <span className="analytics-dim-name">
                      <i className="analytics-dim-dot" aria-hidden="true" />
                      <strong>{dim.name}</strong>
                      {needsAttention && (
                        <span className="analytics-pill is-warning">
                          相对薄弱
                        </span>
                      )}
                    </span>
                    <span className="analytics-rate-value">
                      {dim.meanRate.toFixed(1)}%
                    </span>
                  </div>
                  <div className="analytics-bar-track" aria-hidden="true">
                    <span
                      className="analytics-bar-fill"
                      style={{
                        width: `${Math.max(0, Math.min(100, dim.meanRate))}%`,
                      }}
                    />
                  </div>
                  <div className="analytics-dim-meta">
                    <span>标准差 ±{dim.stdDevRate.toFixed(1)}%</span>
                    <span>
                      覆盖 {dim.assignmentCount} 项作业 · {dim.sampleCount} 份样本
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      <section className="trend-table-wrap" aria-label="历次作业统计明细">
        <div className="trend-table-head">
          <div>
            <h3>历次作业统计明细</h3>
            <p>点击作业标题可直接进入单次作业的分布分析与学生提交名单。</p>
          </div>
        </div>
        <table className="trend-table">
          <thead>
            <tr>
              <th scope="col">作业名称</th>
              <th scope="col" className="is-num">
                提交率
              </th>
              <th scope="col" className="is-num">
                有效评分
              </th>
              <th scope="col" className="is-num">
                班级均分
              </th>
              <th scope="col" className="is-num">
                标准差 / 方差
              </th>
              <th scope="col" className="is-num">
                最低–最高
              </th>
              <th scope="col" className="is-num">
                及格率
              </th>
            </tr>
          </thead>
          <tbody>
            {data.assignments.map((a, idx) => (
              <tr key={a.assignmentId}>
                <td>
                  <div className="trend-title-cell">
                    <span className="trend-row-index">
                      {String(idx + 1).padStart(2, "0")}
                    </span>
                    <div>
                      {openAssignment ? (
                        <button
                          type="button"
                          className="trend-title-btn"
                          onClick={() => openAssignment(a.assignmentId)}
                        >
                          {a.title}
                        </button>
                      ) : (
                        <strong>{a.title}</strong>
                      )}
                      <span className="trend-title-meta">
                        <span className="analytics-lang-tag">{a.language}</span>
                        <span>截止 {formatShortDate(a.dueAt)}</span>
                      </span>
                    </div>
                  </div>
                </td>
                <td className="is-num" data-label="提交率">
                  {a.submissionRate !== null
                    ? `${a.submissionRate.toFixed(1)}%`
                    : "—"}
                  <span className="trend-cell-sub">
                    {a.submittedStudents} / {a.expectedStudents} 人
                  </span>
                </td>
                <td className="is-num" data-label="有效评分">
                  {a.gradedCount} 人
                  {a.needsReviewCount > 0 && (
                    <span className="trend-cell-sub is-warn">
                      {a.needsReviewCount} 待复核
                    </span>
                  )}
                </td>
                <td className="is-num" data-label="班级均分">
                  <span className={`analytics-score-pill ${scorePillTone(a.mean)}`}>
                    {a.mean !== null ? `${a.mean.toFixed(1)} / 100` : "待形成"}
                  </span>
                </td>
                <td className="is-num" data-label="标准差 / 方差">
                  {a.stdDev !== null ? `±${a.stdDev.toFixed(1)}` : "—"}
                  {a.variance !== null && (
                    <span className="trend-cell-sub">
                      方差 {a.variance.toFixed(1)}
                    </span>
                  )}
                </td>
                <td className="is-num" data-label="最低–最高">
                  {a.minScore !== null && a.maxScore !== null
                    ? `${a.minScore.toFixed(0)}–${a.maxScore.toFixed(0)}`
                    : "—"}
                </td>
                <td className="is-num" data-label="及格率">
                  {a.passRate !== null ? `${a.passRate.toFixed(1)}%` : "—"}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
    </section>
  );
}
