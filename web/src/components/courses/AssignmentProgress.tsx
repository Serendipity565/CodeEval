import { useEffect, useState } from "react";
import type { Assignment, AssignmentStudent } from "../../types";
import { apiRequest } from "../../api/client";
import {
  exportAssignmentGrades,
  type GradeExportFormat,
} from "../../api/export";
import AssignmentAnalyticsSection from "../analytics/AssignmentAnalyticsSection";
import { Empty, Icon, Score, Title } from "../ui";

export function SubmissionMetrics({
  assignment: a,
}: {
  assignment: Assignment;
}) {
  return (
    <dl className="course-progress">
      <div>
        <dt>应提交人数</dt>
        <dd>
          {a.expectedStudents}
          <small>人</small>
        </dd>
      </div>
      <div>
        <dt>已提交人数</dt>
        <dd>
          {a.submittedStudents}
          <small>人</small>
        </dd>
      </div>
      <div>
        <dt>未提交人数</dt>
        <dd>
          {Math.max(0, a.expectedStudents - a.submittedStudents)}
          <small>人</small>
        </dd>
      </div>
      <div>
        <dt>提交率</dt>
        <dd>
          {a.submissionRate == null
            ? "—"
            : `${Math.round(a.submissionRate * 10) / 10}%`}
        </dd>
      </div>
    </dl>
  );
}
export default function AssignmentProgress({
  assignment,
  token,
  back,
  edit,
  openSubmission,
}: {
  assignment: Assignment;
  token: string;
  back: () => void;
  edit: () => void;
  openSubmission: (id: string) => void;
}) {
  const [students, setStudents] = useState<AssignmentStudent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState("all");
  const [retry, setRetry] = useState(0);
  const [exporting, setExporting] = useState<GradeExportFormat | null>(null);
  const [exportError, setExportError] = useState("");

  async function handleExport(format: GradeExportFormat) {
    setExporting(format);
    setExportError("");
    try {
      await exportAssignmentGrades(
        assignment.id,
        format,
        token,
        assignment.title,
      );
    } catch (e) {
      setExportError(e instanceof Error ? e.message : "导出成绩报表失败");
    } finally {
      setExporting(null);
    }
  }
  useEffect(() => {
    let active = true;
    setLoading(true);
    setError("");
    apiRequest<AssignmentStudent[]>(
      `/assignments/${assignment.id}/students`,
      token,
    )
      .then((rows) => {
        if (active) setStudents(rows);
      })
      .catch((e) => {
        if (active) setError(e instanceof Error ? e.message : "加载失败");
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [assignment.id, token, retry]);
  const shown = students.filter(
    (s) =>
      filter === "all" ||
      (filter === "submitted" ? !!s.submissionId : !s.submissionId),
  );
  return (
    <section>
      <button className="back" onClick={back}>
        返回作业
      </button>
      <Title
        title={assignment.title}
        note={`${assignment.courseTitle} · ${assignment.language}`}
      >
        <div className="course-export-actions">
          <button
            type="button"
            className="course-button"
            disabled={exporting !== null}
            onClick={() => handleExport("xlsx")}
          >
            <Icon name="download" />
            {exporting === "xlsx" ? "正在导出…" : "导出 Excel"}
          </button>
          <button
            type="button"
            className="course-button"
            disabled={exporting !== null}
            onClick={() => handleExport("csv")}
          >
            <Icon name="download" />
            {exporting === "csv" ? "正在导出…" : "导出 CSV"}
          </button>
          <button className="primary" onClick={edit}>
            修改作业
          </button>
        </div>
      </Title>
      {exportError && (
        <div className="alert" role="alert">
          {exportError}
        </div>
      )}
      <SubmissionMetrics assignment={assignment} />
      <p className="course-note">
        按当前选课学生统计；每名学生提交多次只计一人。选课后可提交课程已有作业。
      </p>
      <AssignmentAnalyticsSection assignmentId={assignment.id} token={token} />
      <section className="panel list-page">
        <Title title="学生提交情况" note="查看所有选课学生及其最近一次提交" />
        <label className="course-filter">
          提交状态
          <select value={filter} onChange={(e) => setFilter(e.target.value)}>
            <option value="all">全部学生</option>
            <option value="submitted">已提交</option>
            <option value="pending">未提交</option>
          </select>
        </label>
        {loading ? (
          <p role="status">正在加载学生名单…</p>
        ) : error ? (
          <div className="alert" role="alert">
            {error}
            <button onClick={() => setRetry((v) => v + 1)}>重新加载</button>
          </div>
        ) : (
          <div className="stable course-roster">
            {shown.length > 0 && (
              <div className="srow th course-student">
                <span>学生</span>
                <span>提交状态</span>
                <span>得分</span>
                <span>最近提交</span>
                <span>操作</span>
              </div>
            )}
            {shown.map((s) => (
              <div className="srow course-student" key={s.id}>
                <span className="student course-enrollment-person">
                  <span className="course-student-avatar" aria-hidden="true">
                    {s.name.slice(0, 1)}
                  </span>
                  <span className="course-student-identity">
                    <strong title={s.name}>{s.name}</strong>
                    {s.username && (
                      <span title={`账号：${s.username}`}>
                        账号：{s.username}
                      </span>
                    )}
                  </span>
                </span>
                <div className="course-student-submission">
                  <span
                    className={`submission-state submission-state--${s.submissionId ? "submitted" : "pending"}`}
                  >
                    <Icon name={s.submissionId ? "check" : "clock"} />
                    <span>{s.submissionId ? "已提交" : "未提交"}</span>
                  </span>
                  <span className="course-student-attempts">
                    提交 {s.submissionCount ?? "—"} /{" "}
                    {assignment.maxSubmissions} 次
                  </span>
                </div>
                <div className="course-student-score">
                  {s.score !== undefined ? (
                    <Score n={s.score} max={s.maxScore ?? 100} />
                  ) : s.submissionId &&
                    (s.submissionStatus === "queued" ||
                      s.submissionStatus === "evaluating") ? (
                    <span className="score-placeholder">评估中</span>
                  ) : s.hasEvaluation ? (
                    <span className="score-placeholder">待评分</span>
                  ) : (
                    <span className="score-placeholder">—</span>
                  )}
                </div>
                <div className="course-student-latest">
                  {s.submittedAt ? (
                    <time dateTime={s.submittedAt}>
                      {new Date(s.submittedAt).toLocaleString("zh-CN")}
                    </time>
                  ) : (
                    <span>暂无提交记录</span>
                  )}
                </div>
                {s.submissionId && (
                  <button
                    className="text-action"
                    onClick={() => openSubmission(s.submissionId!)}
                  >
                    查看提交
                  </button>
                )}
              </div>
            ))}
            {!shown.length && (
              <Empty
                text={
                  students.length
                    ? "没有符合条件的学生。"
                    : "暂时没有学生选课。"
                }
              />
            )}
          </div>
        )}
      </section>
    </section>
  );
}
