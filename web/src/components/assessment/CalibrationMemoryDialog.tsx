import { useEffect, useState } from "react";
import type { Assignment, CalibrationMemory } from "../../types";
import {
  activateCalibrationMemory,
  archiveCalibrationMemory,
  listCalibrationMemories,
} from "../../api/calibration";
import Dialog from "../ui/Dialog";

const STATUS_LABEL: Record<CalibrationMemory["status"], string> = {
  active: "已生效",
  candidate: "待审核候选",
  archived: "已归档",
};

const BIAS_LABEL: Record<string, string> = {
  over_penalized: "扣分过严",
  under_penalized: "扣分过松",
  misinterpreted: "理解偏差",
  boundary_clarification: "边界细化",
};

const formatDate = (value: string) => new Date(value).toLocaleString("zh-CN");

export default function CalibrationMemoryDialog({
  token,
  assignment,
  onClose,
}: {
  token: string;
  assignment: Assignment;
  onClose: () => void;
}) {
  const [memories, setMemories] = useState<CalibrationMemory[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function load() {
    setLoading(true);
    setError("");
    try {
      const res = await listCalibrationMemories(token, assignment.id);
      setMemories(res.memories ?? []);
    } catch (e) {
      setError(e instanceof Error ? e.message : "加载校准记忆失败");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
  }, [token, assignment.id]);

  async function handleActivate(memory: CalibrationMemory) {
    setBusyId(memory.id);
    setError("");
    setNotice("");
    try {
      await activateCalibrationMemory(token, assignment.id, memory.id);
      setNotice(`校准记忆 v${memory.version} 已生效，将用于本作业后续自动评估。`);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "启用失败");
    } finally {
      setBusyId(null);
    }
  }

  async function handleArchive(memory: CalibrationMemory) {
    setBusyId(memory.id);
    setError("");
    setNotice("");
    try {
      await archiveCalibrationMemory(token, assignment.id, memory.id);
      setNotice(`校准记忆 v${memory.version} 已归档。`);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "归档失败");
    } finally {
      setBusyId(null);
    }
  }

  const rubricNameByKey = new Map(
    (assignment.rubric ?? []).map((item) => [item.key, item.name]),
  );

  return (
    <Dialog
      title="作业校准记忆（自进化）"
      note={`${assignment.title} · 由教师复核差异触发反思沉淀，需教师确认后对后续评估生效`}
      wide
      onClose={onClose}
    >
      <div className="calibration-memory-list">
        {notice && (
          <p className="assessment-success" role="status">
            {notice}
          </p>
        )}
        {error && (
          <p className="assessment-error" role="alert">
            {error}
          </p>
        )}
        {loading ? (
          <p className="calibration-loading" role="status">
            正在加载校准记忆版本…
          </p>
        ) : memories.length === 0 ? (
          <p className="assessment-note">
            当前作业尚无自进化校准记忆。当您对启用了大模型评估的学生提交进行复核修改并填写理由后，系统会自动触发反思并生成待审核的校准候选版本。
          </p>
        ) : (
          memories.map((mem) => {
            const activeRules = mem.rules.filter((r) => r.status !== "deprecated");
            const activeFocus = mem.analysisFocus.filter(
              (f) => f.status !== "deprecated",
            );
            const activeExemplars = mem.exemplars.filter(
              (e) => e.status !== "deprecated",
            );
            return (
              <article
                key={mem.id}
                className={`calibration-card is-${mem.status}`}
              >
                <header className="calibration-card-header">
                  <div className="calibration-card-heading">
                    <div className="calibration-card-title">
                      <h3>版本 v{mem.version}</h3>
                      <span className={`calibration-status is-${mem.status}`}>
                        {STATUS_LABEL[mem.status] ?? mem.status}
                      </span>
                    </div>
                    <p className="calibration-card-meta">
                      <span>生成于 {formatDate(mem.createdAt)}</span>
                      {mem.scoreDelta > 0 && (
                        <span>触发分差 {mem.scoreDelta} 分</span>
                      )}
                      {mem.activatedBy && mem.activatedAt && (
                        <span>
                          {mem.activatedBy} 启用于 {formatDate(mem.activatedAt)}
                        </span>
                      )}
                    </p>
                  </div>
                  <div className="calibration-card-actions">
                    {mem.status !== "active" && (
                      <button
                        type="button"
                        className="primary calibration-primary"
                        disabled={busyId === mem.id}
                        onClick={() => handleActivate(mem)}
                      >
                        {busyId === mem.id ? "处理中…" : "采纳生效"}
                      </button>
                    )}
                    {mem.status !== "archived" && (
                      <button
                        type="button"
                        className="calibration-secondary"
                        disabled={busyId === mem.id}
                        onClick={() => handleArchive(mem)}
                      >
                        {mem.status === "active" ? "停用归档" : "忽略归档"}
                      </button>
                    )}
                  </div>
                </header>
                {mem.summary && (
                  <p className="calibration-summary">{mem.summary}</p>
                )}
                {activeRules.length > 0 && (
                  <section className="calibration-section">
                    <h4 className="calibration-section-title">
                      评分校准规则
                      <span>{activeRules.length} 条</span>
                    </h4>
                    <ul className="calibration-item-list">
                      {activeRules.map((rule) => (
                        <li key={rule.id} className="calibration-item">
                          <div className="calibration-item-tags">
                            <span className="calibration-tag is-dimension">
                              {rubricNameByKey.get(rule.dimensionKey) ??
                                rule.dimensionKey}
                            </span>
                            {BIAS_LABEL[rule.biasType] && (
                              <span className="calibration-tag is-bias">
                                {BIAS_LABEL[rule.biasType]}
                              </span>
                            )}
                            {rule.supportCount > 1 && (
                              <span className="calibration-tag">
                                支持 {rule.supportCount} 次
                              </span>
                            )}
                          </div>
                          <p className="calibration-item-text">
                            {rule.triggerPattern} → {rule.calibrationRule}
                          </p>
                        </li>
                      ))}
                    </ul>
                  </section>
                )}
                {activeFocus.length > 0 && (
                  <section className="calibration-section">
                    <h4 className="calibration-section-title">
                      第一阶段易漏检清单
                      <span>{activeFocus.length} 项</span>
                    </h4>
                    <ul className="calibration-item-list">
                      {activeFocus.map((item) => (
                        <li key={item.id} className="calibration-item">
                          <div className="calibration-item-tags">
                            <span className="calibration-tag">
                              {item.category}
                            </span>
                          </div>
                          <p className="calibration-item-text">
                            {item.checkItem}
                          </p>
                        </li>
                      ))}
                    </ul>
                  </section>
                )}
                {activeExemplars.length > 0 && (
                  <section className="calibration-section">
                    <h4 className="calibration-section-title">
                      典型校准锚点
                      <span>{activeExemplars.length} 例</span>
                    </h4>
                    <ul className="calibration-item-list">
                      {activeExemplars.map((ex) => (
                        <li key={ex.id} className="calibration-item">
                          <p className="calibration-item-text">
                            {ex.codeSummary}
                            {ex.executionSummary
                              ? `（${ex.executionSummary}）`
                              : ""}
                            ：{ex.rationale}
                          </p>
                        </li>
                      ))}
                    </ul>
                  </section>
                )}
              </article>
            );
          })
        )}
      </div>
    </Dialog>
  );
}
