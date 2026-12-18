import { useId, useState } from "react";
import { Icon } from "../ui";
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

const CHART_WIDTH = 720;
const CHART_HEIGHT = 256;
const PAD = { top: 30, right: 32, bottom: 40, left: 42 };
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

// Monotonic cubic Bezier path keeps the curve smooth without overshooting data points.
function buildSmoothLinePath(pts: { x: number; y: number }[]): string {
  if (pts.length === 0) return "";
  if (pts.length === 1) return `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`;
  if (pts.length === 2) {
    return `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)} L ${pts[1].x.toFixed(1)} ${pts[1].y.toFixed(1)}`;
  }
  const n = pts.length;
  const slopes: number[] = [];
  for (let i = 0; i < n - 1; i++) {
    const dx = pts[i + 1].x - pts[i].x || 1;
    slopes.push((pts[i + 1].y - pts[i].y) / dx);
  }
  const tangents: number[] = new Array(n).fill(0);
  tangents[0] = slopes[0];
  tangents[n - 1] = slopes[n - 2];
  for (let i = 1; i < n - 1; i++) {
    if (slopes[i - 1] * slopes[i] <= 0) {
      tangents[i] = 0;
    } else {
      tangents[i] = (slopes[i - 1] + slopes[i]) / 2;
    }
  }
  let d = `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`;
  for (let i = 0; i < n - 1; i++) {
    const dx = pts[i + 1].x - pts[i].x;
    const c1x = pts[i].x + dx / 3;
    const c1y = Math.max(
      PAD.top,
      Math.min(PAD.top + PLOT_H, pts[i].y + (tangents[i] * dx) / 3),
    );
    const c2x = pts[i + 1].x - dx / 3;
    const c2y = Math.max(
      PAD.top,
      Math.min(PAD.top + PLOT_H, pts[i + 1].y - (tangents[i + 1] * dx) / 3),
    );
    d += ` C ${c1x.toFixed(1)} ${c1y.toFixed(1)}, ${c2x.toFixed(1)} ${c2y.toFixed(1)}, ${pts[i + 1].x.toFixed(1)} ${pts[i + 1].y.toFixed(1)}`;
  }
  return d;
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
  const uid = useId().replace(/:/g, "");
  const [selectedId, setSelectedId] = useState<string>("");
  const active =
    points.find((p) => p.id === selectedId) ?? points[points.length - 1];

  const hasBand =
    showBand &&
    points.some((p) => typeof p.stdDev === "number" && p.stdDev > 0);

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

  const activeCoord =
    coords.find((c) => c.id === active?.id) ?? coords[coords.length - 1];

  const linePath = buildSmoothLinePath(coords);
  const bottomY = PAD.top + PLOT_H;
  const areaPath = `${linePath} L ${coords[coords.length - 1].x.toFixed(1)} ${bottomY.toFixed(1)} L ${coords[0].x.toFixed(1)} ${bottomY.toFixed(1)} Z`;

  let bandPolygon = "";
  if (hasBand) {
    const upper = coords.map(
      (c) =>
        `${c.x.toFixed(1)},${scoreToY(c.value + (c.stdDev ?? 0)).toFixed(1)}`,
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
  const areaGradId = `trend-area-${uid}`;
  const lineGradId = `trend-line-${uid}`;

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
          <defs>
            <linearGradient id={areaGradId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--color-brand)" stopOpacity="0.18" />
              <stop offset="100%" stopColor="var(--color-brand)" stopOpacity="0.01" />
            </linearGradient>
            <linearGradient id={lineGradId} x1="0" y1="0" x2="1" y2="0">
              <stop offset="0%" stopColor="var(--color-brand)" />
              <stop offset="100%" stopColor="var(--color-violet)" />
            </linearGradient>
          </defs>

          {ticks.map((tick) => {
            const y = scoreToY(tick);
            return (
              <g key={tick}>
                <line
                  className={tick === 0 ? "trend-axis-base" : "trend-grid-line"}
                  x1={PAD.left}
                  y1={y}
                  x2={CHART_WIDTH - PAD.right}
                  y2={y}
                />
                <text
                  className="trend-axis-label"
                  x={PAD.left - 10}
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
            className="trend-pass-label"
            x={CHART_WIDTH - PAD.right + 6}
            y={passY + 4}
            textAnchor="start"
          >
            60
          </text>

          {bandPolygon ? (
            <polygon className="trend-band-area" points={bandPolygon} />
          ) : (
            <path d={areaPath} fill={`url(#${areaGradId})`} />
          )}

          {hasBand && <path d={areaPath} fill={`url(#${areaGradId})`} opacity="0.55" />}

          {activeCoord && (
            <line
              className="trend-active-guide"
              x1={activeCoord.x}
              y1={activeCoord.y + 7}
              x2={activeCoord.x}
              y2={bottomY}
            />
          )}

          <path
            className="trend-path"
            d={linePath}
            stroke={`url(#${lineGradId})`}
          />

          {coords.map((c) => {
            const isActive = active?.id === c.id;
            const showXLabel =
              c.index === 0 ||
              c.index === coords.length - 1 ||
              c.index % labelStep === 0;
            const xLabel = c.shortLabel ?? truncateLabel(c.label, 8);
            const above = c.y >= PAD.top + 28;
            const labelY = above ? c.y - 14 : c.y + 22;
            const pillY = above ? c.y - 26 : c.y + 10;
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
                  {c.stdDev !== undefined
                    ? `（标准差 ±${c.stdDev.toFixed(1)}）`
                    : ""}
                </title>
                <circle className="trend-node-halo" cx={c.x} cy={c.y} r={12} />
                <circle
                  className="trend-node-dot"
                  cx={c.x}
                  cy={c.y}
                  r={isActive ? 5.5 : 4.25}
                />
                {isActive ? (
                  <g className="trend-active-pill">
                    <rect
                      x={c.x - 21}
                      y={pillY}
                      width={42}
                      height={18}
                      rx={9}
                    />
                    <text x={c.x} y={pillY + 12.5} textAnchor="middle">
                      {c.value.toFixed(1)}
                    </text>
                  </g>
                ) : (
                  <text
                    className="trend-value-label"
                    x={c.x}
                    y={labelY}
                    textAnchor="middle"
                  >
                    {c.value.toFixed(1)}
                  </text>
                )}
                {showXLabel && (
                  <text
                    className={`trend-axis-label${isActive ? " is-active-x" : ""}`}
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
          <div className="trend-selected-info">
            <div className="trend-selected-heading">
              <strong>{active.label}</strong>
              {active.meta && <span className="trend-selected-meta">{active.meta}</span>}
            </div>
            <div className="trend-selected-stats">
              <span className="trend-stat-chip is-primary">
                得分 <b>{active.value.toFixed(1)} / 100</b>
              </span>
              {active.details?.map((d) => (
                <span className="trend-stat-chip" key={d.label}>
                  {d.label} <b>{d.value}</b>
                </span>
              ))}
            </div>
          </div>
          {active.onOpen && (
            <button
              type="button"
              className="course-button"
              onClick={active.onOpen}
            >
              {active.openLabel ?? "查看详情"}
              <Icon name="arrowUpRight" />
            </button>
          )}
        </div>
      )}
    </section>
  );
}
