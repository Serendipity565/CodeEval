import { useState } from "react";
import "./analytics.css";

export type TrendPoint = {
  id: string;
  label: string;
  shortLabel?: string;
  value: number;
  stdDev?: number;
  meta?: string;
  details?: { label: string; value: string }[];
  onOpen?: () => void;
  openLabel?: string;
};

const CHART_WIDTH = 680;
const CHART_HEIGHT = 236;
const PAD = { top: 22, right: 28, bottom: 38, left: 40 };
const PLOT_W = CHART_WIDTH - PAD.left - PAD.right;
const PLOT_H = CHART_HEIGHT - PAD.top - PAD.bottom;

function clampScore(v: number) {
  return Math.max(0, Math.min(100, v));
}

function scoreToY(score: number) {
  return PAD.top + ((100 - clampScore(score)) / 100) * PLOT_H;
}

function truncateLabel(text: string, max: number) {
  const chars = Array.from(text);
  if (chars.length <= max) return text;
  return `${chars.slice(0, max - 1).join("")}…`;
}

export default function ScoreTrendChart({
  title,
  subtitle,
  points,
  ariaLabel,
  showBand = false,
  minPoints = 2,
  emptyTitle,
  emptyDescription,
}: {
  title: string;
  subtitle?: string;
  points: TrendPoint[];
  ariaLabel: string;
  showBand?: boolean;
  minPoints?: number;
  emptyTitle: string;
  emptyDescription: string;
}) {
  const [selectedId, setSelectedId] = useState<string>("");
  const active =
    points.find((p) => p.id === selectedId) ?? points[points.length - 1];

  const hasBand =
    showBand && points.some((p) => typeof p.stdDev === "number" && p.stdDev > 0);

  if (points.length < minPoints) {
    return (
      <section className="trend-chart-wrap" aria-label={title}>
        <div className="analytics-section-head">
          <div>
            <h3>{title}</h3>
            {subtitle && <p>{subtitle}</p>}
          </div>
        </div>
        <div className="analytics-empty-note" role="status">
          <strong>{emptyTitle}</strong>
          <span>{emptyDescription}</span>
        </div>
      </section>
    );
  }

  const coords = points.map((p, index) => {
    const x =
      points.length === 1
        ? PAD.left + PLOT_W / 2
        : PAD.left + (index / (points.length - 1)) * PLOT_W;
    const y = scoreToY(p.value);
    return { ...p, x, y, index };
  });

  const polylinePoints = coords.map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(" ");

  let bandPolygon = "";
  if (hasBand) {
    const upper = coords.map(
      (c) => `${c.x.toFixed(1)},${scoreToY(c.value + (c.stdDev ?? 0)).toFixed(1)}`,
    );
    const lower = [...coords]
      .reverse()
      .map(
        (c) =>
          `${c.x.toFixed(1)},${scoreToY(c.value - (c.stdDev ?? 0)).toFixed(1)}`,
      );
    bandPolygon = [...upper, ...lower].join(" ");
  }

  const ticks = [0, 25, 50, 75, 100];
  const passY = scoreToY(60);
  const maxXLabels = points.length > 8 ? 6 : points.length;
  const labelStep = Math.max(1, Math.ceil(points.length / maxXLabels));

  return (
    <section className="trend-chart-wrap" aria-label={title}>
      <div className="analytics-section-head">
        <div>
          <h3>{title}</h3>
          {subtitle && <p>{subtitle}</p>}
        </div>
        <div className="trend-chart-legend" aria-hidden="true">
          <span className="trend-legend-item">
            <i className="trend-legend-line" />
            均分 / 得分
          </span>
          {hasBand && (
            <span className="trend-legend-item">
              <i className="trend-legend-band" />
              ±1 标准差区间
            </span>
          )}
          <span className="trend-legend-item">
            <i className="trend-legend-pass" />
            60 分及格线
          </span>
        </div>
      </div>

      <div className="trend-chart-svg-box">
        <svg
          className="trend-chart-svg"
          viewBox={`0 0 ${CHART_WIDTH} ${CHART_HEIGHT}`}
          role="img"
          aria-label={ariaLabel}
        >
          {ticks.map((tick) => {
            const y = scoreToY(tick);
            return (
              <g key={tick}>
                <line
                  className="trend-grid-line"
                  x1={PAD.left}
                  y1={y}
                  x2={CHART_WIDTH - PAD.right}
                  y2={y}
                />
                <text
                  className="trend-axis-label"
                  x={PAD.left - 8}
                  y={y + 4}
                  textAnchor="end"
                >
                  {tick}
                </text>
              </g>
            );
          })}

          <line
            className="trend-pass-line"
            x1={PAD.left}
            y1={passY}
            x2={CHART_WIDTH - PAD.right}
            y2={passY}
          />
          <text
            className="trend-axis-label"
            x={CHART_WIDTH - PAD.right + 6}
            y={passY + 4}
            textAnchor="start"
          >
            60
          </text>

          {bandPolygon && (
            <polygon className="trend-band-area" points={bandPolygon} />
          )}

          <polyline className="trend-path" points={polylinePoints} />

          {coords.map((c) => {
            const isActive = active?.id === c.id;
            const showXLabel =
              c.index === 0 ||
              c.index === coords.length - 1 ||
              c.index % labelStep === 0;
            const xLabel = c.shortLabel ?? truncateLabel(c.label, 8);
            const valueY = c.y < PAD.top + 22 ? c.y + 18 : c.y - 11;
            return (
              <g
                key={c.id}
                className={`trend-node-group${isActive ? " is-active" : ""}`}
                role="button"
                tabIndex={0}
                aria-label={`${c.label}，${c.value.toFixed(1)} / 100${c.stdDev !== undefined ? `，标准差 ${c.stdDev.toFixed(1)}` : ""}`}
                onClick={() => setSelectedId(c.id)}
                onFocus={() => setSelectedId(c.id)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    setSelectedId(c.id);
                  }
                }}
              >
                <title>
                  {c.label}：{c.value.toFixed(1)} / 100
                  {c.stdDev !== undefined ? `（标准差 ±${c.stdDev.toFixed(1)}）` : ""}
                </title>
                <circle className="trend-node-halo" cx={c.x} cy={c.y} r={11} />
                <circle
                  className="trend-node-dot"
                  cx={c.x}
                  cy={c.y}
                  r={isActive ? 5.5 : 4.5}
                />
                <text
                  className="trend-value-label"
                  x={c.x}
                  y={valueY}
                  textAnchor="middle"
                >
                  {c.value.toFixed(1)}
                </text>
                {showXLabel && (
                  <text
                    className="trend-axis-label"
                    x={c.x}
                    y={CHART_HEIGHT - 12}
                    textAnchor="middle"
                  >
                    {xLabel}
                  </text>
                )}
              </g>
            );
          })}
        </svg>
      </div>

      {active && (
        <div className="trend-selected-bar" aria-live="polite">
          <div className="trend-selected-main">
            <strong>{active.label}</strong>
            {active.meta && <span className="muted">{active.meta}</span>}
            <div className="trend-selected-stats">
              <span>
                得分 <b>{active.value.toFixed(1)} / 100</b>
              </span>
              {active.details?.map((d) => (
                <span key={d.label}>
                  {d.label} <b>{d.value}</b>
                </span>
              ))}
            </div>
          </div>
          {active.onOpen && (
            <button
              type="button"
              className="text-action"
              onClick={active.onOpen}
            >
              {active.openLabel ?? "查看详情"}
            </button>
          )}
        </div>
      )}
    </section>
  );
}
