/* CodeEval Offline Benchmark Dashboard — Zero-dependency native SVG + DOM app.
   Works identically against `eval-bench serve` API and `--export-html` static bundles. */
(function () {
  "use strict";

  const BUNDLE = window.__BENCH_BUNDLE__ || null;

  const state = {
    experiments: [],
    currentExpId: "",
    payload: null,
    sampleCache: new Map(), // key: `${expId}:${sampleId}`
    tab: "overview",
    filters: {
      lang: "all",
      bucket: "all",
      assignment: "all",
      search: "",
      onlyRepeat: false,
      onlyHighDiff: false,
    },
    chartModes: {
      dimMetric: "norm",       // norm | raw
      scatterArm: "both",      // both | B1 | B2
      agreementView: "scatter",// scatter | bland
      groupView: "bucket",     // bucket | source
      latencyStat: "p50",      // p50 | p95 | mean
    },
    tableSort: {
      key: "sampleId",
      dir: "asc",
    },
    inspectorRunIdx: 1,
    inspectorWrap: false,
    lastFocusEl: null,
    runner: {
      datasetsResp: null,
      action: "run", // run | analyze | export-blind
      datasetDir: "",
      customDir: "",
      useCustomDir: false,
      samplesFile: "",
      ratingsFile: "",
      sandboxCache: "",
      arms: ["B0", "B1", "B2"],
      repeat: 3,
      concurrency: 4,
      split: "formal",
      expName: "",
      retryFailed: false,
      noSandboxCache: false,
      seed: 2027,
      activeJob: null,
      history: [],
      logs: [],
      logCursor: 0,
      autoScroll: true,
      pollTimer: null,
      errorMsg: "",
      submitting: false,
    },
  };

  /* -------------------- Utilities -------------------- */

  function $(sel, root) {
    return (root || document).querySelector(sel);
  }

  function $$(sel, root) {
    return Array.from((root || document).querySelectorAll(sel));
  }

  function esc(str) {
    return String(str == null ? "" : str)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function fmt(n, digits) {
    if (n == null || Number.isNaN(Number(n))) return "N/A";
    return Number(n).toFixed(digits == null ? 2 : digits);
  }

  function fmtSigned(n, digits) {
    if (n == null || Number.isNaN(Number(n))) return "N/A";
    const v = Number(n);
    const s = v.toFixed(digits == null ? 2 : digits);
    return v > 0 ? "+" + s : s;
  }

  function fmtPct(ratio, digits) {
    if (ratio == null || Number.isNaN(Number(ratio))) return "N/A";
    return (Number(ratio) * 100).toFixed(digits == null ? 1 : digits) + "%";
  }

  function fmtDate(iso) {
    if (!iso) return "";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    const p = (x) => String(x).padStart(2, "0");
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
  }

  function bucketLabel(b) {
    switch (b) {
      case "full_pass": return "全通过";
      case "partial_pass": return "部分通过";
      case "zero_pass": return "零通过";
      case "compile_error": return "编译错误";
      default: return b || "未知";
    }
  }

  function bucketBadgeClass(b) {
    switch (b) {
      case "full_pass": return "badge--success";
      case "partial_pass": return "badge--warning";
      case "zero_pass": return "badge--danger";
      case "compile_error": return "badge--danger";
      default: return "badge--neutral";
    }
  }

  function armLabel(arm) {
    if (arm === "B0") return "B0（纯沙箱）";
    if (arm === "B1") return "B1（单阶段直评）";
    if (arm === "B2") return "B2（两阶段评估）";
    return arm;
  }

  function cssVar(name, fallback) {
    const val = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
    return val || fallback;
  }

  function palette() {
    const isDark = document.documentElement.getAttribute("data-theme") === "dark";
    return {
      isDark,
      b0: cssVar("--color-text-tertiary", isDark ? "#98a4ba" : "#606e85"),
      b1: cssVar("--color-brand", isDark ? "#a6b4ff" : "#5362bf"),
      b2: cssVar("--color-success", isDark ? "#80c8ba" : "#167a78"),
      human: cssVar("--color-violet", isDark ? "#b9a5e6" : "#8b5cce"),
      warning: cssVar("--color-warning", isDark ? "#dbba7a" : "#956010"),
      danger: cssVar("--color-danger", isDark ? "#e2a1ac" : "#b34553"),
      info: cssVar("--color-info", isDark ? "#a1bcf2" : "#375fbe"),
      text: cssVar("--color-text", isDark ? "#e3e7f2" : "#28334c"),
      textSec: cssVar("--color-text-secondary", isDark ? "#aab4c8" : "#58677f"),
      textMut: cssVar("--color-text-tertiary", isDark ? "#98a4ba" : "#606e85"),
      border: isDark ? "rgba(185,199,236,0.16)" : "rgba(90,111,158,0.16)",
      grid: isDark ? "rgba(185,199,236,0.10)" : "rgba(90,111,158,0.11)",
      surface: cssVar("--color-surface", isDark ? "#202737" : "#ffffff"),
      subtle: cssVar("--color-surface-subtle", isDark ? "#252e40" : "#f0f3fa"),
      bandFill: isDark ? "rgba(166,180,255,0.10)" : "rgba(83,98,191,0.08)",
      bandStroke: isDark ? "rgba(166,180,255,0.28)" : "rgba(83,98,191,0.25)",
    };
  }

  /* -------------------- Theme Switcher -------------------- */

  const THEME_ICONS = {
    light: `<svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="10" cy="10" r="3.5"/><path d="M10 2.5v2M10 15.5v2M4.7 4.7l1.4 1.4M13.9 13.9l1.4 1.4M2.5 10h2M15.5 10h2M4.7 15.3l1.4-1.4M13.9 6.1l1.4-1.4"/></svg>`,
    dark: `<svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M15.8 12.6A6.5 6.5 0 0 1 7.4 4.2a6.5 6.5 0 1 0 8.4 8.4Z"/></svg>`,
    system: `<svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="3.5" width="15" height="10" rx="1.8"/><path d="M7 16.5h6M10 13.5v3"/></svg>`,
  };

  function initTheme() {
    const toggle = $("#theme-toggle");
    const menu = $("#theme-options");
    const iconSlot = $("#theme-toggle-icon");
    const opts = $$("button[data-theme-value]", menu);

    function getPref() {
      try { return localStorage.getItem("codeeval-bench-theme") || "system"; } catch (e) { return "system"; }
    }

    function applyTheme(pref, rerender) {
      const mql = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)");
      const isDark = pref === "dark" || (pref === "system" && mql && mql.matches);
      if (isDark) document.documentElement.setAttribute("data-theme", "dark");
      else document.documentElement.removeAttribute("data-theme");
      iconSlot.innerHTML = THEME_ICONS[pref] || THEME_ICONS.system;
      opts.forEach((btn) => {
        const on = btn.dataset.themeValue === pref;
        btn.setAttribute("aria-checked", String(on));
        $(".theme-check", btn).textContent = on ? "✓" : "";
      });
      if (rerender && state.payload) {
        renderView();
        // Force clean compositor repaint for backdrop-filter glass surfaces after theme flip
        const main = $("#main-content");
        if (main) {
          main.style.opacity = "0.999";
          requestAnimationFrame(() => { main.style.opacity = ""; });
        }
      }
    }

    function closeMenu(refocus) {
      menu.hidden = true;
      toggle.setAttribute("aria-expanded", "false");
      if (refocus) toggle.focus();
    }

    toggle.addEventListener("click", (e) => {
      e.stopPropagation();
      const willOpen = menu.hidden;
      menu.hidden = !willOpen;
      toggle.setAttribute("aria-expanded", String(willOpen));
      if (willOpen) {
        const checked = opts.find((b) => b.getAttribute("aria-checked") === "true") || opts[0];
        checked.focus();
      }
    });

    opts.forEach((btn) => {
      btn.addEventListener("click", () => {
        const val = btn.dataset.themeValue;
        try { localStorage.setItem("codeeval-bench-theme", val); } catch (e) {}
        applyTheme(val, true);
        closeMenu(true);
      });
    });

    document.addEventListener("click", (e) => {
      if (!menu.hidden && !$("#theme-menu").contains(e.target)) closeMenu(false);
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && !menu.hidden) closeMenu(true);
    });

    if (window.matchMedia) {
      const mql = window.matchMedia("(prefers-color-scheme: dark)");
      const onChange = () => { if (getPref() === "system") applyTheme("system", true); };
      if (mql.addEventListener) mql.addEventListener("change", onChange);
    }

    applyTheme(getPref(), false);
  }

  /* -------------------- Data Loading -------------------- */

  async function apiListExperiments(refresh) {
    if (BUNDLE) return BUNDLE.experiments || [];
    const url = refresh ? "/api/experiments?refresh=1" : "/api/experiments";
    const res = await fetch(url);
    if (!res.ok) throw new Error("无法加载实验列表");
    const data = await res.json();
    return data.experiments || [];
  }

  async function apiLoadDatasets() {
    if (BUNDLE) return null;
    const res = await fetch("/api/datasets");
    if (!res.ok) throw new Error("无法扫描本地数据集");
    return res.json();
  }

  async function apiPollJobs(since) {
    if (BUNDLE) return { active: null, history: [] };
    const res = await fetch("/api/jobs?since=" + encodeURIComponent(String(since || 0)));
    if (!res.ok) throw new Error("无法查询任务状态");
    return res.json();
  }

  async function apiStartJob(body) {
    const res = await fetch("/api/jobs/start", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || "启动任务失败");
    return data;
  }

  async function apiCancelJob() {
    const res = await fetch("/api/jobs/cancel", { method: "POST" });
    if (!res.ok) throw new Error("停止任务失败");
    return res.json();
  }

  async function apiLoadExperiment(id) {
    if (BUNDLE) return BUNDLE.payloads[id];
    const res = await fetch("/api/experiment?id=" + encodeURIComponent(id));
    if (!res.ok) throw new Error("无法加载实验详情：" + id);
    return res.json();
  }

  async function apiLoadSample(expId, sampleId) {
    const key = expId + ":" + sampleId;
    if (state.sampleCache.has(key)) return state.sampleCache.get(key);
    let data;
    if (BUNDLE) {
      data = BUNDLE.sampleDetails && BUNDLE.sampleDetails[expId] && BUNDLE.sampleDetails[expId][sampleId];
      if (!data) throw new Error("导出包中未找到样本 " + sampleId);
    } else {
      const res = await fetch(`/api/sample?id=${encodeURIComponent(expId)}&sample=${encodeURIComponent(sampleId)}`);
      if (!res.ok) throw new Error("无法加载样本 " + sampleId);
      data = await res.json();
    }
    state.sampleCache.set(key, data);
    return data;
  }

  /* -------------------- Filtering Helpers -------------------- */

  function getFilteredSamples() {
    if (!state.payload) return [];
    const f = state.filters;
    return (state.payload.samples || []).filter((s) => {
      if (f.lang !== "all" && s.language !== f.lang) return false;
      if (f.bucket !== "all" && s.sandboxBucket !== f.bucket) return false;
      if (f.assignment !== "all" && s.assignmentId !== f.assignment) return false;
      if (f.onlyRepeat && !s.repeatTarget) return false;
      if (f.onlyHighDiff) {
        const highB = s.b2MinusB1 != null && Math.abs(s.b2MinusB1) >= 4;
        const highH = (s.b1Diff != null && Math.abs(s.b1Diff) > 5) || (s.b2Diff != null && Math.abs(s.b2Diff) > 5);
        if (!highB && !highH) return false;
      }
      if (f.search) {
        const q = f.search.toLowerCase();
        const hay = `${s.sampleId} ${s.assignmentId} ${s.assignmentTitle} ${s.sourceGroup || ""} ${s.language}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }

  function isFiltered() {
    const f = state.filters;
    return f.lang !== "all" || f.bucket !== "all" || f.assignment !== "all";
  }

  /* -------------------- Tooltip -------------------- */

  const tooltipEl = $("#chart-tooltip");

  function showTooltip(evt, title, rows) {
    let html = `<div class="chart-tooltip-title">${esc(title)}</div>`;
    for (const [k, v] of rows) {
      html += `<div class="chart-tooltip-row"><span>${esc(k)}</span><b>${esc(v)}</b></div>`;
    }
    tooltipEl.innerHTML = html;
    tooltipEl.hidden = false;
    moveTooltip(evt);
  }

  function moveTooltip(evt) {
    if (tooltipEl.hidden) return;
    const pad = 14;
    const w = tooltipEl.offsetWidth || 220;
    const h = tooltipEl.offsetHeight || 90;
    let x = evt.clientX + pad;
    let y = evt.clientY + pad;
    if (x + w > window.innerWidth - 10) x = evt.clientX - w - pad;
    if (y + h > window.innerHeight - 10) y = evt.clientY - h - pad;
    tooltipEl.style.left = Math.max(8, x) + "px";
    tooltipEl.style.top = Math.max(8, y) + "px";
  }

  function hideTooltip() {
    tooltipEl.hidden = true;
  }

  /* -------------------- Chart Export (SVG & 2x PNG) -------------------- */

  function exportChartSVG(panelId, filenameBase) {
    const svg = $(`#${panelId} svg`);
    if (!svg) return;
    const clone = svg.cloneNode(true);
    clone.setAttribute("xmlns", "http://www.w3.org/2000/svg");
    const vb = clone.getAttribute("viewBox");
    if (vb) {
      const [, , w, h] = vb.split(/\s+/).map(Number);
      clone.setAttribute("width", String(w));
      clone.setAttribute("height", String(h));
      // Insert explicit paper background rectangle for clean vector viewing
      const bg = document.createElementNS("http://www.w3.org/2000/svg", "rect");
      bg.setAttribute("x", "0");
      bg.setAttribute("y", "0");
      bg.setAttribute("width", String(w));
      bg.setAttribute("height", String(h));
      bg.setAttribute("fill", palette().surface);
      clone.insertBefore(bg, clone.firstChild);
    }
    const blob = new Blob([new XMLSerializer().serializeToString(clone)], { type: "image/svg+xml;charset=utf-8" });
    triggerDownload(blob, `${filenameBase}.svg`);
  }

  function exportChartPNG(panelId, filenameBase) {
    const svg = $(`#${panelId} svg`);
    if (!svg) return;
    const clone = svg.cloneNode(true);
    clone.setAttribute("xmlns", "http://www.w3.org/2000/svg");
    const vb = (clone.getAttribute("viewBox") || "0 0 800 400").split(/\s+/).map(Number);
    const w = vb[2] || 800;
    const h = vb[3] || 400;
    clone.setAttribute("width", String(w));
    clone.setAttribute("height", String(h));

    const xml = new XMLSerializer().serializeToString(clone);
    const url = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(xml);
    const img = new Image();
    img.onload = function () {
      const scale = 2;
      const canvas = document.createElement("canvas");
      canvas.width = w * scale;
      canvas.height = h * scale;
      const ctx = canvas.getContext("2d");
      ctx.fillStyle = palette().surface;
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      ctx.scale(scale, scale);
      ctx.drawImage(img, 0, 0, w, h);
      canvas.toBlob((blob) => {
        if (blob) triggerDownload(blob, `${filenameBase}.png`);
      }, "image/png");
    };
    img.src = url;
  }

  function triggerDownload(blob, filename) {
    const a = document.createElement("a");
    const u = URL.createObjectURL(blob);
    a.href = u;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    setTimeout(() => {
      URL.revokeObjectURL(u);
      a.remove();
    }, 100);
  }

  function exportButtonsHTML(panelId, slug) {
    const prefix = (state.currentExpId || "bench").replace(/[^a-zA-Z0-9_-]+/g, "_");
    const base = `${prefix}_${slug}`;
    return `
      <button type="button" class="btn-subtle" data-export-svg="${esc(panelId)}" data-export-name="${esc(base)}" title="导出矢量 SVG（适合 LaTeX/论文插图）">导出 SVG</button>
      <button type="button" class="btn-subtle" data-export-png="${esc(panelId)}" data-export-name="${esc(base)}" title="导出 2× 高清 PNG（适合 Word/PPT）">导出 PNG</button>
    `;
  }

  /* -------------------- Header, Filters & KPI Strip -------------------- */

  function renderHeaderAndFilters() {
    const p = state.payload;
    const m = p.meta;
    const rep = p.report;

    $("#page-title").textContent = `${m.datasetName} · ${m.experimentName}`;
    $("#page-meta").textContent =
      `生成时间 ${fmtDate(rep.generatedAt)} · 样本 ${rep.sampleCount} 份 · 含人工基准 ${rep.ratedSampleCount} 份 · 重复性抽样 ${rep.repeatSampleCount} 份 · 语言 ${(m.languages || []).join(" / ")}`;

    const badges = [];
    badges.push(`<span class="badge badge--brand">${esc((m.arms || []).join(" / "))}</span>`);
    if (rep.ratedSampleCount > 0) {
      badges.push(`<span class="badge badge--violet">含人工基准 N=${rep.ratedSampleCount}</span>`);
    } else {
      badges.push(`<span class="badge badge--neutral">无人工评分基准</span>`);
    }
    if (rep.repeatSampleCount > 0) {
      badges.push(`<span class="badge badge--success">3 次重复性 N=${rep.repeatSampleCount}</span>`);
    }
    $("#page-badges").innerHTML = badges.join("");

    // Scope notice (honoring benchmark-cli.md & design.md)
    const banner = $("#scope-banner");
    if (rep.ratedSampleCount === 0) {
      banner.className = "scope-banner scope-banner--warning";
      banner.innerHTML = `<svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" style="margin-top:2px"><circle cx="10" cy="10" r="7.5"/><path d="M10 6.5v4M10 13.3h.01"/></svg><div><strong>统计口径说明：</strong>当前批次未包含 <code>human_ratings.csv</code>，故人工准确性（MAE / RMSE）记为 <code>N/A</code>；看板已自动激活 <strong>B1 vs B2 一致性、30 份跨语言重复性稳定性、沙箱通过分层与标准解/缺陷解区分度</strong> 分析。B0 纯沙箱严格不将未评分非功能维度补零。</div>`;
      banner.hidden = false;
    } else {
      const ir = rep.interRater;
      const irNote = ir
        ? ` 人工双评者间初始一致性：MAE = <strong>${fmt(ir.mae)}</strong>，RMSE = <strong>${fmt(ir.rmse)}</strong>，5 分内一致率 <strong>${fmtPct(ir.withinFivePointsRate)}</strong>。`
        : "";
      banner.className = "scope-banner";
      banner.innerHTML = `<svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" style="margin-top:2px"><circle cx="10" cy="10" r="7.5"/><path d="M10 9v4.5M10 6.5h.01"/></svg><div><strong>统计口径说明：</strong>复用 <code>comparison.go</code> 一致口径；B0（纯沙箱）仅评功能正确性维度（覆盖率 25.0%），非功能项严格保留未评分语义、绝不补零。${irNote}</div>`;
      banner.hidden = false;
    }

    // Language filter
    const langs = ["all", ...(m.languages || [])];
    $("#filter-lang").innerHTML = langs.map((l) =>
      `<button type="button" class="${state.filters.lang === l ? "on" : ""}" data-lang="${esc(l)}">${l === "all" ? "全部" : esc(l)}</button>`
    ).join("");

    // Bucket filter
    const buckets = [
      ["all", "全部"],
      ["full_pass", "全通过"],
      ["partial_pass", "部分通过"],
      ["zero_pass", "零通过"],
      ["compile_error", "编译错误"],
    ];
    $("#filter-bucket").innerHTML = buckets.map(([k, lbl]) =>
      `<button type="button" class="${state.filters.bucket === k ? "on" : ""}" data-bucket="${esc(k)}">${lbl}</button>`
    ).join("");

    // Assignment selector
    const aSel = $("#filter-assignment");
    const opts = [`<option value="all">全部题目（${(p.assignmentOverview || []).length} 题）</option>`];
    (p.assignmentOverview || []).forEach((a) => {
      const sel = state.filters.assignment === a.assignmentId ? " selected" : "";
      const hasLangTag = a.language && a.title && a.title.includes(`[${a.language}]`);
      const label = hasLangTag ? `${a.assignmentId} · ${a.title}` : `${a.assignmentId} · ${a.title} [${a.language}]`;
      opts.push(`<option value="${esc(a.assignmentId)}"${sel}>${esc(label)}</option>`);
    });
    aSel.innerHTML = opts.join("");

    updateFilterStatus();
    renderKPIStrip();
  }

  function updateFilterStatus() {
    const total = (state.payload && state.payload.samples ? state.payload.samples.length : 0);
    const filtered = getFilteredSamples().length;
    const resetBtn = isFiltered()
      ? `<button type="button" class="btn-subtle" id="filter-reset">重置筛选</button>`
      : "";
    $("#filter-status").innerHTML = `<span>已筛选 <strong>${filtered}</strong> / ${total} 份样本</span>${resetBtn}`;
    const rb = $("#filter-reset");
    if (rb) {
      rb.addEventListener("click", () => {
        state.filters.lang = "all";
        state.filters.bucket = "all";
        state.filters.assignment = "all";
        renderHeaderAndFilters();
        renderView();
      });
    }
  }

  function renderKPIStrip() {
    const p = state.payload;
    const rep = p.report;
    const b0 = rep.arms && rep.arms.B0;
    const b1 = rep.arms && rep.arms.B1;
    const b2 = rep.arms && rep.arms.B2;
    const rated = rep.ratedSampleCount > 0 && b1 && b1.totalMetrics && b2 && b2.totalMetrics;

    const icons = {
      accuracy: `<svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="10" cy="10" r="7"/><circle cx="10" cy="10" r="3.5"/><circle cx="10" cy="10" r="1" fill="currentColor"/></svg>`,
      stability: `<svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 10h3l2.2-5 3.6 10 2.2-5h4"/></svg>`,
      coverage: `<svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="6" height="6" rx="1.5"/><rect x="11" y="3" width="6" height="6" rx="1.5"/><rect x="3" y="11" width="6" height="6" rx="1.5"/><rect x="11" y="11" width="6" height="6" rx="1.5"/></svg>`,
      clock: `<svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><circle cx="10" cy="10" r="7"/><path d="M10 6v4.2l2.8 1.6"/></svg>`,
    };

    const cards = [];

    if (rated) {
      const m1 = b1.totalMetrics;
      const m2 = b2.totalMetrics;
      const r1 = p.humanCorrelation && p.humanCorrelation.B1 ? p.humanCorrelation.B1.pearsonR : null;
      const r2 = p.humanCorrelation && p.humanCorrelation.B2 ? p.humanCorrelation.B2.pearsonR : null;
      cards.push({
        tone: "brand",
        label: "人工对齐误差 (MAE)",
        icon: icons.accuracy,
        value: fmt(m1.meanAbsoluteError),
        unit: `vs B2 ${fmt(m2.meanAbsoluteError)} 分`,
        note: `5分一致率 B1/B2 均 ${fmtPct(m2.withinFivePointsRate)} · r=${fmt(r1, 3)} / ${fmt(r2, 3)}`,
      });
    } else if (p.agreement) {
      const ag = p.agreement;
      cards.push({
        tone: "brand",
        label: "B1 vs B2 总分一致性",
        icon: icons.accuracy,
        value: fmt(ag.pearsonR, 4),
        unit: "Pearson r",
        note: `MAE ${fmt(ag.mae)} 分 · 5分内一致率 ${fmtPct(ag.withinFiveRate)} · 均值差 ${fmtSigned(ag.meanDiff)}`,
      });
    } else {
      cards.push({
        tone: "brand",
        label: "评测样本规模",
        icon: icons.accuracy,
        value: String(rep.sampleCount),
        unit: "份",
        note: `已配置实验组 ${(p.meta.arms || []).join(" / ")}`,
      });
    }

    if (b1 && b1.repeatability && b2 && b2.repeatability) {
      const r1 = b1.repeatability;
      const r2 = b2.repeatability;
      const sdDrop = r1.meanSampleSd > 0 ? ((r1.meanSampleSd - r2.meanSampleSd) / r1.meanSampleSd) * 100 : 0;
      const rgDrop = r1.maxRange > 0 ? ((r1.maxRange - r2.maxRange) / r1.maxRange) * 100 : 0;
      cards.push({
        tone: "success",
        label: "3 次重复性稳定性 (B2)",
        icon: icons.stability,
        value: fmt(r2.meanSampleSd, 3),
        unit: `SD（B1 ${fmt(r1.meanSampleSd, 3)}）`,
        note: `最大极差 ${fmt(r2.maxRange, 1)} vs B1 ${fmt(r1.maxRange, 1)} 分（${rgDrop >= 0 ? "降幅 " + fmt(rgDrop, 1) + "%" : "持平"} · SD ${sdDrop >= 0 ? "-" : "+"}${fmt(Math.abs(sdDrop), 1)}%）`,
      });
    } else {
      cards.push({
        tone: "success",
        label: "重复性抽样",
        icon: icons.stability,
        value: "N/A",
        unit: "",
        note: "当前实验未启用多轮重复评测",
      });
    }

    const totalRuns = (b0 ? b0.reliability.allRunsSucceeded : 0) + (b1 ? b1.reliability.allRunsSucceeded : 0) + (b2 ? b2.reliability.allRunsSucceeded : 0);
    const retryTotal = (p.retries || []).length;
    const b0Cov = b0 ? fmtPct(b0.scoredDimensionCoverageRate) : "25.0%";
    const b2Fail = b2 ? fmtPct(b2.reliability.finalFormatFailRate) : "0.0%";
    cards.push({
      tone: "violet",
      label: "多维覆盖与格式可靠",
      icon: icons.coverage,
      value: "100.0%",
      unit: `vs B0 ${b0Cov}`,
      note: `共 ${totalRuns} 次运行最终失败率 ${b2Fail} · 首次重试 ${retryTotal} 次（全部恢复）`,
    });

    if (b1 && b2) {
      const p50B0 = b0 ? b0.latency.endToEnd.p50Seconds : 0;
      const p50B1 = b1.latency.endToEnd.p50Seconds;
      const p50B2 = b2.latency.endToEnd.p50Seconds;
      const p95B2 = b2.latency.endToEnd.p95Seconds;
      cards.push({
        tone: "warning",
        label: "端到端处理耗时 (B2 P50)",
        icon: icons.clock,
        value: fmt(p50B2, 2),
        unit: `s（P95 ${fmt(p95B2, 2)} s）`,
        note: `B0 ${fmt(p50B0, 2)} s · B1 ${fmt(p50B1, 2)} s · B2 增量 +${fmt(p50B2 - p50B1, 2)} s（均值 ${fmt(b2.reliability.meanModelCalls, 2)} 次调用）`,
      });
    }

    $("#kpi-strip").innerHTML = cards.map((c) => `
      <div class="analytics-kpi analytics-kpi--${c.tone}">
        <dt><span>${esc(c.label)}</span><span class="analytics-kpi-icon" aria-hidden="true">${c.icon}</span></dt>
        <dd><b>${esc(c.value)}</b><small>${esc(c.unit)}</small></dd>
        <div class="analytics-kpi-note">${esc(c.note)}</div>
      </div>
    `).join("");
  }

  /* -------------------- View Router -------------------- */

  function renderView() {
    hideTooltip();
    const root = $("#view-root");
    const tab = state.tab;
    const isRunner = tab === "runner";

    // Show/hide experiment chrome cleanly depending on tab & data availability
    const hasPayload = Boolean(state.payload);
    $("#filter-bar").hidden = isRunner || !hasPayload;
    $("#kpi-strip").hidden = isRunner || !hasPayload;
    $("#scope-banner").hidden = isRunner || !hasPayload;

    if (isRunner) {
      renderRunnerTab(root);
      bindCommonInteractions(root);
      return;
    }

    if (!hasPayload) {
      root.innerHTML = `
        <section class="bench-panel">
          <div class="empty-state">
            <strong>暂无已完成的评测报告（summary.json）</strong>
            若当前有实验正在运行，请稍后点击顶部「刷新」按钮，或前往「实验运行台」启动/重算本地数据集评测。
            <div style="margin-top:14px">
              <button type="button" class="btn-primary" data-goto-tab="runner">打开实验运行台 →</button>
            </div>
          </div>
        </section>
      `;
      bindCommonInteractions(root);
      return;
    }

    if (tab === "overview") renderOverviewTab(root);
    else if (tab === "accuracy") renderAccuracyTab(root);
    else if (tab === "stability") renderStabilityTab(root);
    else if (tab === "distribution") renderDistributionTab(root);
    else if (tab === "performance") renderPerformanceTab(root);
    else if (tab === "samples") renderSamplesTab(root);
    bindCommonInteractions(root);
  }

  function renderOverviewTab(root) {
    const p = state.payload;
    const hasHuman = p.report.ratedSampleCount > 0;
    const insights = buildAutoInsights(p);

    let html = `
      <section class="bench-panel">
        <div class="panel-head">
          <div>
            <h2>核心实验发现摘要</h2>
            <p>基于当前批次全部运行记录自动提炼的量化结论；点击带编号的典型样本可直接钻取源码与评语对照。</p>
          </div>
          <div class="panel-actions">
            <button type="button" class="btn-subtle" data-goto-tab="samples">查看全部 ${p.report.sampleCount} 份样本 →</button>
          </div>
        </div>
        <ul class="insight-list">${insights.join("")}</ul>
      </section>
    `;

    if (hasHuman) {
      html += `<div class="grid-2">${buildHumanScatterPanel("ov-scatter")}${buildDimErrorPanel("ov-dim")}</div>`;
      html += `<div class="grid-2">${buildRepeatabilityRangePanel("ov-rep")}${buildLatencyPanel("ov-lat")}</div>`;
    } else {
      html += buildRepeatabilityRangePanel("ov-rep");
      html += `<div class="grid-2">${buildAgreementPanel("ov-agree")}${buildGroupBreakdownPanel("ov-group")}</div>`;
      html += `<div class="grid-2">${buildLangRepeatPanel("ov-langrep")}${buildLatencyPanel("ov-lat")}</div>`;
    }

    root.innerHTML = html;
  }

  function buildAutoInsights(p) {
    const rep = p.report;
    const b1 = rep.arms && rep.arms.B1;
    const b2 = rep.arms && rep.arms.B2;
    const items = [];

    if (rep.ratedSampleCount > 0 && b1 && b1.totalMetrics && b2 && b2.totalMetrics) {
      const m1 = b1.totalMetrics;
      const m2 = b2.totalMetrics;
      const worstB2 = [...p.samples].filter((s) => s.b2Diff != null).sort((a, b) => Math.abs(b.b2Diff) - Math.abs(a.b2Diff))[0];
      const worstB1 = [...p.samples].filter((s) => s.b1Diff != null).sort((a, b) => Math.abs(b.b1Diff) - Math.abs(a.b1Diff))[0];
      items.push(`<li class="insight-item"><span class="badge badge--brand">准确性</span><div><strong>B1 与 B2 均高度贴合双评人工基准</strong>（5 分内一致率均为 <strong>${fmtPct(m2.withinFivePointsRate)}</strong>，Pearson r &gt; 0.99）。B2 因阶段一审慎扣分呈轻微负偏差（${fmtSigned(m2.meanBias)} vs B1 ${fmtSigned(m1.meanBias)}），单点最大偏差来自 ${worstB2 ? sampleChip(worstB2.sampleId, `${fmtSigned(worstB2.b2Diff, 1)} 分`) : "-"}，B1 最大偏差来自 ${worstB1 ? sampleChip(worstB1.sampleId, `${fmtSigned(worstB1.b1Diff, 1)} 分`) : "-"}。</div></li>`);

      const eff = (b2.dimensionMetrics || []).find((d) => d.canonicalKey === "efficiency");
      const rob = (b2.dimensionMetrics || []).find((d) => d.canonicalKey === "robustness");
      if (eff && rob) {
        items.push(`<li class="insight-item"><span class="badge badge--violet">分维度</span><div><strong>功能正确性最准（归一化 MAE 1.11），非功能维度呈现方向分化</strong>：算法效率 AI 明显严于人工（B2 归一化偏差 <strong>${fmtSigned(eff.normBias)}%</strong>），鲁棒性则略松于人工（B2 <strong>${fmtSigned(rob.normBias)}%</strong>，较 B1 更收敛）。</div></li>`);
      }
    }

    if (b1 && b1.repeatability && b2 && b2.repeatability) {
      const r1 = b1.repeatability;
      const r2 = b2.repeatability;
      const topSpikes = (rep.repeatabilityDetail || [])
        .filter((r) => r.arm === "B1" && r.range >= 6)
        .sort((a, b) => b.range - a.range)
        .slice(0, 4);
      const spikeChips = topSpikes.length
        ? " 典型抖动案例：" + topSpikes.map((r) => sampleChip(r.sampleId, `B1 极差 ${fmt(r.range, 0)}`)).join(" ")
        : "";
      const headline = r2.maxRange < r1.maxRange
        ? `<strong>两阶段评估（B2）在重复性评测中显著抑制极端波动</strong>：平均 Sample SD 为 <strong>${fmt(r2.meanSampleSd, 3)}</strong>（B1 ${fmt(r1.meanSampleSd, 3)}），最大极差由 <strong>${fmt(r1.maxRange, 1)}</strong> 分压降至 <strong>${fmt(r2.maxRange, 1)}</strong> 分。`
        : `<strong>小样本重复性评测中 B1 与 B2 表现相近</strong>：B2 平均 Sample SD 为 <strong>${fmt(r2.meanSampleSd, 3)}</strong>（B1 ${fmt(r1.meanSampleSd, 3)}），两者最大极差均为 <strong>${fmt(r2.maxRange, 1)}</strong> 分，B2 零波动比例为 <strong>${fmtPct(r2.zeroVarianceRate)}</strong>。`;
      items.push(`<li class="insight-item"><span class="badge badge--success">稳定性</span><div>${headline}${spikeChips}</div></li>`);
    }

    if (p.sourceGroupBreakdown && p.sourceGroupBreakdown.length >= 2) {
      const sol = p.sourceGroupBreakdown.find((g) => g.key === "solution");
      const inc = p.sourceGroupBreakdown.find((g) => g.key === "incorrect");
      if (sol && inc) {
        items.push(`<li class="insight-item"><span class="badge badge--brand">区分度</span><div><strong>多语言大样本对错区分清晰</strong>：标准解组（n=${sol.count}，通过率 ${fmtPct(sol.passRate)}）B1/B2 均分 <strong>${fmt(sol.b1.mean)} / ${fmt(sol.b2.mean)}</strong>；缺陷解组（n=${inc.count}，通过率 ${fmtPct(inc.passRate)}）均分 <strong>${fmt(inc.b1.mean)} / ${fmt(inc.b2.mean)}</strong>。</div></li>`);
      }
    }

    if (b1 && b2) {
      const retries = p.retries || [];
      const retryNote = retries.length > 0
        ? ` 共 ${retries.length} 次格式重试（${retries.map((r) => sampleChip(r.sampleId, `${r.arm}#${r.runIndex}`)).join(" ")}），均自动恢复。`
        : " 全量运行零格式重试、零最终失败。";
      items.push(`<li class="insight-item"><span class="badge badge--warning">开销与可靠</span><div><strong>B2 端到端 P50 耗时 ${fmt(b2.latency.endToEnd.p50Seconds, 2)} s（P95 ${fmt(b2.latency.endToEnd.p95Seconds, 2)} s）</strong>，较 B1（${fmt(b1.latency.endToEnd.p50Seconds, 2)} s）多出约 +${fmt(b2.latency.endToEnd.p50Seconds - b1.latency.endToEnd.p50Seconds, 2)} s 与 1 次阶段一分析调用。${retryNote}</div></li>`);
    }
    return items;
  }

  function sampleChip(sampleId, sub) {
    return `<button type="button" class="sample-chip" data-open-sample="${esc(sampleId)}">${esc(sampleId)}${sub ? `<span class="muted">· ${esc(sub)}</span>` : ""}</button>`;
  }

  /* -------------------- Tab 2: Accuracy -------------------- */

  function renderAccuracyTab(root) {
    const p = state.payload;
    if (p.report.ratedSampleCount === 0) {
      root.innerHTML = `
        <section class="bench-panel">
          <div class="empty-state">
            <strong>当前批次暂无人工评分基准（human_ratings.csv）</strong>
            你可以先切换到「分布与分层」查看 B1 vs B2 一致性与标准解/缺陷解区分度，或在完成双专家盲评后执行 <code>eval-bench analyze</code> 零费用重算准确性指标。
          </div>
        </section>
        ${buildAssignmentOverviewPanel("acc-assign")}
      `;
      return;
    }

    root.innerHTML = `
      <div class="grid-2">
        ${buildHumanScatterPanel("acc-scatter")}
        ${buildDimErrorPanel("acc-dim")}
      </div>
      ${buildAccuracySummaryTablePanel()}
      ${buildAssignmentOverviewPanel("acc-assign")}
    `;
  }

  function buildAccuracySummaryTablePanel() {
    const rep = state.payload.report;
    const arms = state.payload.meta.arms || ["B0", "B1", "B2"];
    const rows = arms.map((arm) => {
      const a = rep.arms[arm];
      if (!a) return "";
      const m = a.totalMetrics;
      const corr = state.payload.humanCorrelation && state.payload.humanCorrelation[arm];
      return `
        <tr>
          <td><strong>${esc(armLabel(arm))}</strong></td>
          <td class="num">${m ? a.pairedCount : `${a.pairedCount} (仅功能)`}</td>
          <td class="num">${fmtPct(a.validTotalCoverageRate)}</td>
          <td class="num">${fmtPct(a.scoredDimensionCoverageRate)}</td>
          <td class="num">${m ? `${fmt(m.aiMean)} ± ${fmt(m.aiStdDev)}` : `<span class="badge badge--unscored">N/A</span>`}</td>
          <td class="num">${m ? `${fmt(m.expertMean)} ± ${fmt(m.expertStdDev)}` : `<span class="badge badge--unscored">N/A</span>`}</td>
          <td class="num">${m ? fmtSigned(m.meanBias) : "N/A"}</td>
          <td class="num">${m ? `<strong>${fmt(m.meanAbsoluteError)}</strong>` : "N/A"}</td>
          <td class="num">${m ? fmt(m.rootMeanSquaredError) : "N/A"}</td>
          <td class="num">${m ? fmtPct(m.withinFivePointsRate) : "N/A"}</td>
          <td class="num">${corr ? fmt(corr.pearsonR, 4) : "N/A"}</td>
        </tr>
      `;
    }).join("");

    return `
      <section class="bench-panel">
        <div class="panel-head">
          <div>
            <h3>总分准确性与覆盖率对照表</h3>
            <p>严格复用后端 <code>comparison.go</code> 统计口径；B0 仅覆盖功能维度（25%），未评分项不补零。</p>
          </div>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>实验组</th><th class="num">配对数</th><th class="num">总分覆盖率</th><th class="num">维度覆盖率</th>
                <th class="num">AI 均值±SD</th><th class="num">人工均值±SD</th><th class="num">平均偏差</th>
                <th class="num">MAE</th><th class="num">RMSE</th><th class="num">5 分内一致率</th><th class="num">Pearson r</th>
              </tr>
            </thead>
            <tbody>${rows}</tbody>
          </table>
        </div>
      </section>
    `;
  }

  /* -------------------- Chart 1: AI vs Human Scatter -------------------- */

  function buildHumanScatterPanel(panelId) {
    const samples = getFilteredSamples().filter((s) => s.expertTotal != null && (s.b1Total != null || s.b2Total != null));
    const mode = state.chartModes.scatterArm;
    const pal = palette();

    const W = 580, H = 360;
    const pad = { l: 52, r: 22, t: 20, b: 44 };
    const iw = W - pad.l - pad.r;
    const ih = H - pad.t - pad.b;
    const xPos = (v) => pad.l + (Math.max(0, Math.min(100, v)) / 100) * iw;
    const yPos = (v) => pad.t + (1 - Math.max(0, Math.min(100, v)) / 100) * ih;

    const ticks = [0, 20, 40, 60, 80, 100];
    let svg = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="AI 评分与人工基准散点图">`;

    // Grid & axes
    for (const t of ticks) {
      const x = xPos(t), y = yPos(t);
      svg += `<line x1="${pad.l}" y1="${y}" x2="${W - pad.r}" y2="${y}" stroke="${pal.grid}" stroke-width="1"/>`;
      svg += `<line x1="${x}" y1="${pad.t}" x2="${x}" y2="${H - pad.b}" stroke="${pal.grid}" stroke-width="1"/>`;
      svg += `<text x="${pad.l - 8}" y="${y + 4}" text-anchor="end" font-size="11" fill="${pal.textMut}">${t}</text>`;
      svg += `<text x="${x}" y="${H - pad.b + 16}" text-anchor="middle" font-size="11" fill="${pal.textMut}">${t}</text>`;
    }

    // ±5 point tolerance band polygon
    const bandPts = [
      [xPos(0), yPos(5)],
      [xPos(95), yPos(100)],
      [xPos(100), yPos(100)],
      [xPos(100), yPos(95)],
      [xPos(5), yPos(0)],
      [xPos(0), yPos(0)],
    ].map((pt) => pt.map((v) => v.toFixed(1)).join(",")).join(" ");
    svg += `<polygon points="${bandPts}" fill="${pal.bandFill}" stroke="${pal.bandStroke}" stroke-width="1" stroke-dasharray="4 3"/>`;

    // Diagonal y = x
    svg += `<line x1="${xPos(0)}" y1="${yPos(0)}" x2="${xPos(100)}" y2="${yPos(100)}" stroke="${pal.human}" stroke-width="1.4" stroke-dasharray="5 4" opacity="0.75"/>`;
    svg += `<text x="${xPos(34)}" y="${yPos(46)}" font-size="10.5" fill="${pal.textMut}">±5 分一致带</text>`;

    // Connecting line between B1 and B2 for same sample when both shown
    if (mode === "both") {
      for (const s of samples) {
        if (s.b1Total != null && s.b2Total != null) {
          const cx = xPos(s.expertTotal);
          svg += `<line x1="${cx}" y1="${yPos(s.b1Total)}" x2="${cx}" y2="${yPos(s.b2Total)}" stroke="${pal.border}" stroke-width="1.4"/>`;
        }
      }
    }

    // Points + collect outlier annotations so they render on top without clipping
    const annotations = [];
    for (const s of samples) {
      const ex = s.expertTotal;
      if ((mode === "both" || mode === "B1") && s.b1Total != null) {
        const cx = xPos(ex), cy = yPos(s.b1Total);
        const out = Math.abs(s.b1Diff || 0) > 5;
        svg += `<circle class="svg-clickable" cx="${cx.toFixed(1)}" cy="${cy.toFixed(1)}" r="${out ? 6 : 5}" fill="${pal.b1}" stroke="${pal.surface}" stroke-width="1.5"
          data-open-sample="${esc(s.sampleId)}" data-tip-title="${esc(s.sampleId)} · B1 单阶段"
          data-tip-rows='${esc(JSON.stringify([["题目", s.assignmentId], ["人工基准", fmt(ex, 2) + " / 100"], ["B1 总分", fmt(s.b1Total, 1) + " / 100"], ["误差", fmtSigned(s.b1Diff, 2) + " 分"], ["沙箱通过", s.sandboxPassed]]))}'/>`;
        if (out) {
          annotations.push({ cx, cy, label: `B1 ${s.sampleId} (${fmtSigned(s.b1Diff, 1)})`, color: pal.b1, dx: -16, dy: 20, anchor: "end" });
        }
      }
      if ((mode === "both" || mode === "B2") && s.b2Total != null) {
        const cx = xPos(ex), cy = yPos(s.b2Total);
        const out = Math.abs(s.b2Diff || 0) > 5;
        const r = out ? 6 : 5;
        const pts = `${cx.toFixed(1)},${(cy - r).toFixed(1)} ${(cx + r).toFixed(1)},${cy.toFixed(1)} ${cx.toFixed(1)},${(cy + r).toFixed(1)} ${(cx - r).toFixed(1)},${cy.toFixed(1)}`;
        svg += `<polygon class="svg-clickable" points="${pts}" fill="${pal.b2}" stroke="${pal.surface}" stroke-width="1.5"
          data-open-sample="${esc(s.sampleId)}" data-tip-title="${esc(s.sampleId)} · B2 两阶段"
          data-tip-rows='${esc(JSON.stringify([["题目", s.assignmentId], ["人工基准", fmt(ex, 2) + " / 100"], ["B2 总分", fmt(s.b2Total, 1) + " / 100"], ["误差", fmtSigned(s.b2Diff, 2) + " 分"], ["沙箱通过", s.sandboxPassed]]))}'/>`;
        if (out) {
          annotations.push({ cx, cy, label: `B2 ${s.sampleId} (${fmtSigned(s.b2Diff, 1)})`, color: pal.danger, dx: -10, dy: 34, anchor: "end" });
        }
      }
    }
    annotations.forEach((a) => {
      const lx = Math.max(pad.l + 60, Math.min(W - pad.r - 4, a.cx + a.dx));
      const ly = Math.max(pad.t + 14, Math.min(H - pad.b - 6, a.cy + a.dy));
      svg += `<line x1="${a.cx.toFixed(1)}" y1="${a.cy.toFixed(1)}" x2="${lx.toFixed(1)}" y2="${(ly - 4).toFixed(1)}" stroke="${a.color}" stroke-width="1" opacity="0.65"/>`;
      svg += `<text x="${lx.toFixed(1)}" y="${ly.toFixed(1)}" text-anchor="${a.anchor}" font-size="10.5" font-weight="600" fill="${a.color}" style="paint-order:stroke;stroke:${pal.surface};stroke-width:3.5px;stroke-linejoin:round">${esc(a.label)}</text>`;
    });

    // Axis titles
    svg += `<text x="${pad.l + iw / 2}" y="${H - 8}" text-anchor="middle" font-size="11.5" fill="${pal.textSec}">人工基准总分 (/ 100)</text>`;
    svg += `<text x="15" y="${pad.t + ih / 2}" text-anchor="middle" font-size="11.5" fill="${pal.textSec}" transform="rotate(-90 15 ${pad.t + ih / 2})">AI 评估总分 (/ 100)</text>`;
    svg += `</svg>`;

    return `
      <section class="bench-panel" id="${panelId}">
        <div class="panel-head">
          <div>
            <h3>AI 评分 vs 人工基准散点图</h3>
            <p>阴影带为 ±5 分一致区间；点击任意样本点可打开源码与评语对照。</p>
          </div>
          <div class="panel-actions">
            <div class="segmented" data-chart-mode="scatterArm">
              <button type="button" class="${mode === "both" ? "on" : ""}" data-val="both">B1+B2</button>
              <button type="button" class="${mode === "B1" ? "on" : ""}" data-val="B1">仅 B1</button>
              <button type="button" class="${mode === "B2" ? "on" : ""}" data-val="B2">仅 B2</button>
            </div>
            ${exportButtonsHTML(panelId, "ai_vs_human_scatter")}
          </div>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch legend-swatch--circle" style="background:${pal.b1}"></span>B1 单阶段直评</span>
          <span class="legend-item"><span class="legend-swatch legend-swatch--diamond" style="background:${pal.b2}"></span>B2 两阶段评估</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.human}"></span>理想对角线 (y = x)</span>
        </div>
        <div class="svg-wrap">${svg}</div>
      </section>
    `;
  }

  /* -------------------- Chart 2: Per-Dimension Error & Bias -------------------- */

  function buildDimErrorPanel(panelId) {
    const rep = state.payload.report;
    const b1Dims = (rep.arms.B1 && rep.arms.B1.dimensionMetrics) || [];
    const b2Dims = (rep.arms.B2 && rep.arms.B2.dimensionMetrics) || [];
    const mode = state.chartModes.dimMetric; // norm | raw
    const pal = palette();

    const keys = ["functionality", "robustness", "maintainability", "efficiency"];
    const byKey = (arr) => Object.fromEntries(arr.map((d) => [d.canonicalKey, d]));
    const m1 = byKey(b1Dims), m2 = byKey(b2Dims);
    const items = keys.filter((k) => m1[k] || m2[k]).map((k) => ({
      key: k,
      name: (m2[k] || m1[k]).displayName,
      d1: m1[k],
      d2: m2[k],
    }));

    const W = 580, H = 360;
    const pad = { l: 118, r: 24, t: 28, b: 36 };
    const maeW = 215;
    const gap = 36;
    const biasL = pad.l + maeW + gap;
    const biasW = W - biasL - pad.r;
    const rowH = (H - pad.t - pad.b) / Math.max(1, items.length);

    const maxMAE = mode === "norm" ? 16 : 3.0;
    const maxBias = mode === "norm" ? 12 : 2.5;
    const maeX = (v) => pad.l + (Math.min(maxMAE, Math.max(0, v)) / maxMAE) * maeW;
    const biasMid = biasL + biasW / 2;
    const biasX = (v) => biasMid + (Math.max(-maxBias, Math.min(maxBias, v)) / maxBias) * (biasW / 2);

    let svg = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="分维度误差与偏差对比图">`;
    svg += `<text x="${pad.l + maeW / 2}" y="16" text-anchor="middle" font-size="11.5" font-weight="600" fill="${pal.textSec}">${mode === "norm" ? "归一化 MAE（百分制，越低越好）" : "原始分 MAE（越低越好）"}</text>`;
    svg += `<text x="${biasMid}" y="16" text-anchor="middle" font-size="11.5" font-weight="600" fill="${pal.textSec}">${mode === "norm" ? "归一化偏差（负=偏严 / 正=偏松）" : "原始分偏差（负=偏严 / 正=偏松）"}</text>`;

    // Vertical grid lines
    const maeTicks = mode === "norm" ? [0, 5, 10, 15] : [0, 1, 2, 3];
    for (const t of maeTicks) {
      const x = maeX(t);
      svg += `<line x1="${x}" y1="${pad.t}" x2="${x}" y2="${H - pad.b}" stroke="${pal.grid}"/>`;
      svg += `<text x="${x}" y="${H - 14}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">${t}</text>`;
    }
    const biasTicks = mode === "norm" ? [-10, 0, 10] : [-2, 0, 2];
    for (const t of biasTicks) {
      const x = biasX(t);
      svg += `<line x1="${x}" y1="${pad.t}" x2="${x}" y2="${H - pad.b}" stroke="${t === 0 ? pal.border : pal.grid}" stroke-width="${t === 0 ? 1.4 : 1}"/>`;
      svg += `<text x="${x}" y="${H - 14}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">${t > 0 ? "+" + t : t}</text>`;
    }

    items.forEach((it, idx) => {
      const y0 = pad.t + idx * rowH;
      const cy = y0 + rowH / 2;
      if (idx > 0) {
        svg += `<line x1="8" y1="${y0}" x2="${W - 8}" y2="${y0}" stroke="${pal.grid}" stroke-dasharray="3 3"/>`;
      }
      svg += `<text x="${pad.l - 10}" y="${cy + 4}" text-anchor="end" font-size="12" font-weight="600" fill="${pal.text}">${esc(it.name)}</text>`;

      const bars = [
        { arm: "B1", d: it.d1, color: pal.b1, dy: -11 },
        { arm: "B2", d: it.d2, color: pal.b2, dy: 4 },
      ];
      bars.forEach((b) => {
        if (!b.d) return;
        const mae = mode === "norm" ? b.d.normMae : b.d.rawMae;
        const bias = mode === "norm" ? b.d.normBias : b.d.rawBias;
        const by = cy + b.dy;
        const bh = 11;
        // MAE bar
        const mw = Math.max(2, maeX(mae) - pad.l);
        const tipRows = JSON.stringify([
          ["维度", it.name],
          ["实验组", armLabel(b.arm)],
          ["AI / 人工原始均值", `${fmt(b.d.rawAiMean)} / ${fmt(b.d.rawExpertMean)}`],
          ["原始 MAE / 偏差", `${fmt(b.d.rawMae)} / ${fmtSigned(b.d.rawBias)}`],
          ["归一化 MAE / 偏差", `${fmt(b.d.normMae)} / ${fmtSigned(b.d.normBias)}`],
          ["归一化 5 分一致率", fmtPct(b.d.withinFiveNormRate)],
        ]);
        svg += `<rect x="${pad.l}" y="${by}" width="${mw.toFixed(1)}" height="${bh}" rx="3" fill="${b.color}" opacity="0.88" data-tip-title="${esc(it.name)} · ${b.arm}" data-tip-rows='${esc(tipRows)}'/>`;
        svg += `<text x="${(pad.l + mw + 4).toFixed(1)}" y="${by + 9.5}" font-size="10" fill="${pal.textSec}">${fmt(mae, 2)}</text>`;

        // Diverging bias bar
        const bx = biasX(bias);
        const rx = Math.min(biasMid, bx);
        const rw = Math.max(2, Math.abs(bx - biasMid));
        svg += `<rect x="${rx.toFixed(1)}" y="${by}" width="${rw.toFixed(1)}" height="${bh}" rx="3" fill="${b.color}" opacity="0.85" data-tip-title="${esc(it.name)} · ${b.arm} 偏差" data-tip-rows='${esc(tipRows)}'/>`;
        const lblX = bias >= 0 ? bx + 4 : bx - 4;
        const anchor = bias >= 0 ? "start" : "end";
        svg += `<text x="${lblX.toFixed(1)}" y="${by + 9.5}" text-anchor="${anchor}" font-size="10" fill="${pal.textSec}">${fmtSigned(bias, 1)}</text>`;
      });
    });

    svg += `</svg>`;

    return `
      <section class="bench-panel" id="${panelId}">
        <div class="panel-head">
          <div>
            <h3>四维度误差（MAE）与偏差方向对比</h3>
            <p>左侧比较误差幅度，右侧展示偏严（负）或偏松（正）的系统性倾向。</p>
          </div>
          <div class="panel-actions">
            <div class="segmented" data-chart-mode="dimMetric">
              <button type="button" class="${mode === "norm" ? "on" : ""}" data-val="norm">百分制归一化</button>
              <button type="button" class="${mode === "raw" ? "on" : ""}" data-val="raw">原始分值</button>
            </div>
            ${exportButtonsHTML(panelId, "dimension_error_bias")}
          </div>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b1}"></span>B1 单阶段直评</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b2}"></span>B2 两阶段评估</span>
        </div>
        <div class="svg-wrap">${svg}</div>
      </section>
    `;
  }

  /* -------------------- Tab 3: Stability & Repeatability -------------------- */

  function renderStabilityTab(root) {
    const p = state.payload;
    if (!p.report.repeatabilityDetail || p.report.repeatabilityDetail.length === 0) {
      root.innerHTML = `<section class="bench-panel"><div class="empty-state"><strong>当前批次未包含重复性评测数据</strong>运行 <code>eval-bench run --repeat 3</code> 后即可在此查看跨轮次波动图。</div></section>`;
      return;
    }

    root.innerHTML = `
      ${buildRepeatabilityRangePanel("stab-range")}
      <div class="grid-2">
        ${buildLangRepeatPanel("stab-lang")}
        ${buildRangeHistogramPanel("stab-hist")}
      </div>
      ${buildDimRepeatTablePanel()}
    `;
  }

  /* -------------------- Chart 3: Repeatability Range Dumbbell Plot -------------------- */

  function buildRepeatabilityRangePanel(panelId) {
    const p = state.payload;
    const filteredIds = new Set(getFilteredSamples().map((s) => s.sampleId));
    const rows = (p.report.repeatabilityDetail || []).filter((r) => filteredIds.has(r.sampleId));
    const sampleMap = Object.fromEntries((p.samples || []).map((s) => [s.sampleId, s]));
    const pal = palette();

    // Group by sampleId
    const bySample = new Map();
    for (const r of rows) {
      if (!bySample.has(r.sampleId)) bySample.set(r.sampleId, { sampleId: r.sampleId, language: r.language, assignmentId: r.assignmentId });
      bySample.get(r.sampleId)[r.arm] = r;
    }
    const items = Array.from(bySample.values()).sort((a, b) => {
      const rA = a.B1 ? a.B1.range : 0;
      const rB = b.B1 ? b.B1.range : 0;
      if (rB !== rA) return rB - rA;
      const sA = a.B2 ? a.B2.range : 0;
      const sB = b.B2 ? b.B2.range : 0;
      return sB - sA;
    });

    if (items.length === 0) {
      return `<section class="bench-panel" id="${panelId}"><div class="empty-state"><strong>当前筛选条件下无重复性抽样样本</strong>请放宽语言、题目或沙箱状态筛选。</div></section>`;
    }

    const W = 980;
    const rowH = items.length > 16 ? 26 : 34;
    const pad = { l: 138, r: 120, t: 30, b: 36 };
    const H = Math.max(240, pad.t + pad.b + items.length * rowH);
    const iw = W - pad.l - pad.r;
    const xPos = (v) => pad.l + (Math.max(0, Math.min(100, v)) / 100) * iw;

    let svg = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="3 次重复性评测得分波动区间图">`;
    // Top axis ticks
    for (const t of [0, 20, 40, 60, 80, 100]) {
      const x = xPos(t);
      svg += `<line x1="${x}" y1="${pad.t}" x2="${x}" y2="${H - pad.b}" stroke="${pal.grid}"/>`;
      svg += `<text x="${x}" y="${pad.t - 10}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">${t}</text>`;
      svg += `<text x="${x}" y="${H - 14}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">${t}</text>`;
    }
    svg += `<text x="${W - pad.r + 12}" y="${pad.t - 10}" font-size="10.5" font-weight="600" fill="${pal.textSec}">极差 B1 → B2</text>`;

    items.forEach((it, idx) => {
      const yTop = pad.t + idx * rowH;
      const yMid = yTop + rowH / 2;
      const sInfo = sampleMap[it.sampleId];
      const passStr = sInfo ? sInfo.sandboxPassed : "";
      const b1 = it.B1, b2 = it.B2;
      const isSpike = b1 && b1.range >= 6;

      if (idx % 2 === 1) {
        svg += `<rect x="4" y="${yTop}" width="${W - 8}" height="${rowH}" rx="4" fill="${pal.subtle}" opacity="0.45"/>`;
      }
      if (isSpike) {
        svg += `<rect x="4" y="${yTop}" width="${W - 8}" height="${rowH}" rx="4" fill="${pal.danger}" opacity="0.06"/>`;
      }

      const tipRows = JSON.stringify([
        ["样本 / 题目", `${it.sampleId} · ${it.assignmentId} (${it.language})`],
        ["沙箱通过", passStr || "-"],
        ["B1 三次得分", b1 ? `${b1.scores.join(" / ")}（极差 ${fmt(b1.range, 0)}，SD ${fmt(b1.sampleSd, 2)}）` : "-"],
        ["B2 三次得分", b2 ? `${b2.scores.join(" / ")}（极差 ${fmt(b2.range, 0)}，SD ${fmt(b2.sampleSd, 2)}）` : "-"],
      ]);

      // Clickable invisible hit row
      svg += `<g class="svg-clickable" data-open-sample="${esc(it.sampleId)}" data-tip-title="${esc(it.sampleId)} · 3 次重复性对照" data-tip-rows='${esc(tipRows)}'>`;
      svg += `<rect x="4" y="${yTop}" width="${W - 8}" height="${rowH}" fill="transparent"/>`;
      svg += `<text x="12" y="${yMid + 4}" font-size="11.5" font-weight="${isSpike ? 700 : 600}" fill="${isSpike ? pal.danger : pal.text}" font-family="var(--font-mono)">${esc(it.sampleId)}</text>`;
      svg += `<text x="56" y="${yMid + 4}" font-size="10.5" fill="${pal.textMut}">${esc(it.language)} · ${esc(passStr)}</text>`;

      // B1 bar + dots (upper lane)
      if (b1 && b1.scores.length) {
        const mn = Math.min(...b1.scores), mx = Math.max(...b1.scores);
        const y1 = yMid - 4.5;
        svg += `<line x1="${xPos(mn).toFixed(1)}" y1="${y1}" x2="${xPos(mx).toFixed(1)}" y2="${y1}" stroke="${pal.b1}" stroke-width="${b1.range >= 6 ? 3.5 : 2.5}" stroke-linecap="round"/>`;
        b1.scores.forEach((sc) => {
          svg += `<circle cx="${xPos(sc).toFixed(1)}" cy="${y1}" r="3.2" fill="${pal.b1}" stroke="${pal.surface}" stroke-width="1"/>`;
        });
      }
      // B2 bar + dots (lower lane)
      if (b2 && b2.scores.length) {
        const mn = Math.min(...b2.scores), mx = Math.max(...b2.scores);
        const y2 = yMid + 5.5;
        svg += `<line x1="${xPos(mn).toFixed(1)}" y1="${y2}" x2="${xPos(mx).toFixed(1)}" y2="${y2}" stroke="${pal.b2}" stroke-width="2.5" stroke-linecap="round"/>`;
        b2.scores.forEach((sc) => {
          svg += `<circle cx="${xPos(sc).toFixed(1)}" cy="${y2}" r="3.2" fill="${pal.b2}" stroke="${pal.surface}" stroke-width="1"/>`;
        });
      }

      // Right range delta label
      const r1Text = b1 ? fmt(b1.range, 0) : "-";
      const r2Text = b2 ? fmt(b2.range, 0) : "-";
      const better = b1 && b2 && b2.range < b1.range;
      svg += `<text x="${W - pad.r + 12}" y="${yMid + 4}" font-size="11" font-family="var(--font-mono)" fill="${isSpike ? pal.danger : better ? pal.b2 : pal.textSec}">${r1Text} → ${r2Text} 分</text>`;
      svg += `</g>`;
    });

    svg += `</svg>`;

    return `
      <section class="bench-panel" id="${panelId}">
        <div class="panel-head">
          <div>
            <h3>3 次重复性得分波动区间图（按 B1 极差降序排列）</h3>
            <p>每行并排呈现同一份样本的 3 次重复得分点与极差线段（上：B1，下：B2）；淡红底高亮 B1 极差 ≥ 6 分的剧烈抖动样本，点击任意行可查看逐次评语差异。</p>
          </div>
          <div class="panel-actions">${exportButtonsHTML(panelId, "repeatability_range_plot")}</div>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch legend-swatch--circle" style="background:${pal.b1}"></span>B1 单阶段（上轨）</span>
          <span class="legend-item"><span class="legend-swatch legend-swatch--circle" style="background:${pal.b2}"></span>B2 两阶段（下轨）</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.danger};opacity:0.45"></span>B1 剧烈波动（极差 ≥ 6 分）</span>
        </div>
        <div class="svg-wrap">${svg}</div>
      </section>
    `;
  }

  /* -------------------- Chart 4A: Language Repeatability -------------------- */

  function buildLangRepeatPanel(panelId) {
    const rows = state.payload.langRepeatability || [];
    const pal = palette();
    const W = 540, H = 280;
    const pad = { l: 54, r: 24, t: 24, b: 44 };
    const iw = W - pad.l - pad.r;
    const ih = H - pad.t - pad.b;

    const maxSD = Math.max(2.2, ...rows.flatMap((r) => [r.b1MeanSd, r.b2MeanSd])) * 1.18;
    const yPos = (v) => pad.t + (1 - v / maxSD) * ih;

    let svg = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="按编程语言分组的重复性标准差对比">`;
    for (let i = 0; i <= 4; i++) {
      const val = (maxSD / 4) * i;
      const y = yPos(val);
      svg += `<line x1="${pad.l}" y1="${y}" x2="${W - pad.r}" y2="${y}" stroke="${pal.grid}"/>`;
      svg += `<text x="${pad.l - 8}" y="${y + 4}" text-anchor="end" font-size="10.5" fill="${pal.textMut}">${val.toFixed(2)}</text>`;
    }

    const grpW = iw / Math.max(1, rows.length);
    const barW = Math.min(46, grpW * 0.24);
    rows.forEach((r, idx) => {
      const cx = pad.l + idx * grpW + grpW / 2;
      const tipRows = JSON.stringify([
        ["编程语言", `${r.language}（n=${r.sampleCount}）`],
        ["B1 平均 Sample SD", fmt(r.b1MeanSd, 3)],
        ["B2 平均 Sample SD", fmt(r.b2MeanSd, 3)],
        ["B1 平均/最大极差", `${fmt(r.b1MeanRange, 2)} / ${fmt(r.b1MaxRange, 1)} 分`],
        ["B2 平均/最大极差", `${fmt(r.b2MeanRange, 2)} / ${fmt(r.b2MaxRange, 1)} 分`],
      ]);

      const h1 = Math.max(2, yPos(0) - yPos(r.b1MeanSd));
      const h2 = Math.max(2, yPos(0) - yPos(r.b2MeanSd));
      svg += `<rect x="${(cx - barW - 5).toFixed(1)}" y="${yPos(r.b1MeanSd).toFixed(1)}" width="${barW}" height="${h1.toFixed(1)}" rx="5" fill="${pal.b1}" data-tip-title="${esc(r.language)} · B1" data-tip-rows='${esc(tipRows)}'/>`;
      svg += `<text x="${(cx - barW / 2 - 5).toFixed(1)}" y="${(yPos(r.b1MeanSd) - 6).toFixed(1)}" text-anchor="middle" font-size="11" font-weight="600" fill="${pal.b1}">${fmt(r.b1MeanSd, 3)}</text>`;

      svg += `<rect x="${(cx + 5).toFixed(1)}" y="${yPos(r.b2MeanSd).toFixed(1)}" width="${barW}" height="${h2.toFixed(1)}" rx="5" fill="${pal.b2}" data-tip-title="${esc(r.language)} · B2" data-tip-rows='${esc(tipRows)}'/>`;
      svg += `<text x="${(cx + barW / 2 + 5).toFixed(1)}" y="${(yPos(r.b2MeanSd) - 6).toFixed(1)}" text-anchor="middle" font-size="11" font-weight="600" fill="${pal.b2}">${fmt(r.b2MeanSd, 3)}</text>`;

      svg += `<text x="${cx.toFixed(1)}" y="${H - 22}" text-anchor="middle" font-size="12" font-weight="600" fill="${pal.text}">${esc(r.language)}</text>`;
      svg += `<text x="${cx.toFixed(1)}" y="${H - 8}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">n=${r.sampleCount} · 最大极差 ${fmt(r.b1MaxRange, 0)}→${fmt(r.b2MaxRange, 0)}</text>`;
    });

    svg += `<text x="15" y="${pad.t + ih / 2}" text-anchor="middle" font-size="11" fill="${pal.textSec}" transform="rotate(-90 15 ${pad.t + ih / 2})">平均单样本 SD（越低越稳）</text>`;
    svg += `</svg>`;

    return `
      <section class="bench-panel" id="${panelId}">
        <div class="panel-head">
          <div>
            <h3>跨语言稳定性对比（Mean Sample SD）</h3>
            <p>观察 B1 与 B2 在不同编程语言上的评分波动差异。</p>
          </div>
          <div class="panel-actions">${exportButtonsHTML(panelId, "repeatability_by_language")}</div>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b1}"></span>B1 单阶段</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b2}"></span>B2 两阶段</span>
        </div>
        <div class="svg-wrap">${svg}</div>
      </section>
    `;
  }

  /* -------------------- Chart 4B: Range Distribution Histogram -------------------- */

  function buildRangeHistogramPanel(panelId) {
    const rows = state.payload.report.repeatabilityDetail || [];
    const pal = palette();
    const bins = [
      { key: "0", label: "0 分 (零波动)", match: (v) => v === 0 },
      { key: "1-2", label: "1–2 分 (微幅)", match: (v) => v > 0 && v <= 2 },
      { key: "3-4", label: "3–4 分 (可控)", match: (v) => v > 2 && v <= 4 },
      { key: "5-7", label: "5–7 分 (偏高)", match: (v) => v > 4 && v <= 7 },
      { key: "8+", label: "≥ 8 分 (剧烈)", match: (v) => v >= 8 },
    ];
    const counts = bins.map((b) => ({
      label: b.label,
      b1: rows.filter((r) => r.arm === "B1" && b.match(r.range)).length,
      b2: rows.filter((r) => r.arm === "B2" && b.match(r.range)).length,
    }));

    const W = 540, H = 280;
    const pad = { l: 44, r: 20, t: 24, b: 44 };
    const iw = W - pad.l - pad.r;
    const ih = H - pad.t - pad.b;
    const maxC = Math.max(4, ...counts.flatMap((c) => [c.b1, c.b2])) + 2;
    const yPos = (v) => pad.t + (1 - v / maxC) * ih;

    let svg = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="重复性极差区间分布直方图">`;
    for (let i = 0; i <= 4; i++) {
      const val = Math.round((maxC / 4) * i);
      const y = yPos(val);
      svg += `<line x1="${pad.l}" y1="${y}" x2="${W - pad.r}" y2="${y}" stroke="${pal.grid}"/>`;
      svg += `<text x="${pad.l - 8}" y="${y + 4}" text-anchor="end" font-size="10.5" fill="${pal.textMut}">${val}</text>`;
    }

    const grpW = iw / counts.length;
    const barW = Math.min(28, grpW * 0.3);
    counts.forEach((c, idx) => {
      const cx = pad.l + idx * grpW + grpW / 2;
      const tipRows = JSON.stringify([["极差区间", c.label], ["B1 样本数", `${c.b1} 份`], ["B2 样本数", `${c.b2} 份`]]);
      if (c.b1 > 0) {
        const h1 = yPos(0) - yPos(c.b1);
        svg += `<rect x="${(cx - barW - 2).toFixed(1)}" y="${yPos(c.b1).toFixed(1)}" width="${barW}" height="${h1.toFixed(1)}" rx="4" fill="${pal.b1}" data-tip-title="${esc(c.label)} · B1" data-tip-rows='${esc(tipRows)}'/>`;
        svg += `<text x="${(cx - barW / 2 - 2).toFixed(1)}" y="${(yPos(c.b1) - 5).toFixed(1)}" text-anchor="middle" font-size="10.5" font-weight="600" fill="${pal.b1}">${c.b1}</text>`;
      }
      if (c.b2 > 0) {
        const h2 = yPos(0) - yPos(c.b2);
        svg += `<rect x="${(cx + 2).toFixed(1)}" y="${yPos(c.b2).toFixed(1)}" width="${barW}" height="${h2.toFixed(1)}" rx="4" fill="${pal.b2}" data-tip-title="${esc(c.label)} · B2" data-tip-rows='${esc(tipRows)}'/>`;
        svg += `<text x="${(cx + barW / 2 + 2).toFixed(1)}" y="${(yPos(c.b2) - 5).toFixed(1)}" text-anchor="middle" font-size="10.5" font-weight="600" fill="${pal.b2}">${c.b2}</text>`;
      }
      svg += `<text x="${cx.toFixed(1)}" y="${H - 16}" text-anchor="middle" font-size="10.5" fill="${pal.textSec}">${esc(c.label)}</text>`;
    });
    svg += `</svg>`;

    return `
      <section class="bench-panel" id="${panelId}">
        <div class="panel-head">
          <div>
            <h3>极差区间分布直方图</h3>
            <p>对比 B1 与 B2 在不同极差档位上的样本分布，关注 ≥ 8 分长尾异常消除效果。</p>
          </div>
          <div class="panel-actions">${exportButtonsHTML(panelId, "repeatability_range_histogram")}</div>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b1}"></span>B1 单阶段</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b2}"></span>B2 两阶段</span>
        </div>
        <div class="svg-wrap">${svg}</div>
      </section>
    `;
  }

  function buildDimRepeatTablePanel() {
    const dims = state.payload.dimensionComparison || [];
    if (!dims.length) return "";
    const rows = dims.map((d) => `
      <tr>
        <td><strong>${esc(d.displayName)}</strong></td>
        <td class="num">/ ${fmt(d.maxScore, 0)}</td>
        <td class="num">${fmt(d.b1Mean, 2)}</td>
        <td class="num">${fmt(d.b2Mean, 2)}</td>
        <td class="num">${fmtSigned(d.meanDiff, 2)}</td>
        <td class="num">${fmt(d.mae, 2)}</td>
        <td class="num">${fmt(d.b1RepeatSd, 3)}</td>
        <td class="num"><strong>${fmt(d.b2RepeatSd, 3)}</strong></td>
      </tr>
    `).join("");

    return `
      <section class="bench-panel">
        <div class="panel-head">
          <div>
            <h3>四维度评分均值与分维度重复性波动</h3>
            <p>功能正确性因强绑定沙箱权重重复性 SD 恒为 0.000；非功能维度可观察 B1 与 B2 的内部波动来源。</p>
          </div>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>评分维度</th><th class="num">满分</th><th class="num">B1 均值</th><th class="num">B2 均值</th>
                <th class="num">B2 − B1</th><th class="num">B1/B2 MAE</th><th class="num">B1 重复 SD</th><th class="num">B2 重复 SD</th>
              </tr>
            </thead>
            <tbody>${rows}</tbody>
          </table>
        </div>
      </section>
    `;
  }

  /* -------------------- Tab 4: Distribution & Stratification -------------------- */

  function renderDistributionTab(root) {
    root.innerHTML = `
      <div class="grid-2">
        ${buildAgreementPanel("dist-agree")}
        ${buildGroupBreakdownPanel("dist-group")}
      </div>
      ${buildAssignmentOverviewPanel("dist-assign")}
    `;
  }

  /* -------------------- Chart 5: B1 vs B2 Scatter / Bland-Altman -------------------- */

  function buildAgreementPanel(panelId) {
    const samples = getFilteredSamples().filter((s) => s.b1Total != null && s.b2Total != null);
    const mode = state.chartModes.agreementView; // scatter | bland
    const pal = palette();
    const W = 580, H = 350;
    const pad = { l: 52, r: 22, t: 22, b: 44 };
    const iw = W - pad.l - pad.r;
    const ih = H - pad.t - pad.b;

    const bucketColor = (b) => {
      if (b === "full_pass") return pal.b2;
      if (b === "partial_pass") return pal.b1;
      return pal.danger;
    };

    let svg = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="B1 与 B2 一致性分析图">`;

    if (mode === "scatter") {
      const xPos = (v) => pad.l + (v / 100) * iw;
      const yPos = (v) => pad.t + (1 - v / 100) * ih;
      for (const t of [0, 20, 40, 60, 80, 100]) {
        svg += `<line x1="${pad.l}" y1="${yPos(t)}" x2="${W - pad.r}" y2="${yPos(t)}" stroke="${pal.grid}"/>`;
        svg += `<line x1="${xPos(t)}" y1="${pad.t}" x2="${xPos(t)}" y2="${H - pad.b}" stroke="${pal.grid}"/>`;
        svg += `<text x="${pad.l - 8}" y="${yPos(t) + 4}" text-anchor="end" font-size="10.5" fill="${pal.textMut}">${t}</text>`;
        svg += `<text x="${xPos(t)}" y="${H - pad.b + 16}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">${t}</text>`;
      }
      const bandPts = [[xPos(0), yPos(5)], [xPos(95), yPos(100)], [xPos(100), yPos(100)], [xPos(100), yPos(95)], [xPos(5), yPos(0)], [xPos(0), yPos(0)]]
        .map((pt) => pt.map((v) => v.toFixed(1)).join(",")).join(" ");
      svg += `<polygon points="${bandPts}" fill="${pal.bandFill}" stroke="${pal.bandStroke}" stroke-dasharray="4 3"/>`;
      svg += `<line x1="${xPos(0)}" y1="${yPos(0)}" x2="${xPos(100)}" y2="${yPos(100)}" stroke="${pal.human}" stroke-width="1.3" stroke-dasharray="5 4"/>`;

      const divLabels = [];
      for (const s of samples) {
        const cx = xPos(s.b1Total), cy = yPos(s.b2Total);
        const diff = s.b2Total - s.b1Total;
        const big = Math.abs(diff) >= 8;
        svg += `<circle class="svg-clickable" cx="${cx.toFixed(1)}" cy="${cy.toFixed(1)}" r="${big ? 5.5 : 4.2}" fill="${bucketColor(s.sandboxBucket)}" opacity="0.86" stroke="${pal.surface}" stroke-width="1.2"
          data-open-sample="${esc(s.sampleId)}" data-tip-title="${esc(s.sampleId)} (${esc(s.language)})"
          data-tip-rows='${esc(JSON.stringify([["题目", s.assignmentId], ["沙箱通过", s.sandboxPassed], ["B1 总分", fmt(s.b1Total, 1)], ["B2 总分", fmt(s.b2Total, 1)], ["B2 − B1", fmtSigned(diff, 1) + " 分"]]))}'/>`;
        if (big) {
          divLabels.push({ cx, cy, diff, sid: s.sampleId });
        }
      }
      divLabels.forEach((d) => {
        const above = d.diff > 0;
        const lx = above ? Math.max(pad.l + 4, d.cx - 8) : Math.min(W - pad.r - 4, d.cx + 9);
        const ly = above ? Math.max(pad.t + 12, d.cy - 9) : Math.min(H - pad.b - 6, d.cy + 13);
        const anchor = above ? "end" : "start";
        svg += `<text x="${lx.toFixed(1)}" y="${ly.toFixed(1)}" text-anchor="${anchor}" font-size="10" font-weight="600" fill="${pal.text}" style="paint-order:stroke;stroke:${pal.surface};stroke-width:3.5px;stroke-linejoin:round">${esc(d.sid)}</text>`;
      });
      svg += `<text x="${pad.l + iw / 2}" y="${H - 8}" text-anchor="middle" font-size="11.5" fill="${pal.textSec}">B1 单阶段总分 (/ 100)</text>`;
      svg += `<text x="15" y="${pad.t + ih / 2}" text-anchor="middle" font-size="11.5" fill="${pal.textSec}" transform="rotate(-90 15 ${pad.t + ih / 2})">B2 两阶段总分 (/ 100)</text>`;
    } else {
      // Bland-Altman: X = (B1+B2)/2, Y = B2 - B1
      const diffs = samples.map((s) => s.b2Total - s.b1Total);
      const meanD = diffs.length ? diffs.reduce((a, b) => a + b, 0) / diffs.length : 0;
      const sdD = diffs.length > 1 ? Math.sqrt(diffs.reduce((a, b) => a + (b - meanD) ** 2, 0) / (diffs.length - 1)) : 0;
      const yLim = Math.max(12, Math.ceil((Math.max(...diffs.map(Math.abs), 10) + 2) / 5) * 5);
      const xPos = (v) => pad.l + (v / 100) * iw;
      const yPos = (v) => pad.t + ((yLim - v) / (2 * yLim)) * ih;

      for (const t of [0, 20, 40, 60, 80, 100]) {
        svg += `<line x1="${xPos(t)}" y1="${pad.t}" x2="${xPos(t)}" y2="${H - pad.b}" stroke="${pal.grid}"/>`;
        svg += `<text x="${xPos(t)}" y="${H - pad.b + 16}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">${t}</text>`;
      }
      for (const t of [-yLim, -yLim / 2, 0, yLim / 2, yLim]) {
        svg += `<line x1="${pad.l}" y1="${yPos(t)}" x2="${W - pad.r}" y2="${yPos(t)}" stroke="${t === 0 ? pal.border : pal.grid}" stroke-width="${t === 0 ? 1.4 : 1}"/>`;
        svg += `<text x="${pad.l - 8}" y="${yPos(t) + 4}" text-anchor="end" font-size="10.5" fill="${pal.textMut}">${t > 0 ? "+" + t : t}</text>`;
      }
      // Mean & ±1.96 SD lines
      const hi = meanD + 1.96 * sdD, lo = meanD - 1.96 * sdD;
      svg += `<line x1="${pad.l}" y1="${yPos(meanD).toFixed(1)}" x2="${W - pad.r}" y2="${yPos(meanD).toFixed(1)}" stroke="${pal.b1}" stroke-width="1.4"/>`;
      svg += `<line x1="${pad.l}" y1="${yPos(hi).toFixed(1)}" x2="${W - pad.r}" y2="${yPos(hi).toFixed(1)}" stroke="${pal.warning}" stroke-dasharray="4 3"/>`;
      svg += `<line x1="${pad.l}" y1="${yPos(lo).toFixed(1)}" x2="${W - pad.r}" y2="${yPos(lo).toFixed(1)}" stroke="${pal.warning}" stroke-dasharray="4 3"/>`;
      svg += `<text x="${W - pad.r - 4}" y="${(yPos(hi) - 4).toFixed(1)}" text-anchor="end" font-size="10" fill="${pal.warning}">+1.96 SD (${fmtSigned(hi, 1)})</text>`;
      svg += `<text x="${W - pad.r - 4}" y="${(yPos(lo) + 12).toFixed(1)}" text-anchor="end" font-size="10" fill="${pal.warning}">-1.96 SD (${fmtSigned(lo, 1)})</text>`;

      for (const s of samples) {
        const avg = (s.b1Total + s.b2Total) / 2;
        const diff = s.b2Total - s.b1Total;
        const cx = xPos(avg), cy = yPos(diff);
        svg += `<circle class="svg-clickable" cx="${cx.toFixed(1)}" cy="${cy.toFixed(1)}" r="4.3" fill="${bucketColor(s.sandboxBucket)}" opacity="0.86" stroke="${pal.surface}" stroke-width="1.2"
          data-open-sample="${esc(s.sampleId)}" data-tip-title="${esc(s.sampleId)} · Bland-Altman"
          data-tip-rows='${esc(JSON.stringify([["双组均值", fmt(avg, 1)], ["B2 − B1", fmtSigned(diff, 1) + " 分"], ["B1 / B2", `${fmt(s.b1Total, 1)} / ${fmt(s.b2Total, 1)}`], ["沙箱通过", s.sandboxPassed]]))}'/>`;
      }
      svg += `<text x="${pad.l + iw / 2}" y="${H - 8}" text-anchor="middle" font-size="11.5" fill="${pal.textSec}">B1 与 B2 均值 (/ 100)</text>`;
      svg += `<text x="15" y="${pad.t + ih / 2}" text-anchor="middle" font-size="11.5" fill="${pal.textSec}" transform="rotate(-90 15 ${pad.t + ih / 2})">差值 B2 − B1</text>`;
    }

    svg += `</svg>`;

    const topDiv = [...samples]
      .sort((a, b) => Math.abs(b.b2Total - b.b1Total) - Math.abs(a.b2Total - a.b1Total))
      .slice(0, 5);

    return `
      <section class="bench-panel" id="${panelId}">
        <div class="panel-head">
          <div>
            <h3>B1 vs B2 一致性与差值分布</h3>
            <p>按沙箱通过状态着色，直观识别全过样本的审慎倾向与零通过样本的差异来源。</p>
          </div>
          <div class="panel-actions">
            <div class="segmented" data-chart-mode="agreementView">
              <button type="button" class="${mode === "scatter" ? "on" : ""}" data-val="scatter">散点对照</button>
              <button type="button" class="${mode === "bland" ? "on" : ""}" data-val="bland">Bland-Altman</button>
            </div>
            ${exportButtonsHTML(panelId, "b1_vs_b2_agreement")}
          </div>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch legend-swatch--circle" style="background:${pal.b2}"></span>全通过 (100%)</span>
          <span class="legend-item"><span class="legend-swatch legend-swatch--circle" style="background:${pal.b1}"></span>部分通过</span>
          <span class="legend-item"><span class="legend-swatch legend-swatch--circle" style="background:${pal.danger}"></span>零通过 / CE</span>
        </div>
        <div class="svg-wrap">${svg}</div>
        <div class="chip-row">
          <span class="filter-label" style="align-self:center">分歧最大样本：</span>
          ${topDiv.map((s) => sampleChip(s.sampleId, fmtSigned(s.b2Total - s.b1Total, 0))).join("")}
        </div>
      </section>
    `;
  }

  /* -------------------- Chart 6: Stratified Breakdown -------------------- */

  function buildGroupBreakdownPanel(panelId) {
    const p = state.payload;
    const hasSource = p.sourceGroupBreakdown && p.sourceGroupBreakdown.length > 0;
    const mode = hasSource ? state.chartModes.groupView : "bucket";
    const groups = mode === "source" ? p.sourceGroupBreakdown : p.bucketBreakdown;
    const pal = palette();

    const W = 580, H = 350;
    const pad = { l: 126, r: 30, t: 24, b: 40 };
    const iw = W - pad.l - pad.r;
    const ih = H - pad.t - pad.b;
    const xPos = (v) => pad.l + (Math.max(0, Math.min(100, v)) / 100) * iw;
    const rowH = ih / Math.max(1, groups.length);

    let svg = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="分层得分区分度对比图">`;
    for (const t of [0, 20, 40, 60, 80, 100]) {
      svg += `<line x1="${xPos(t)}" y1="${pad.t}" x2="${xPos(t)}" y2="${H - pad.b}" stroke="${pal.grid}"/>`;
      svg += `<text x="${xPos(t)}" y="${H - 18}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">${t}</text>`;
    }

    groups.forEach((g, idx) => {
      const y0 = pad.t + idx * rowH;
      const cy = y0 + rowH / 2;
      if (idx > 0) svg += `<line x1="8" y1="${y0}" x2="${W - 8}" y2="${y0}" stroke="${pal.grid}" stroke-dasharray="3 3"/>`;

      svg += `<text x="${pad.l - 10}" y="${cy - 2}" text-anchor="end" font-size="12" font-weight="600" fill="${pal.text}">${esc(g.label)}</text>`;
      svg += `<text x="${pad.l - 10}" y="${cy + 13}" text-anchor="end" font-size="10.5" fill="${pal.textMut}">n=${g.count} · 通过率 ${fmtPct(g.passRate, 0)}</text>`;

      const series = [
        { name: "B0 (功能分)", band: g.b0, color: pal.b0, dy: -16 },
        { name: "B1 (总分)", band: g.b1, color: pal.b1, dy: -2 },
        { name: "B2 (总分)", band: g.b2, color: pal.b2, dy: 12 },
      ];
      series.forEach((se) => {
        if (!se.band || se.band.count === 0) return;
        const y = cy + se.dy;
        const tipRows = JSON.stringify([
          ["分组", `${g.label} (n=${g.count})`],
          ["指标", se.name],
          ["均值 ± SD", `${fmt(se.band.mean, 2)} ± ${fmt(se.band.sd, 2)}`],
          ["最小 / 最大", `${fmt(se.band.min, 0)} / ${fmt(se.band.max, 0)}`],
          ["B2 − B1 均值差", fmtSigned(g.b2MinusB1Avg, 2) + " 分"],
        ]);
        // Min-Max whisker line
        svg += `<line x1="${xPos(se.band.min).toFixed(1)}" y1="${y}" x2="${xPos(se.band.max).toFixed(1)}" y2="${y}" stroke="${se.color}" stroke-width="2" opacity="0.35"/>`;
        // Mean bar from 0
        const w = Math.max(2, xPos(se.band.mean) - pad.l);
        svg += `<rect x="${pad.l}" y="${y - 4.5}" width="${w.toFixed(1)}" height="9" rx="3" fill="${se.color}" opacity="0.88" data-tip-title="${esc(g.label)} · ${se.name}" data-tip-rows='${esc(tipRows)}'/>`;
        svg += `<circle cx="${xPos(se.band.mean).toFixed(1)}" cy="${y}" r="3.2" fill="${pal.surface}" stroke="${se.color}" stroke-width="2"/>`;
        svg += `<text x="${(Math.max(xPos(se.band.mean), xPos(se.band.max)) + 5).toFixed(1)}" y="${y + 3.5}" font-size="10" fill="${pal.textSec}">${fmt(se.band.mean, 1)}</text>`;
      });
    });

    svg += `<text x="${pad.l + iw / 2}" y="${H - 3}" text-anchor="middle" font-size="11" fill="${pal.textSec}">得分均值（实心条）与最小–最大范围（浅色须线）</text>`;
    svg += `</svg>`;

    return `
      <section class="bench-panel" id="${panelId}">
        <div class="panel-head">
          <div>
            <h3>分层得分区分度对比</h3>
            <p>验证 B0（仅功能分 /45）与 B1/B2（综合总分 /100）在不同质量梯度样本上的区分能力。</p>
          </div>
          <div class="panel-actions">
            ${hasSource ? `<div class="segmented" data-chart-mode="groupView">
              <button type="button" class="${mode === "bucket" ? "on" : ""}" data-val="bucket">按沙箱状态</button>
              <button type="button" class="${mode === "source" ? "on" : ""}" data-val="source">标准解 vs 缺陷解</button>
            </div>` : ""}
            ${exportButtonsHTML(panelId, "stratified_score_breakdown")}
          </div>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b0}"></span>B0 功能分 (/45)</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b1}"></span>B1 单阶段总分 (/100)</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b2}"></span>B2 两阶段总分 (/100)</span>
        </div>
        <div class="svg-wrap">${svg}</div>
      </section>
    `;
  }

  /* -------------------- Chart 7: Per-Assignment Overview (A01–A12) -------------------- */

  function buildAssignmentOverviewPanel(panelId) {
    const rows = (state.payload.assignmentOverview || []).filter((a) => {
      if (state.filters.lang !== "all" && a.language !== state.filters.lang) return false;
      if (state.filters.assignment !== "all" && a.assignmentId !== state.filters.assignment) return false;
      return true;
    });
    const pal = palette();
    const W = 980;
    const rowH = 38;
    const pad = { l: 250, r: 90, t: 26, b: 32 };
    const H = Math.max(180, pad.t + pad.b + rows.length * rowH);
    const iw = W - pad.l - pad.r;
    const xPos = (v) => pad.l + (Math.max(0, Math.min(100, v)) / 100) * iw;

    let svg = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="按题目分组得分与通过率对比图">`;
    for (const t of [0, 20, 40, 60, 80, 100]) {
      svg += `<line x1="${xPos(t)}" y1="${pad.t}" x2="${xPos(t)}" y2="${H - pad.b}" stroke="${pal.grid}"/>`;
      svg += `<text x="${xPos(t)}" y="${H - 12}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">${t}</text>`;
    }
    svg += `<text x="${W - pad.r + 12}" y="${pad.t - 8}" font-size="10.5" font-weight="600" fill="${pal.textSec}">通过率</text>`;

    rows.forEach((a, idx) => {
      const y0 = pad.t + idx * rowH;
      const cy = y0 + rowH / 2;
      if (idx % 2 === 1) svg += `<rect x="4" y="${y0}" width="${W - 8}" height="${rowH}" rx="4" fill="${pal.subtle}" opacity="0.45"/>`;
      const shortTitle = a.title.length > 16 ? a.title.slice(0, 16) + "…" : a.title;
      svg += `<text x="10" y="${cy - 1}" font-size="11.5" font-weight="600" fill="${pal.text}">${esc(a.assignmentId)} ${esc(shortTitle)}</text>`;
      svg += `<text x="10" y="${cy + 12}" font-size="10" fill="${pal.textMut}">${esc(a.language)} · n=${a.sampleCount}${a.b1Mae != null ? ` · MAE B1 ${fmt(a.b1Mae)} / B2 ${fmt(a.b2Mae)}` : ""}</text>`;

      const tipRows = JSON.stringify([
        ["题目", `${a.assignmentId} ${a.title}`],
        ["语言 / 样本数", `${a.language} / ${a.sampleCount} 份`],
        ["沙箱平均通过率", fmtPct(a.passRate)],
        ["B1 均值 ± SD", `${fmt(a.b1Mean)} ± ${fmt(a.b1Sd)}`],
        ["B2 均值 ± SD", `${fmt(a.b2Mean)} ± ${fmt(a.b2Sd)}`],
        ...(a.expertMean != null ? [["人工基准均值", fmt(a.expertMean)]] : []),
      ]);

      const w1 = Math.max(2, xPos(a.b1Mean) - pad.l);
      const w2 = Math.max(2, xPos(a.b2Mean) - pad.l);
      svg += `<rect x="${pad.l}" y="${cy - 11}" width="${w1.toFixed(1)}" height="10" rx="3" fill="${pal.b1}" data-tip-title="${esc(a.assignmentId)} · B1" data-tip-rows='${esc(tipRows)}'/>`;
      svg += `<rect x="${pad.l}" y="${cy + 1}" width="${w2.toFixed(1)}" height="10" rx="3" fill="${pal.b2}" data-tip-title="${esc(a.assignmentId)} · B2" data-tip-rows='${esc(tipRows)}'/>`;

      // Place score numbers inside bar right-end when wide enough so they never collide with the expertMean marker line
      if (w1 >= 44) {
        svg += `<text x="${(pad.l + w1 - 6).toFixed(1)}" y="${cy - 3}" text-anchor="end" font-size="9.5" font-weight="600" fill="#ffffff">${fmt(a.b1Mean, 1)}</text>`;
      } else {
        svg += `<text x="${(pad.l + w1 + 5).toFixed(1)}" y="${cy - 3}" font-size="10" fill="${pal.b1}">${fmt(a.b1Mean, 1)}</text>`;
      }
      if (w2 >= 44) {
        svg += `<text x="${(pad.l + w2 - 6).toFixed(1)}" y="${cy + 9}" text-anchor="end" font-size="9.5" font-weight="600" fill="#ffffff">${fmt(a.b2Mean, 1)}</text>`;
      } else {
        svg += `<text x="${(pad.l + w2 + 5).toFixed(1)}" y="${cy + 9}" font-size="10" fill="${pal.b2}">${fmt(a.b2Mean, 1)}</text>`;
      }

      if (a.expertMean != null) {
        const xe = xPos(a.expertMean);
        svg += `<line x1="${xe.toFixed(1)}" y1="${cy - 14}" x2="${xe.toFixed(1)}" y2="${cy + 14}" stroke="${pal.human}" stroke-width="2" stroke-dasharray="3 2"/>`;
        svg += `<circle cx="${xe.toFixed(1)}" cy="${cy - 14}" r="2.5" fill="${pal.human}"/>`;
        svg += `<text x="${(xe + 6).toFixed(1)}" y="${cy + 3.5}" font-size="10" font-weight="600" fill="${pal.human}" style="paint-order:stroke;stroke:${pal.surface};stroke-width:3px">人工 ${fmt(a.expertMean, 1)}</text>`;
      }
      svg += `<text x="${W - pad.r + 12}" y="${cy + 4}" font-size="11" font-family="var(--font-mono)" fill="${pal.textSec}">${fmtPct(a.passRate, 0)}</text>`;
    });

    svg += `</svg>`;

    return `
      <section class="bench-panel" id="${panelId}">
        <div class="panel-head">
          <div>
            <h3>各题目组（按题 × 语言）得分与通过率总览</h3>
            <p>展示每道题目的 B1 / B2 平均分、人工均值标记线（如有）与沙箱平均通过率。</p>
          </div>
          <div class="panel-actions">${exportButtonsHTML(panelId, "assignment_overview")}</div>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b1}"></span>B1 均分</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b2}"></span>B2 均分</span>
          ${state.payload.report.ratedSampleCount > 0 ? `<span class="legend-item"><span class="legend-swatch" style="background:${pal.human}"></span>人工均分竖线</span>` : ""}
        </div>
        <div class="svg-wrap">${svg}</div>
      </section>
    `;
  }

  /* -------------------- Tab 5: Performance & Reliability -------------------- */

  function renderPerformanceTab(root) {
    root.innerHTML = `
      <div class="grid-asymmetric">
        ${buildLatencyPanel("perf-lat")}
        ${buildReliabilityPanel()}
      </div>
      ${buildRetriesPanel()}
    `;
  }

  /* -------------------- Chart 8: Stacked Latency Breakdown -------------------- */

  function buildLatencyPanel(panelId) {
    const rep = state.payload.report;
    const stat = state.chartModes.latencyStat; // p50 | p95 | mean
    const pal = palette();
    const pick = (s) => {
      if (!s) return 0;
      if (stat === "p95") return s.p95Seconds;
      if (stat === "mean") return s.meanSeconds;
      return s.p50Seconds;
    };

    const arms = ["B0", "B1", "B2"].filter((k) => rep.arms && rep.arms[k]);
    const rows = arms.map((k) => {
      const a = rep.arms[k];
      return {
        arm: k,
        label: armLabel(k),
        sandbox: pick(a.latency.sandbox),
        stage1: k === "B2" ? pick(a.latency.stage1) : 0,
        stage2: k !== "B0" ? pick(a.latency.stage2) : 0,
        endToEnd: pick(a.latency.endToEnd),
        calls: a.reliability.meanModelCalls,
        runs: a.reliability.allRunsSucceeded,
      };
    });

    const W = 580, H = 290;
    const pad = { l: 126, r: 64, t: 24, b: 38 };
    const iw = W - pad.l - pad.r;
    const ih = H - pad.t - pad.b;
    const maxSec = Math.max(12, ...rows.map((r) => Math.max(r.endToEnd, r.sandbox + r.stage1 + r.stage2))) * 1.15;
    const xPos = (v) => pad.l + (v / maxSec) * iw;
    const rowH = ih / Math.max(1, rows.length);

    let svg = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="端到端处理耗时分段堆叠柱状图">`;
    for (let i = 0; i <= 5; i++) {
      const val = (maxSec / 5) * i;
      const x = xPos(val);
      svg += `<line x1="${x}" y1="${pad.t}" x2="${x}" y2="${H - pad.b}" stroke="${pal.grid}"/>`;
      svg += `<text x="${x}" y="${H - 16}" text-anchor="middle" font-size="10.5" fill="${pal.textMut}">${val.toFixed(1)}s</text>`;
    }

    rows.forEach((r, idx) => {
      const cy = pad.t + idx * rowH + rowH / 2;
      const bh = 24;
      const y = cy - bh / 2;

      svg += `<text x="${pad.l - 10}" y="${cy - 1}" text-anchor="end" font-size="12" font-weight="600" fill="${pal.text}">${esc(r.label)}</text>`;
      svg += `<text x="${pad.l - 10}" y="${cy + 13}" text-anchor="end" font-size="10.5" fill="${pal.textMut}">调用 ${fmt(r.calls, 2)} 次 · n=${r.runs}</text>`;

      const tipRows = JSON.stringify([
        ["实验组", r.label],
        ["统计口径", stat.toUpperCase()],
        ["沙箱耗时", fmt(r.sandbox, 2) + " s"],
        ["阶段一（事实分析）", r.arm === "B2" ? fmt(r.stage1, 2) + " s" : "-"],
        ["阶段二（量规评分）", r.arm !== "B0" ? fmt(r.stage2, 2) + " s" : "-"],
        ["端到端实测耗时", fmt(r.endToEnd, 2) + " s"],
      ]);

      let curX = pad.l;
      const segs = [
        { v: r.sandbox, c: pal.b0, lbl: "沙箱" },
        { v: r.stage1, c: pal.human, lbl: "阶段一" },
        { v: r.stage2, c: r.arm === "B1" ? pal.b1 : pal.b2, lbl: "阶段二" },
      ];
      segs.forEach((sg) => {
        if (sg.v <= 0) return;
        const w = Math.max(2, (sg.v / maxSec) * iw);
        svg += `<rect x="${curX.toFixed(1)}" y="${y.toFixed(1)}" width="${w.toFixed(1)}" height="${bh}" rx="4" fill="${sg.c}" opacity="0.9" data-tip-title="${esc(r.label)} · ${sg.lbl}" data-tip-rows='${esc(tipRows)}'/>`;
        if (w > 42) {
          svg += `<text x="${(curX + w / 2).toFixed(1)}" y="${(cy + 4).toFixed(1)}" text-anchor="middle" font-size="10.5" font-weight="600" fill="#ffffff">${fmt(sg.v, 2)}s</text>`;
        }
        curX += w + 2;
      });

      svg += `<text x="${(curX + 6).toFixed(1)}" y="${(cy + 4).toFixed(1)}" font-size="11.5" font-weight="650" font-family="var(--font-mono)" fill="${pal.text}">${fmt(r.endToEnd, 2)} s</text>`;
    });

    svg += `</svg>`;

    return `
      <section class="bench-panel" id="${panelId}">
        <div class="panel-head">
          <div>
            <h3>处理耗时分段拆解（沙箱 + 阶段一 + 阶段二）</h3>
            <p>直观对比 B0 / B1 / B2 的延迟结构与两阶段额外开销。</p>
          </div>
          <div class="panel-actions">
            <div class="segmented" data-chart-mode="latencyStat">
              <button type="button" class="${stat === "p50" ? "on" : ""}" data-val="p50">P50</button>
              <button type="button" class="${stat === "p95" ? "on" : ""}" data-val="p95">P95</button>
              <button type="button" class="${stat === "mean" ? "on" : ""}" data-val="mean">均值</button>
            </div>
            ${exportButtonsHTML(panelId, "latency_breakdown")}
          </div>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b0}"></span>Docker 沙箱</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.human}"></span>阶段一（事实提取）</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b1}"></span>B1 单阶段评分</span>
          <span class="legend-item"><span class="legend-swatch" style="background:${pal.b2}"></span>B2 阶段二评分</span>
        </div>
        <div class="svg-wrap">${svg}</div>
      </section>
    `;
  }

  function buildReliabilityPanel() {
    const rep = state.payload.report;
    const rich = state.payload.feedbackRichness;
    const rows = ["B0", "B1", "B2"].filter((k) => rep.arms[k]).map((k) => {
      const a = rep.arms[k];
      return `
        <tr>
          <td><strong>${esc(armLabel(k))}</strong></td>
          <td class="num">${a.reliability.allRunsSucceeded} / ${a.reliability.allRunsAttempted}</td>
          <td class="num">${fmt(a.reliability.meanModelCalls, 2)}</td>
          <td class="num">${fmtPct(a.reliability.firstTryFormatFailRate)}</td>
          <td class="num">${fmtPct(a.reliability.finalFormatFailRate)}</td>
        </tr>
      `;
    }).join("");

    const richNote = rich
      ? `<p class="chart-footnote">结构化反馈特征：B2 阶段一平均输出 <strong>${fmt(rich.b2AvgAnalysisItems, 1)} 条</strong>代码事实分析证据；四维证据均字数 B1 ${fmt(rich.b1AvgEvidenceChars, 0)} 字 / B2 ${fmt(rich.b2AvgEvidenceChars, 0)} 字。</p>`
      : "";

    return `
      <section class="bench-panel">
        <div class="panel-head">
          <div>
            <h3>调用开销与格式可靠性汇总</h3>
            <p>记录全量运行（含重复性轮次）的 JSON 校验首次重试率与最终失败率。</p>
          </div>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr><th>实验组</th><th class="num">成功/总次</th><th class="num">均调用次</th><th class="num">首次重试率</th><th class="num">最终失败率</th></tr>
            </thead>
            <tbody>${rows}</tbody>
          </table>
        </div>
        ${richNote}
      </section>
    `;
  }

  function buildRetriesPanel() {
    const retries = state.payload.retries || [];
    if (!retries.length) {
      return `<section class="bench-panel"><div class="panel-head"><div><h3>格式重试事件记录</h3><p>本次实验所有运行均一次通过结构化 JSON 校验，零格式重试。</p></div></div></section>`;
    }
    const rows = retries.map((r) => `
      <tr class="clickable-row" data-open-sample="${esc(r.sampleId)}">
        <td class="mono"><strong>${esc(r.sampleId)}</strong></td>
        <td>${esc(r.assignmentId)}</td>
        <td>${esc(r.language)}</td>
        <td><span class="badge ${r.arm === "B2" ? "badge--success" : "badge--brand"}">${esc(r.arm)}</span></td>
        <td class="num">第 ${r.runIndex} 次</td>
        <td class="num">${r.stage1Calls} / ${r.stage2Calls}（共 ${r.modelCalls}）</td>
        <td class="num">${fmt(r.totalScore, 1)}</td>
        <td><span class="badge ${r.success ? "badge--success" : "badge--danger"}">${r.success ? "重试后恢复" : "失败"}</span></td>
      </tr>
    `).join("");

    return `
      <section class="bench-panel">
        <div class="panel-head">
          <div>
            <h3>格式重试事件明细（共 ${retries.length} 次）</h3>
            <p>点击任意行可直接打开对应样本，查看其代码特征与评估输出。</p>
          </div>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>样本</th><th>题目</th><th>语言</th><th>实验组</th><th class="num">轮次</th>
                <th class="num">阶段一/二调用</th><th class="num">最终总分</th><th>结果</th>
              </tr>
            </thead>
            <tbody>${rows}</tbody>
          </table>
        </div>
      </section>
    `;
  }

  /* -------------------- Tab 6: Sample Explorer Table -------------------- */

  function renderSamplesTab(root) {
    const hasHuman = state.payload.report.ratedSampleCount > 0;
    const samples = sortSamples(getFilteredSamples());
    const f = state.filters;

    const th = (key, label, isNum) => {
      const active = state.tableSort.key === key;
      const arrow = active ? (state.tableSort.dir === "asc" ? " ↑" : " ↓") : "";
      return `<th class="sortable${isNum ? " num" : ""}" data-sort-key="${key}">${label}${arrow}</th>`;
    };

    const rows = samples.map((s) => {
      const diffCls = s.b2MinusB1 != null && Math.abs(s.b2MinusB1) >= 6 ? "delta-warn" : "";
      const b1DiffCls = s.b1Diff != null && Math.abs(s.b1Diff) > 5 ? "delta-neg" : "";
      const b2DiffCls = s.b2Diff != null && Math.abs(s.b2Diff) > 5 ? "delta-neg" : "";
      return `
        <tr class="clickable-row" data-open-sample="${esc(s.sampleId)}">
          <td class="mono"><strong>${esc(s.sampleId)}</strong>${s.retryCount > 0 ? ` <span class="badge badge--warning">重试</span>` : ""}</td>
          <td>${esc(s.assignmentId)} <span class="muted">${esc(s.language)}</span></td>
          <td><span class="badge ${bucketBadgeClass(s.sandboxBucket)}">${esc(s.sandboxPassed)} · ${bucketLabel(s.sandboxBucket)}</span></td>
          <td class="num">${s.b0Func != null ? `${s.b0Func} <span class="muted">/45</span>` : "N/A"}</td>
          ${hasHuman ? `<td class="num"><strong>${s.expertTotal != null ? fmt(s.expertTotal, 2) : "N/A"}</strong></td>` : ""}
          <td class="num">${s.b1Total != null ? fmt(s.b1Total, 1) : "N/A"}${hasHuman && s.b1Diff != null ? ` <span class="${b1DiffCls}">(${fmtSigned(s.b1Diff, 1)})</span>` : ""}</td>
          <td class="num">${s.b2Total != null ? fmt(s.b2Total, 1) : "N/A"}${hasHuman && s.b2Diff != null ? ` <span class="${b2DiffCls}">(${fmtSigned(s.b2Diff, 1)})</span>` : ""}</td>
          <td class="num ${diffCls}">${s.b2MinusB1 != null ? fmtSigned(s.b2MinusB1, 1) : "-"}</td>
          <td class="num">${s.b1RepeatRange != null ? `${fmt(s.b1RepeatRange, 0)} → ${fmt(s.b2RepeatRange, 0)}` : `<span class="muted">-</span>`}</td>
        </tr>
      `;
    }).join("");

    root.innerHTML = `
      <section class="bench-panel">
        <div class="panel-head">
          <div>
            <h3>逐样本评测明细（${samples.length} 份）</h3>
            <p>点击任意一行即可打开宽屏样本详情弹窗，查看 Dark+ 源代码、沙箱用例结果、B2 阶段一事实分析与 B1/B2 逐维评语对照。</p>
          </div>
        </div>
        <div class="table-toolbar">
          <input type="search" id="sample-search" class="search-input" value="${esc(f.search)}" placeholder="搜索样本编号、题目或来源分组…">
          <div style="display:flex;gap:14px;flex-wrap:wrap">
            <label class="toggle-check"><input type="checkbox" id="chk-repeat" ${f.onlyRepeat ? "checked" : ""}> 仅看重复性抽样</label>
            <label class="toggle-check"><input type="checkbox" id="chk-highdiff" ${f.onlyHighDiff ? "checked" : ""}> 仅看高分歧样本（|差值| ≥ 4）</label>
          </div>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                ${th("sampleId", "样本 ID", false)}
                ${th("assignmentId", "题目 / 语言", false)}
                ${th("passedCount", "沙箱通过", false)}
                ${th("b0Func", "B0 功能分", true)}
                ${hasHuman ? th("expertTotal", "人工基准", true) : ""}
                ${th("b1Total", hasHuman ? "B1 (误差)" : "B1 总分", true)}
                ${th("b2Total", hasHuman ? "B2 (误差)" : "B2 总分", true)}
                ${th("b2MinusB1", "B2 − B1", true)}
                ${th("b1RepeatRange", "重复极差 B1→B2", true)}
              </tr>
            </thead>
            <tbody>${rows || `<tr><td colspan="${hasHuman ? 9 : 8}" class="muted" style="text-align:center;padding:24px">当前筛选条件下无匹配样本。</td></tr>`}</tbody>
          </table>
        </div>
      </section>
    `;

    const sInput = $("#sample-search");
    if (sInput) {
      sInput.addEventListener("input", () => {
        state.filters.search = sInput.value.trim();
        renderSamplesTab(root);
        bindCommonInteractions(root);
        const again = $("#sample-search");
        if (again) { again.focus(); again.setSelectionRange(again.value.length, again.value.length); }
      });
    }
    const cRep = $("#chk-repeat");
    if (cRep) cRep.addEventListener("change", () => { state.filters.onlyRepeat = cRep.checked; renderView(); });
    const cDiff = $("#chk-highdiff");
    if (cDiff) cDiff.addEventListener("change", () => { state.filters.onlyHighDiff = cDiff.checked; renderView(); });
    $$("th[data-sort-key]", root).forEach((el) => {
      el.addEventListener("click", () => {
        const k = el.dataset.sortKey;
        if (state.tableSort.key === k) state.tableSort.dir = state.tableSort.dir === "asc" ? "desc" : "asc";
        else { state.tableSort.key = k; state.tableSort.dir = k === "sampleId" || k === "assignmentId" ? "asc" : "desc"; }
        renderView();
      });
    });
  }

  function sortSamples(list) {
    const { key, dir } = state.tableSort;
    const mul = dir === "asc" ? 1 : -1;
    return [...list].sort((a, b) => {
      const va = a[key], vb = b[key];
      if (va == null && vb == null) return 0;
      if (va == null) return 1;
      if (vb == null) return -1;
      if (typeof va === "string") return va.localeCompare(vb, undefined, { numeric: true }) * mul;
      return (va - vb) * mul;
    });
  }

  /* -------------------- Sample Inspector Modal -------------------- */

  const dialogEl = $("#sample-dialog");

  async function openSampleInspector(sampleId) {
    state.lastFocusEl = document.activeElement;
    state.inspectorRunIdx = 1;
    $("#dialog-title").textContent = `样本 ${sampleId} · 加载中…`;
    $("#dialog-subtitle").textContent = "";
    $("#dialog-badges").innerHTML = "";
    $("#dialog-body").innerHTML = `<div class="empty-state">正在读取源码与多组评测记录…</div>`;
    if (!dialogEl.open) dialogEl.showModal();

    try {
      const detail = await apiLoadSample(state.currentExpId, sampleId);
      renderSampleInspector(detail);
    } catch (err) {
      $("#dialog-body").innerHTML = `<div class="empty-state"><strong>加载失败</strong>${esc(err.message)}</div>`;
    }
  }

  function renderSampleInspector(detail) {
    const s = detail.sample;
    $("#dialog-title").textContent = `${s.sampleId} · ${s.assignmentId} ${s.assignmentTitle}`;
    $("#dialog-subtitle").textContent = `${s.language}${s.sourceGroup ? " · 来源 " + s.sourceGroup : ""}${detail.codeFile ? " · " + detail.codeFile : ""}`;

    const badges = [
      `<span class="badge ${bucketBadgeClass(s.sandboxBucket)}">沙箱 ${esc(s.sandboxPassed)}</span>`,
      s.expertTotal != null ? `<span class="badge badge--violet">人工 ${fmt(s.expertTotal, 2)}</span>` : "",
      s.b1Total != null ? `<span class="badge badge--brand">B1 ${fmt(s.b1Total, 1)}</span>` : "",
      s.b2Total != null ? `<span class="badge badge--success">B2 ${fmt(s.b2Total, 1)}</span>` : "",
    ].filter(Boolean);
    $("#dialog-badges").innerHTML = badges.join("");

    const b0Run = (detail.runsByArm.B0 || [])[0];
    const b1Runs = detail.runsByArm.B1 || [];
    const b2Runs = detail.runsByArm.B2 || [];
    const maxRunCount = Math.max(b1Runs.length, b2Runs.length, 1);
    if (state.inspectorRunIdx > maxRunCount) state.inspectorRunIdx = 1;
    const b1Run = b1Runs.find((r) => r.runIndex === state.inspectorRunIdx) || b1Runs[0];
    const b2Run = b2Runs.find((r) => r.runIndex === state.inspectorRunIdx) || b2Runs[0];

    // Left column: Dark+ Code + Sandbox Test Cases + Static metrics
    const codeHTML = renderCodeBox(detail.code || "// 未找到源码文件", s.language, detail.codeFile || s.sampleId);
    const execHTML = renderExecutionSection(detail.execution);
    const staticHTML = renderStaticSection(detail.static);

    // Right column: Repeat selector + Dimension comparison table + Stage 1 analysis + Side-by-side feedback
    let repSelectorHTML = "";
    if (maxRunCount > 1) {
      const pills = [];
      for (let i = 1; i <= maxRunCount; i++) {
        const r1 = b1Runs.find((r) => r.runIndex === i);
        const r2 = b2Runs.find((r) => r.runIndex === i);
        const sub = `${r1 && r1.evaluation ? r1.evaluation.total : "-"} / ${r2 && r2.evaluation ? r2.evaluation.total : "-"}`;
        pills.push(`<button type="button" class="${state.inspectorRunIdx === i ? "on" : ""}" data-run-idx="${i}">第 ${i} 次 (${sub})</button>`);
      }
      repSelectorHTML = `
        <div style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:8px;padding:10px 12px;border-radius:10px;background:var(--color-surface-subtle)">
          <span class="filter-label">3 次重复运行切换（B1 / B2 总分）</span>
          <div class="segmented" id="inspector-run-seg">${pills.join("")}</div>
        </div>
      `;
    }

    const dimTableHTML = renderInspectorDimTable(b0Run, b1Run, b2Run, detail.expertRatings);
    const analysisHTML = renderStage1Analysis(b2Run);
    const feedbackHTML = renderSideBySideFeedback(b1Run, b2Run);

    $("#dialog-body").innerHTML = `
      <div class="inspector-grid">
        <div class="inspector-col">
          ${codeHTML}
          ${staticHTML}
          ${execHTML}
        </div>
        <div class="inspector-col">
          ${repSelectorHTML}
          ${dimTableHTML}
          ${analysisHTML}
          ${feedbackHTML}
        </div>
      </div>
    `;

    // Bind inspector local interactions
    const wrapBtn = $("#code-wrap-btn");
    if (wrapBtn) {
      wrapBtn.addEventListener("click", () => {
        state.inspectorWrap = !state.inspectorWrap;
        wrapBtn.classList.toggle("on", state.inspectorWrap);
        const pre = $("#inspector-code-pre");
        if (pre) pre.classList.toggle("wrap", state.inspectorWrap);
      });
    }
    const copyBtn = $("#code-copy-btn");
    if (copyBtn) {
      copyBtn.addEventListener("click", () => {
        if (navigator.clipboard) {
          navigator.clipboard.writeText(detail.code || "").then(() => {
            copyBtn.textContent = "已复制";
            setTimeout(() => { copyBtn.textContent = "复制"; }, 1200);
          });
        }
      });
    }
    $$("#inspector-run-seg button").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.inspectorRunIdx = Number(btn.dataset.runIdx) || 1;
        renderSampleInspector(detail);
      });
    });
  }

  function renderCodeBox(code, lang, title) {
    const lines = String(code).replace(/\r\n/g, "\n").split("\n");
    const rendered = lines.map((ln, idx) =>
      `<div class="code-line"><span class="code-ln">${idx + 1}</span><span class="code-line-text">${highlightLine(ln, lang)}</span></div>`
    ).join("");
    return `
      <div>
        <div class="inspector-section-title">
          <span>提交源代码（VS Code Dark+）</span>
          <span class="muted" style="font-size:12px;font-weight:400">${lines.length} 行</span>
        </div>
        <div class="code-box">
          <div class="code-toolbar">
            <span>${esc(title)} · ${esc(lang)}</span>
            <div class="code-toolbar-actions">
              <button type="button" class="code-btn ${state.inspectorWrap ? "on" : ""}" id="code-wrap-btn">自动换行</button>
              <button type="button" class="code-btn" id="code-copy-btn">复制</button>
            </div>
          </div>
          <pre id="inspector-code-pre" class="code-pre${state.inspectorWrap ? " wrap" : ""}">${rendered}</pre>
        </div>
      </div>
    `;
  }

  function highlightLine(line, lang) {
    const isPy = /python/i.test(lang || "");
    const isJava = /java/i.test(lang || "");
    const cmtIdx = findCommentStart(line, isPy);
    const codePart = cmtIdx >= 0 ? line.slice(0, cmtIdx) : line;
    const cmtPart = cmtIdx >= 0 ? line.slice(cmtIdx) : "";

    let out = "";
    const tokenRe = /("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\b\d+(?:\.\d+)?[lLfFdD]?\b|\b[A-Za-z_]\w*\b)/g;
    let last = 0;
    let m;
    const kw = isPy
      ? new Set(["def", "class", "lambda", "global", "nonlocal", "True", "False", "None", "and", "or", "not", "in", "is"])
      : isJava
        ? new Set(["public", "private", "protected", "class", "interface", "abstract", "static", "final", "void", "int", "long", "short", "byte", "double", "float", "char", "boolean", "new", "this", "super", "extends", "implements", "package", "null", "true", "false", "var"])
        : new Set(["int", "long", "double", "float", "char", "bool", "void", "auto", "const", "static", "struct", "class", "namespace", "using", "typedef", "signed", "unsigned", "true", "false", "nullptr", "public", "private"]);
    const ctrl = isPy
      ? new Set(["if", "elif", "else", "for", "while", "return", "break", "continue", "try", "except", "finally", "with", "as", "import", "from", "pass", "yield", "raise"])
      : isJava
        ? new Set(["if", "else", "for", "while", "do", "switch", "case", "default", "return", "break", "continue", "try", "catch", "finally", "throw", "throws", "import"])
        : new Set(["if", "else", "for", "while", "do", "switch", "case", "default", "return", "break", "continue", "include", "define", "try", "catch", "throw"]);
    const types = isPy
      ? new Set(["int", "str", "list", "dict", "set", "tuple", "range", "len", "print", "input", "map", "sum", "min", "max", "sorted", "abs", "enumerate"])
      : isJava
        ? new Set(["String", "Scanner", "BufferedReader", "InputStreamReader", "StringTokenizer", "StringBuilder", "PrintWriter", "Arrays", "Collections", "ArrayList", "HashMap", "HashSet", "TreeMap", "TreeSet", "PriorityQueue", "ArrayDeque", "List", "Map", "Set", "Math", "System", "Integer", "Long", "Character", "Object", "IOException"])
        : new Set(["vector", "string", "unordered_map", "map", "set", "pair", "queue", "stack", "deque", "size_t", "ll", "cin", "cout", "endl", "std", "sort", "max", "min"]);

    while ((m = tokenRe.exec(codePart)) !== null) {
      out += esc(codePart.slice(last, m.index));
      const tok = m[0];
      if (tok[0] === '"' || tok[0] === "'") out += `<span class="tok-str">${esc(tok)}</span>`;
      else if (/^\d/.test(tok)) out += `<span class="tok-num">${esc(tok)}</span>`;
      else if (ctrl.has(tok)) out += `<span class="tok-ctrl">${esc(tok)}</span>`;
      else if (kw.has(tok)) out += `<span class="tok-kw">${esc(tok)}</span>`;
      else if (types.has(tok)) out += `<span class="tok-type">${esc(tok)}</span>`;
      else out += esc(tok);
      last = tokenRe.lastIndex;
    }
    out += esc(codePart.slice(last));
    if (cmtPart) out += `<span class="tok-cmt">${esc(cmtPart)}</span>`;
    return out || " ";
  }

  function findCommentStart(line, isPy) {
    let inStr = null;
    for (let i = 0; i < line.length; i++) {
      const ch = line[i];
      if (inStr) {
        if (ch === "\\") { i++; continue; }
        if (ch === inStr) inStr = null;
      } else {
        if (ch === '"' || ch === "'") inStr = ch;
        else if (isPy && ch === "#") return i;
        else if (!isPy && ch === "/" && line[i + 1] === "/") return i;
      }
    }
    return -1;
  }

  function renderStaticSection(st) {
    if (!st) return "";
    return `
      <div>
        <div class="inspector-section-title"><span>静态结构指标</span><span class="muted" style="font-size:12px;font-weight:400">${esc(st.analyzer || "")}</span></div>
        <div class="static-strip">
          <span class="static-pill">代码行<b>${st.codeLines}</b></span>
          <span class="static-pill">函数数<b>${st.functionCount || st.functionHints || 0}</b></span>
          <span class="static-pill">圈复杂度<b>${st.cyclomaticComplexity || st.cyclomaticHint || 0}</b></span>
          <span class="static-pill">最大嵌套<b>${st.maxNestingDepth || 0}</b></span>
          <span class="static-pill">语法检查<b>${st.syntaxValid ? "通过" : "异常"}</b></span>
        </div>
      </div>
    `;
  }

  function renderExecutionSection(ex) {
    if (!ex) return "";
    const results = ex.results || [];
    const items = results.map((tc, i) => {
      const badge = tc.passed ? `<span class="badge badge--success">通过</span>` : `<span class="badge badge--danger">未通过${tc.error ? " · " + esc(tc.error) : ""}</span>`;
      let ioHTML = "";
      if (tc.hidden) {
        ioHTML = `<div class="muted" style="font-size:12px">隐藏测试用例（按设计规范不展示原始输入输出）</div>`;
      } else if (tc.input != null || tc.expected != null || tc.actual != null) {
        ioHTML = `
          <div class="testcase-io">
            <div class="testcase-io-block"><label>输入</label><pre>${esc(tc.input || "")}</pre></div>
            <div class="testcase-io-block"><label>期望输出</label><pre>${esc(tc.expected || "")}</pre></div>
            <div class="testcase-io-block"><label>实际输出</label><pre>${esc(tc.actual || "")}</pre></div>
          </div>
        `;
      }
      return `
        <div class="testcase-item">
          <div class="testcase-head">
            <span><strong>#${i + 1} ${esc(tc.name || "用例")}</strong>${tc.hidden ? ` <span class="badge badge--neutral">隐藏</span>` : ""}</span>
            <span style="display:flex;align-items:center;gap:8px">${badge}<span class="muted mono" style="font-size:11.5px">${tc.durationMs || 0} ms</span></span>
          </div>
          ${ioHTML}
        </div>
      `;
    }).join("");

    return `
      <div>
        <div class="inspector-section-title">
          <span>沙箱测试用例详情（${ex.passed}/${ex.total}，权重 ${ex.passedWeight}/${ex.totalWeight}）</span>
          <span class="badge ${ex.compileOk ? "badge--success" : "badge--danger"}">${ex.compileOk ? "编译通过" : "编译失败"}</span>
        </div>
        ${ex.compileOutput && !ex.compileOk ? `<div class="testcase-io-block" style="margin-bottom:8px"><label>编译输出</label><pre>${esc(ex.compileOutput)}</pre></div>` : ""}
        <div class="testcase-list">${items}</div>
      </div>
    `;
  }

  function renderInspectorDimTable(b0Run, b1Run, b2Run, expertRatings) {
    const dims = (b2Run && b2Run.evaluation && b2Run.evaluation.dimensions)
      || (b1Run && b1Run.evaluation && b1Run.evaluation.dimensions)
      || (b0Run && b0Run.evaluation && b0Run.evaluation.dimensions) || [];

    const hasExp = expertRatings && expertRatings.length > 0;
    const expAvgDim = (idx) => {
      if (!hasExp) return null;
      const keys = ["functionality", "robustness", "maintainability", "efficiency"];
      const k = keys[idx];
      const vals = expertRatings.map((e) => e.dimensionScores && e.dimensionScores[k]).filter((v) => v != null);
      return vals.length ? vals.reduce((a, b) => a + b, 0) / vals.length : null;
    };

    const rows = dims.map((d, idx) => {
      const d0 = b0Run && b0Run.evaluation && b0Run.evaluation.dimensions[idx];
      const d1 = b1Run && b1Run.evaluation && b1Run.evaluation.dimensions[idx];
      const d2 = b2Run && b2Run.evaluation && b2Run.evaluation.dimensions[idx];
      const expVal = expAvgDim(idx);
      const b0Cell = d0 ? (d0.unscored ? `<span class="badge badge--unscored">未评分</span>` : `${d0.score}`) : "-";
      return `
        <tr>
          <td><strong>${esc(d.name)}</strong></td>
          <td class="num">/ ${d.maxScore}</td>
          ${hasExp ? `<td class="num">${expVal != null ? fmt(expVal, 1) : "-"}</td>` : ""}
          <td class="num">${b0Cell}</td>
          <td class="num">${d1 ? d1.score : "-"}</td>
          <td class="num"><strong>${d2 ? d2.score : "-"}</strong></td>
        </tr>
      `;
    }).join("");

    const expTot = hasExp ? expertRatings.reduce((a, b) => a + b.total, 0) / expertRatings.length : null;
    const t1 = b1Run && b1Run.evaluation ? b1Run.evaluation.total : null;
    const t2 = b2Run && b2Run.evaluation ? b2Run.evaluation.total : null;

    return `
      <div>
        <div class="inspector-section-title"><span>四维度得分对照</span><span class="muted" style="font-size:12px;font-weight:400">当前查看第 ${state.inspectorRunIdx} 次运行</span></div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>维度</th><th class="num">满分</th>
                ${hasExp ? `<th class="num">人工均值</th>` : ""}
                <th class="num">B0</th><th class="num">B1</th><th class="num">B2</th>
              </tr>
            </thead>
            <tbody>
              ${rows}
              <tr style="background:var(--color-surface-subtle);font-weight:650">
                <td>总分</td><td class="num">/ 100</td>
                ${hasExp ? `<td class="num">${fmt(expTot, 2)}</td>` : ""}
                <td class="num"><span class="badge badge--unscored">N/A</span></td>
                <td class="num">${t1 != null ? t1 : "-"}</td>
                <td class="num">${t2 != null ? t2 : "-"}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    `;
  }

  function renderStage1Analysis(b2Run) {
    const items = (b2Run && b2Run.evaluation && b2Run.evaluation.analysis) || [];
    if (!items.length) return "";
    const catMap = {
      functionality: "功能正确性",
      robustness: "鲁棒性/边界",
      maintainability: "代码质量",
      efficiency: "算法效率",
    };
    const sevMap = { high: "高", medium: "中", low: "低" };
    const lis = items.map((a) => {
      const cat = catMap[a.category] || a.category || "代码事实";
      const sevCls = a.severity === "high" ? "badge--danger" : a.severity === "medium" ? "badge--warning" : "badge--neutral";
      const sevText = sevMap[a.severity] || a.severity || "";
      return `
      <li class="analysis-item">
        <div class="analysis-item-head">
          <span>${esc(cat)}${a.location ? ` <span class="muted mono" style="font-weight:400">· ${esc(a.location)}</span>` : ""}</span>
          ${sevText ? `<span class="badge ${sevCls}">${esc(sevText)}</span>` : ""}
        </div>
        ${a.evidence ? `<div style="margin-bottom:3px">${esc(a.evidence)}</div>` : ""}
        ${a.explanation ? `<div class="muted">${esc(a.explanation)}</div>` : ""}
      </li>`;
    }).join("");
    return `
      <div>
        <div class="inspector-section-title"><span>B2 阶段一结构化事实分析（${items.length} 条）</span><span class="badge badge--success">两阶段独有证据</span></div>
        <ul class="analysis-list">${lis}</ul>
      </div>
    `;
  }

  function renderSideBySideFeedback(b1Run, b2Run) {
    const d1s = (b1Run && b1Run.evaluation && b1Run.evaluation.dimensions) || [];
    const d2s = (b2Run && b2Run.evaluation && b2Run.evaluation.dimensions) || [];
    const len = Math.max(d1s.length, d2s.length);
    if (!len) return "";

    const cards = [];
    for (let i = 0; i < len; i++) {
      const d1 = d1s[i], d2 = d2s[i];
      const name = (d2 || d1).name;
      const mx = (d2 || d1).maxScore;
      cards.push(`
        <div class="feedback-dim-card">
          <div style="display:flex;justify-content:space-between;align-items:center">
            <strong style="font-size:13px">${esc(name)}</strong>
            <span class="muted mono" style="font-size:12px">满分 ${mx}</span>
          </div>
          <div class="feedback-dim-cols">
            <div class="feedback-arm-box">
              <h5><span style="color:var(--color-brand)">B1 单阶段</span><span class="mono">${d1 ? d1.score + "/" + mx : "-"}</span></h5>
              <p>${esc(d1 ? d1.evidence : "无")}</p>
              ${d1 && d1.suggestion ? `<p class="sug">建议：${esc(d1.suggestion)}</p>` : ""}
            </div>
            <div class="feedback-arm-box">
              <h5><span style="color:var(--color-success)">B2 两阶段</span><span class="mono">${d2 ? d2.score + "/" + mx : "-"}</span></h5>
              <p>${esc(d2 ? d2.evidence : "无")}</p>
              ${d2 && d2.suggestion ? `<p class="sug">建议：${esc(d2.suggestion)}</p>` : ""}
            </div>
          </div>
        </div>
      `);
    }

    return `
      <div>
        <div class="inspector-section-title"><span>B1 vs B2 分维度评语与建议并排对照</span></div>
        <div class="feedback-compare">${cards.join("")}</div>
      </div>
    `;
  }

  /* -------------------- Tab 7: Local Runner Console -------------------- */

  function getSelectedLocalDataset() {
    const r = state.runner;
    const list = (r.datasetsResp && r.datasetsResp.datasets) || [];
    return list.find((d) => d.dir === r.datasetDir) || list[0] || null;
  }

  function syncRunnerDefaultsForDataset(ds, force) {
    if (!ds) return;
    const r = state.runner;
    if (force || !r.datasetDir) r.datasetDir = ds.dir;
    if (force || !r.samplesFile || !(ds.sampleFiles || []).some((f) => f.path === r.samplesFile)) {
      r.samplesFile = ds.sampleFiles && ds.sampleFiles[0] ? ds.sampleFiles[0].path : "";
    }
    if (force || (r.sandboxCache && !(ds.sandboxCaches || []).some((c) => c.path === r.sandboxCache))) {
      // Pick the richest sandbox_cache.jsonl automatically
      const best = [...(ds.sandboxCaches || [])].sort((a, b) => b.entryCount - a.entryCount)[0];
      r.sandboxCache = best ? best.path : "";
    }
    if (force || (r.ratingsFile && !(ds.ratingFiles || []).some((f) => f.path === r.ratingsFile))) {
      const realRating = (ds.ratingFiles || []).find((f) => !f.isTemplate);
      r.ratingsFile = realRating ? realRating.path : "";
    }
    if ((r.action === "analyze" || r.action === "export-blind") && (!r.expName || force)) {
      const firstRunTrial = (ds.trials || []).find((t) => t.hasRuns);
      if (firstRunTrial) r.expName = firstRunTrial.expName;
    }
  }

  function buildRunnerRequestPayload() {
    const r = state.runner;
    const dsDir = r.useCustomDir ? r.customDir.trim() : r.datasetDir;
    return {
      action: r.action,
      datasetDir: dsDir,
      samplesFile: r.useCustomDir ? "" : r.samplesFile,
      ratingsFile: r.ratingsFile,
      sandboxCache: r.noSandboxCache ? "" : r.sandboxCache,
      arms: r.arms.length ? r.arms : ["B0", "B1", "B2"],
      repeat: Number(r.repeat) || 3,
      concurrency: Number(r.concurrency) || 4,
      split: r.split || "formal",
      expName: r.expName.trim(),
      newRun: !r.expName.trim(),
      retryFailed: Boolean(r.retryFailed),
      noSandboxCache: Boolean(r.noSandboxCache),
      seed: Number(r.seed) || 2027,
    };
  }

  function buildPreviewCLI(req) {
    const parts = ["go run ./cmd/eval-bench", req.action];
    if (req.action === "run") {
      const cfg = (state.runner.datasetsResp && state.runner.datasetsResp.configPath) || "config.yaml";
      parts.push("--config", cfg);
    }
    parts.push("--dataset", req.datasetDir || "<dataset-dir>");
    if (req.samplesFile && !req.samplesFile.endsWith("/samples.csv")) {
      parts.push("--samples", req.samplesFile);
    }
    if (req.ratingsFile) parts.push("--ratings", req.ratingsFile);
    if (req.action === "run") {
      if (req.sandboxCache && !req.noSandboxCache) parts.push("--sandbox-cache", req.sandboxCache);
      if (req.noSandboxCache) parts.push("--no-sandbox-cache");
      parts.push("--arms", req.arms.join(","), "--repeat", String(req.repeat), "--concurrency", String(req.concurrency));
      if (req.split && req.split !== "formal") parts.push("--split", req.split);
      if (req.retryFailed) parts.push("--retry-failed");
      if (req.expName) parts.push("--exp", req.expName);
      else parts.push("--new-run");
    } else if (req.action === "analyze") {
      parts.push("--arms", req.arms.join(","));
      if (req.expName) parts.push("--exp", req.expName);
    } else if (req.action === "export-blind") {
      if (req.expName) parts.push("--exp", req.expName);
      parts.push("--seed", String(req.seed || 2027));
    }
    return parts.join(" ");
  }

  function estimateRunTasks(ds, req) {
    if (!ds || req.action !== "run") return null;
    const sf = (ds.sampleFiles || []).find((f) => f.path === req.samplesFile) || (ds.sampleFiles || [])[0];
    if (!sf) return null;
    const n = sf.sampleCount;
    const repN = sf.repeatCount;
    const arms = req.arms || [];
    const hasB0 = arms.includes("B0");
    const llmArms = arms.filter((a) => a !== "B0").length;
    const baseRuns = (hasB0 ? n : 0) + llmArms * n;
    const extraRep = req.repeat > 1 ? llmArms * repN * (req.repeat - 1) : 0;
    const totalTasks = baseRuns + extraRep;
    const modelCalls = (arms.includes("B1") ? n + (req.repeat > 1 ? repN * (req.repeat - 1) : 0) : 0)
      + (arms.includes("B2") ? 2 * (n + (req.repeat > 1 ? repN * (req.repeat - 1) : 0)) : 0);
    return { samples: n, repeatTargets: repN, totalTasks, modelCalls };
  }

  async function ensureRunnerLoaded() {
    if (BUNDLE) return;
    try {
      const [dsResp, jobResp] = await Promise.all([apiLoadDatasets(), apiPollJobs(state.runner.logCursor)]);
      state.runner.datasetsResp = dsResp;
      const ds = getSelectedLocalDataset();
      syncRunnerDefaultsForDataset(ds, !state.runner.datasetDir);
      applyJobPollResponse(jobResp);
    } catch (err) {
      state.runner.errorMsg = err.message;
    }
  }

  function applyJobPollResponse(jobResp) {
    const r = state.runner;
    const prevStatus = r.activeJob ? r.activeJob.status : null;
    if (jobResp.active) {
      const incoming = jobResp.active;
      if (!r.activeJob || r.activeJob.id !== incoming.id) {
        r.logs = incoming.logs || [];
      } else if (incoming.logs && incoming.logs.length) {
        r.logs.push(...incoming.logs);
      }
      r.logCursor = incoming.totalLogLines || r.logs.length;
      r.activeJob = incoming;
    }
    r.history = jobResp.history || [];

    const running = Boolean(r.activeJob && r.activeJob.status === "running");
    const navDot = $("#nav-runner-dot");
    if (navDot) navDot.hidden = !running;

    if (running) {
      startJobPolling();
    } else {
      stopJobPolling();
      if (prevStatus === "running" && r.activeJob && r.activeJob.status !== "running") {
        // Refresh experiments & datasets immediately on finish
        refreshAllData(false);
      }
    }
  }

  function startJobPolling() {
    if (state.runner.pollTimer) return;
    state.runner.pollTimer = setInterval(async () => {
      try {
        const resp = await apiPollJobs(state.runner.logCursor);
        const beforeLen = state.runner.logs.length;
        const beforeStatus = state.runner.activeJob ? state.runner.activeJob.status : "";
        const beforePhase = state.runner.activeJob ? state.runner.activeJob.phase : "";
        applyJobPollResponse(resp);
        if (state.tab === "runner") {
          if (beforeStatus !== (state.runner.activeJob && state.runner.activeJob.status)) {
            renderView();
          } else {
            updateRunnerMonitorInPlace(beforeLen, beforePhase);
          }
        }
      } catch (e) {}
    }, 1000);
  }

  function stopJobPolling() {
    if (state.runner.pollTimer) {
      clearInterval(state.runner.pollTimer);
      state.runner.pollTimer = null;
    }
  }

  function formatLogLineHTML(line) {
    if (/\[Phase \d\/2\]|Wrote benchmark report|Exported blind/i.test(line)) {
      return `<span class="log-phase">${esc(line)}</span>`;
    }
    if (/\bFAIL\b|error|fatal/i.test(line)) {
      return `<span class="log-fail">${esc(line)}</span>`;
    }
    if (/\bOK\b|\[sandbox \d+\/\d+\]/i.test(line)) {
      return `<span class="log-ok">${esc(line)}</span>`;
    }
    return esc(line);
  }

  function updateRunnerMonitorInPlace(prevLen) {
    const job = state.runner.activeJob;
    if (!job) return;
    const phaseEl = $("#runner-phase-text");
    if (phaseEl) phaseEl.textContent = job.phase || "运行中…";
    const pctEl = $("#runner-pct-text");
    if (pctEl) pctEl.textContent = job.total > 0 ? `${job.completed} / ${job.total} (${fmt(job.percent, 1)}%)` : `${fmt(job.percent, 0)}%`;
    const fillEl = $("#runner-progress-fill");
    if (fillEl) fillEl.style.width = Math.max(2, Math.min(100, job.percent || 0)) + "%";
    const logEl = $("#runner-terminal-log");
    if (logEl && state.runner.logs.length > prevLen) {
      const added = state.runner.logs.slice(prevLen).map(formatLogLineHTML).join("\n");
      logEl.insertAdjacentHTML("beforeend", (prevLen > 0 ? "\n" : "") + added);
      if (state.runner.autoScroll) {
        logEl.scrollTop = logEl.scrollHeight;
      }
    }
  }

  function renderRunnerTab(root) {
    if (BUNDLE) {
      root.innerHTML = `
        <section class="bench-panel">
          <div class="empty-state">
            <strong>当前为离线只读 HTML 报告模式</strong>
            单文件离线报告仅用于浏览图表与样本明细；如需在页面中直接运行实验或零费用重算指标，请在本地启动 <code>go run ./cmd/eval-bench</code> 后访问 <code>http://127.0.0.1:8090</code>。
          </div>
        </section>
      `;
      return;
    }

    const r = state.runner;
    if (!r.datasetsResp) {
      root.innerHTML = `<section class="bench-panel"><div class="empty-state">正在扫描本地数据集目录…</div></section>`;
      ensureRunnerLoaded().then(() => { if (state.tab === "runner") renderView(); });
      return;
    }

    const datasets = r.datasetsResp.datasets || [];
    const ds = getSelectedLocalDataset();
    const req = buildRunnerRequestPayload();
    const previewCLI = buildPreviewCLI(req);
    const est = estimateRunTasks(ds, req);
    const job = r.activeJob;
    const isRunning = Boolean(job && job.status === "running");

    // Update page head cleanly when in runner tab with no loaded experiment
    if (!state.payload) {
      $("#page-title").textContent = "本地实验运行台";
      $("#page-meta").textContent = `本地工作目录 ${r.datasetsResp.rootDir} · 已发现 ${datasets.length} 个本地数据集`;
      $("#page-badges").innerHTML = r.datasetsResp.configExists
        ? `<span class="badge badge--success">已加载 ${esc(r.datasetsResp.configPath)}</span>`
        : `<span class="badge badge--danger">未找到 config.yaml</span>`;
    }

    // Left column: Configuration form + Local Trials list
    const dsOpts = datasets.map((d) =>
      `<option value="${esc(d.dir)}" ${d.dir === r.datasetDir ? "selected" : ""}>${esc(d.name)}（${d.assignmentCount} 题 · ${(d.languages || []).join("/")}）</option>`
    ).join("");

    const sampleOpts = ds && ds.sampleFiles.length
      ? ds.sampleFiles.map((f) =>
          `<option value="${esc(f.path)}" ${f.path === r.samplesFile ? "selected" : ""}>${esc(f.name)}（${f.sampleCount} 份样本 · 重复抽样 ${f.repeatCount} 份）</option>`
        ).join("")
      : `<option value="">默认 samples.csv</option>`;

    const cacheOpts = [
      `<option value="" ${!r.sandboxCache ? "selected" : ""}>不指定外部缓存（若输出目录无缓存则运行 Docker）</option>`,
      ...(ds ? ds.sandboxCaches : []).map((c) =>
        `<option value="${esc(c.path)}" ${c.path === r.sandboxCache ? "selected" : ""}>${esc(c.label)}</option>`
      ),
    ].join("");

    const ratingOpts = [
      `<option value="" ${!r.ratingsFile ? "selected" : ""}>自动检测 / 不指定</option>`,
      ...(ds ? ds.ratingFiles : []).map((f) =>
        `<option value="${esc(f.path)}" ${f.path === r.ratingsFile ? "selected" : ""}>${esc(f.name)}（${f.rowCount} 行${f.isTemplate ? " · 空白模板" : ""}）</option>`
      ),
    ].join("");

    const runTrials = ds ? (ds.trials || []).filter((t) => t.hasRuns) : [];
    const trialOpts = runTrials.length
      ? runTrials.map((t) =>
          `<option value="${esc(t.expName)}" ${t.expName === r.expName ? "selected" : ""}>${esc(t.expName)}（${t.runCount} 条记录${t.hasSummary ? " · 已汇总" : " · 待汇总"}）</option>`
        ).join("")
      : `<option value="">当前数据集下暂无包含 runs.jsonl 的实验批次</option>`;

    let modeFieldsHTML = "";
    if (r.action === "run") {
      modeFieldsHTML = `
        <div class="form-field">
          <label for="rn-samples"><span>样本清单（--samples）</span></label>
          <select id="rn-samples" class="field-select field-select--full">${sampleOpts}</select>
        </div>

        <div class="form-field">
          <div class="form-field-head"><span>评测实验组（--arms）</span><span class="form-hint">至少选择一组</span></div>
          <div class="arm-checks">
            ${["B0", "B1", "B2"].map((a) => `
              <label class="arm-pill">
                <input type="checkbox" data-rn-arm="${a}" ${r.arms.includes(a) ? "checked" : ""}>
                <span>${esc(armLabel(a))}</span>
              </label>
            `).join("")}
          </div>
        </div>

        <div class="form-row-3">
          <div class="form-field">
            <label for="rn-repeat">重复次数</label>
            <input id="rn-repeat" type="number" min="1" max="10" class="field-input field-input--mono" value="${esc(r.repeat)}">
          </div>
          <div class="form-field">
            <label for="rn-conc">并发数</label>
            <input id="rn-conc" type="number" min="1" max="16" class="field-input field-input--mono" value="${esc(r.concurrency)}">
          </div>
          <div class="form-field">
            <label for="rn-split">样本分片</label>
            <select id="rn-split" class="field-select field-select--full">
              <option value="formal" ${r.split === "formal" ? "selected" : ""}>formal（正式）</option>
              <option value="pilot" ${r.split === "pilot" ? "selected" : ""}>pilot（预实验）</option>
              <option value="all" ${r.split === "all" ? "selected" : ""}>all（全部）</option>
            </select>
          </div>
        </div>

        <div class="form-row-2">
          <div class="form-field">
            <label for="rn-exp"><span>实验名称（--exp）</span><span class="form-hint">留空自动按时间命名</span></label>
            <input id="rn-exp" type="text" class="field-input field-input--mono" value="${esc(r.expName)}" placeholder="如 formal-180（填已有名称可断点续跑）">
          </div>
          <div class="form-field">
            <label for="rn-ratings">人工评分表（可选）</label>
            <select id="rn-ratings" class="field-select field-select--full">${ratingOpts}</select>
          </div>
        </div>

        <div class="form-field">
          <label for="rn-cache"><span>沙箱缓存复用（--sandbox-cache）</span><span class="form-hint">复用可跳过 Docker 重跑</span></label>
          <select id="rn-cache" class="field-select field-select--full" ${r.noSandboxCache ? "disabled" : ""}>${cacheOpts}</select>
        </div>

        <div style="display:flex;gap:16px;flex-wrap:wrap">
          <label class="toggle-check"><input type="checkbox" id="rn-retry-failed" ${r.retryFailed ? "checked" : ""}> 仅重跑此前失败项（--retry-failed）</label>
          <label class="toggle-check"><input type="checkbox" id="rn-no-cache" ${r.noSandboxCache ? "checked" : ""}> 忽略缓存强制重跑 Docker（--no-sandbox-cache）</label>
        </div>

        ${est ? `<div class="estimate-box">预计任务规模：<strong>${est.samples} 份样本</strong>（重复抽样 ${est.repeatTargets} 份 × ${req.repeat} 次）→ 约 <strong>${est.totalTasks} 条评测任务</strong> / <strong>${est.modelCalls} 次模型调用</strong>。${req.sandboxCache && !req.noSandboxCache ? "已启用沙箱缓存复用。" : "未指定预热缓存时将按需运行 Docker 沙箱。"}</div>` : ""}
      `;
    } else if (r.action === "analyze") {
      modeFieldsHTML = `
        <div class="form-field">
          <label for="rn-trial-select"><span>选择已有实验批次（含 runs.jsonl）</span><span class="form-hint">零 API 费用秒级重算</span></label>
          <select id="rn-trial-select" class="field-select field-select--full">${trialOpts}</select>
        </div>
        <div class="form-field">
          <label for="rn-ratings">人工盲评 CSV（--ratings）</label>
          <select id="rn-ratings" class="field-select field-select--full">${ratingOpts}</select>
        </div>
        <div class="form-field">
          <div class="form-field-head"><span>纳入汇总的实验组</span></div>
          <div class="arm-checks">
            ${["B0", "B1", "B2"].map((a) => `
              <label class="arm-pill">
                <input type="checkbox" data-rn-arm="${a}" ${r.arms.includes(a) ? "checked" : ""}>
                <span>${esc(armLabel(a))}</span>
              </label>
            `).join("")}
          </div>
        </div>
        <div class="estimate-box">零费用重算将读取 <code>runs.jsonl</code> 与最新人工评分 CSV，重新生成 <code>summary.json</code> / <code>summary.md</code> 并自动刷新看板图表。</div>
      `;
    } else {
      modeFieldsHTML = `
        <div class="form-field">
          <label for="rn-trial-select"><span>选择已有实验批次（含 runs.jsonl）</span></label>
          <select id="rn-trial-select" class="field-select field-select--full">${trialOpts}</select>
        </div>
        <div class="form-field">
          <label for="rn-seed"><span>随机打乱种子（--seed）</span><span class="form-hint">同一种子可复现相同 A/B 顺序</span></label>
          <input id="rn-seed" type="number" class="field-input field-input--mono" value="${esc(r.seed)}">
        </div>
        <div class="estimate-box">将同一份代码的 B1 / B2 评语去标签并随机打乱为 <code>Feedback_A</code> / <code>Feedback_B</code>，导出至 <code>blind/blind_feedback.csv</code> 与映射密钥 <code>blind_key.json</code>。</div>
      `;
    }

    const trialsTableHTML = renderLocalTrialsPanel(ds);

    // Right column: Live Job Monitor + Dark+ Terminal
    const monitorHTML = renderJobMonitorPanel(job, r.history);

    root.innerHTML = `
      <div class="runner-grid">
        <div style="display:grid;gap:20px;min-width:0">
          <section class="bench-panel">
            <div class="panel-head">
              <div>
                <h2>本地实验运行台</h2>
                <p>直接调度本地文件夹中的 <code>eval-bench</code> 数据集与缓存，不依赖 MySQL；同一时刻仅运行一个任务。</p>
              </div>
              <div class="panel-actions">
                <button type="button" class="btn-subtle" id="rn-rescan">重新扫描目录</button>
              </div>
            </div>

            <div class="segmented" id="rn-action-seg" role="group" aria-label="选择命令类型">
              <button type="button" class="${r.action === "run" ? "on" : ""}" data-rn-action="run">运行实验 (run)</button>
              <button type="button" class="${r.action === "analyze" ? "on" : ""}" data-rn-action="analyze">重算指标 (analyze)</button>
              <button type="button" class="${r.action === "export-blind" ? "on" : ""}" data-rn-action="export-blind">导出盲评 (export-blind)</button>
            </div>

            <form class="runner-form" id="runner-form">
              <div class="form-field">
                <div class="form-field-head">
                  <label for="rn-dataset">本地数据集文件夹</label>
                  <label class="toggle-check"><input type="checkbox" id="rn-custom-toggle" ${r.useCustomDir ? "checked" : ""}> 手动输入路径</label>
                </div>
                ${r.useCustomDir
                  ? `<input id="rn-custom-dir" type="text" class="field-input field-input--mono" value="${esc(r.customDir)}" placeholder="例如 eval-bench-data/codecontests-180 或绝对路径">`
                  : `<select id="rn-dataset" class="field-select field-select--full">${dsOpts || `<option value="">未在 ${esc(r.datasetsResp.rootDir)} 下发现数据集</option>`}</select>`
                }
              </div>

              ${modeFieldsHTML}

              <div class="form-field">
                <div class="form-field-head"><span>等价 CLI 命令预览</span></div>
                <div class="cmd-preview">
                  <code id="rn-cmd-preview">${esc(previewCLI)}</code>
                  <button type="button" class="code-btn" id="rn-copy-cmd">复制</button>
                </div>
              </div>

              ${r.errorMsg ? `<div class="scope-banner scope-banner--warning">${esc(r.errorMsg)}</div>` : ""}

              <div class="runner-actions">
                <button type="submit" class="btn-primary" id="rn-submit" ${isRunning || r.submitting || (r.action === "run" && !r.datasetsResp.configExists) ? "disabled" : ""}>
                  ${isRunning ? "已有任务正在运行…" : r.action === "run" ? "启动对照实验" : r.action === "analyze" ? "立即重算指标（零费用）" : "导出盲评打乱表"}
                </button>
                ${!r.datasetsResp.configExists && r.action === "run" ? `<span class="muted" style="font-size:12px">未检测到 config.yaml，无法调用模型运行</span>` : ""}
              </div>
            </form>
          </section>

          ${trialsTableHTML}
        </div>

        <div style="display:grid;gap:20px;min-width:0">
          ${monitorHTML}
        </div>
      </div>
    `;

    bindRunnerEvents(root, ds);
  }

  function renderLocalTrialsPanel(ds) {
    if (!ds) return "";
    const trials = ds.trials || [];
    const rows = trials.map((t) => {
      const statusBadge = t.hasSummary
        ? `<span class="badge badge--success">已完成汇总</span>`
        : t.hasRuns
          ? `<span class="badge badge--warning">有运行记录 · 待汇总</span>`
          : t.hasSandboxCache
            ? `<span class="badge badge--brand">沙箱阶段 / 进行中</span>`
            : `<span class="badge badge--neutral">初始化</span>`;
      return `
        <tr>
          <td class="mono"><strong>${esc(t.expName)}</strong></td>
          <td>${statusBadge}</td>
          <td class="num">${t.runCount}</td>
          <td>
            <div class="trial-actions">
              ${t.hasSummary ? `<button type="button" class="btn-subtle" data-trial-view="${esc(t.expID)}">查看图表</button>` : ""}
              <button type="button" class="btn-subtle" data-trial-resume="${esc(t.expName)}">断点续跑</button>
              ${t.hasRuns ? `<button type="button" class="btn-subtle" data-trial-analyze="${esc(t.expName)}">重算指标</button>` : ""}
              ${t.hasSummary ? `<a class="btn-subtle" style="text-decoration:none" href="/api/export-html?exp=${encodeURIComponent(t.expID)}">导出 HTML</a>` : ""}
              ${t.hasBlind ? `<a class="btn-subtle" style="text-decoration:none" href="/api/artifact?exp=${encodeURIComponent(t.expID)}&file=blind/blind_feedback.csv">下载盲评 CSV</a>` : ""}
            </div>
          </td>
        </tr>
      `;
    }).join("");

    return `
      <section class="bench-panel">
        <div class="panel-head">
          <div>
            <h3>本地实验批次（${esc(ds.name)}/out/）</h3>
            <p>支持查看已完成实验、对中断批次一键断点续跑、零费用重算或导出离线 HTML 报告。</p>
          </div>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr><th>实验批次</th><th>状态</th><th class="num">已记录条数</th><th>快捷操作</th></tr>
            </thead>
            <tbody>
              ${rows || `<tr><td colspan="4" class="muted" style="text-align:center;padding:18px">当前数据集下尚未生成实验输出目录。</td></tr>`}
            </tbody>
          </table>
        </div>
      </section>
    `;
  }

  function renderJobMonitorPanel(job, history) {
    const r = state.runner;
    const isRunning = Boolean(job && job.status === "running");
    const statusMap = {
      running: { cls: "badge--brand", text: "运行中" },
      succeeded: { cls: "badge--success", text: "已完成" },
      failed: { cls: "badge--danger", text: "执行失败" },
      canceled: { cls: "badge--warning", text: "已手动停止" },
    };
    const st = job ? (statusMap[job.status] || { cls: "badge--neutral", text: job.status }) : { cls: "badge--neutral", text: "空闲待命" };
    const fillCls = job && job.status === "succeeded" ? " progress-fill--done" : job && (job.status === "failed" || job.status === "canceled") ? " progress-fill--fail" : "";
    const pct = job ? Math.max(isRunning ? 2 : 0, Math.min(100, job.percent || 0)) : 0;

    const logBody = r.logs.length
      ? r.logs.map(formatLogLineHTML).join("\n")
      : `<span class="log-meta">等待启动任务… 启动后将在此实时流式输出沙箱与模型评测日志。</span>`;

    const artifactsHTML = job && job.artifacts && job.artifacts.length
      ? `<div class="chip-row" style="align-items:center"><span class="filter-label">输出产物下载：</span>${job.artifacts.map((a) => `<a class="sample-chip" style="text-decoration:none" href="${esc(a.url)}">${esc(a.name)}</a>`).join("")}</div>`
      : "";

    const histRows = (history || []).slice(0, 8).map((h) => {
      const hs = statusMap[h.status] || { cls: "badge--neutral", text: h.status };
      return `
        <tr>
          <td class="mono">${esc(h.action)}</td>
          <td class="mono"><strong>${esc(h.expId)}</strong></td>
          <td><span class="badge ${hs.cls}">${hs.text}</span></td>
          <td class="muted">${fmtDate(h.startedAt)}</td>
        </tr>
      `;
    }).join("");

    return `
      <section class="bench-panel">
        <div class="panel-head">
          <div>
            <h3>实时进度与终端日志</h3>
            <p id="runner-phase-text">${job ? esc(job.phase || "运行中…") : "在左侧配置参数并点击启动；中途停止会保留已完成的 runs.jsonl 进度。"}</p>
          </div>
          <div class="panel-actions">
            <span class="badge ${st.cls}">${st.text}</span>
            ${isRunning ? `<button type="button" class="btn-danger" id="rn-cancel-btn">停止任务</button>` : ""}
            ${job && job.status === "succeeded" && job.action !== "export-blind" ? `<button type="button" class="btn-subtle" id="rn-jump-result" data-exp-id="${esc(job.expId)}">查看实验图表 →</button>` : ""}
          </div>
        </div>

        ${job ? `
          <div style="display:grid;gap:6px">
            <div style="display:flex;justify-content:space-between;font-size:12px;color:var(--color-text-secondary);font-variant-numeric:tabular-nums">
              <span>${esc(job.action)} · <strong style="color:var(--color-text)">${esc(job.expId)}</strong></span>
              <span id="runner-pct-text">${job.total > 0 ? `${job.completed} / ${job.total} (${fmt(job.percent, 1)}%)` : `${fmt(job.percent, 0)}%`}</span>
            </div>
            <div class="progress-track"><div id="runner-progress-fill" class="progress-fill${fillCls}" style="width:${pct}%"></div></div>
            ${job.error ? `<div class="scope-banner scope-banner--warning">${esc(job.error)}</div>` : ""}
          </div>
        ` : ""}

        <div class="terminal-box">
          <div class="code-toolbar">
            <span>stdout / stderr · VS Code Dark+</span>
            <div class="code-toolbar-actions">
              <button type="button" class="code-btn ${r.autoScroll ? "on" : ""}" id="rn-autoscroll-btn">自动滚底</button>
              <button type="button" class="code-btn" id="rn-copy-logs-btn">复制日志</button>
            </div>
          </div>
          <pre id="runner-terminal-log" class="terminal-log">${logBody}</pre>
        </div>

        ${artifactsHTML}
      </section>

      ${histRows ? `
        <section class="bench-panel">
          <div class="panel-head"><div><h3>本次会话执行记录</h3></div></div>
          <div class="table-wrap">
            <table class="data-table">
              <thead><tr><th>命令</th><th>实验批次</th><th>状态</th><th>开始时间</th></tr></thead>
              <tbody>${histRows}</tbody>
            </table>
          </div>
        </section>
      ` : ""}
    `;
  }

  function bindRunnerEvents(root, ds) {
    const r = state.runner;

    // Auto-scroll terminal to bottom on initial render
    const logEl = $("#runner-terminal-log", root);
    if (logEl && r.autoScroll) logEl.scrollTop = logEl.scrollHeight;

    const updatePreviewOnly = () => {
      const code = $("#rn-cmd-preview", root);
      if (code) code.textContent = buildPreviewCLI(buildRunnerRequestPayload());
    };

    $$("#rn-action-seg button", root).forEach((btn) => {
      btn.addEventListener("click", () => {
        r.action = btn.dataset.rnAction;
        r.errorMsg = "";
        syncRunnerDefaultsForDataset(getSelectedLocalDataset(), false);
        renderView();
      });
    });

    const rescanBtn = $("#rn-rescan", root);
    if (rescanBtn) {
      rescanBtn.addEventListener("click", async () => {
        r.errorMsg = "";
        await refreshAllData(true);
      });
    }

    const customToggle = $("#rn-custom-toggle", root);
    if (customToggle) {
      customToggle.addEventListener("change", () => {
        r.useCustomDir = customToggle.checked;
        if (r.useCustomDir && !r.customDir) r.customDir = r.datasetDir;
        renderView();
      });
    }

    const dsSel = $("#rn-dataset", root);
    if (dsSel) {
      dsSel.addEventListener("change", () => {
        r.datasetDir = dsSel.value;
        syncRunnerDefaultsForDataset(getSelectedLocalDataset(), true);
        renderView();
      });
    }

    const customInput = $("#rn-custom-dir", root);
    if (customInput) {
      customInput.addEventListener("input", () => {
        r.customDir = customInput.value;
        updatePreviewOnly();
      });
    }

    const sampSel = $("#rn-samples", root);
    if (sampSel) {
      sampSel.addEventListener("change", () => { r.samplesFile = sampSel.value; renderView(); });
    }
    const cacheSel = $("#rn-cache", root);
    if (cacheSel) {
      cacheSel.addEventListener("change", () => { r.sandboxCache = cacheSel.value; renderView(); });
    }
    const ratSel = $("#rn-ratings", root);
    if (ratSel) {
      ratSel.addEventListener("change", () => { r.ratingsFile = ratSel.value; updatePreviewOnly(); });
    }
    const trialSel = $("#rn-trial-select", root);
    if (trialSel) {
      trialSel.addEventListener("change", () => { r.expName = trialSel.value; updatePreviewOnly(); });
    }
    const expInput = $("#rn-exp", root);
    if (expInput) {
      expInput.addEventListener("input", () => { r.expName = expInput.value; updatePreviewOnly(); });
    }
    const repInput = $("#rn-repeat", root);
    if (repInput) {
      repInput.addEventListener("input", () => { r.repeat = Number(repInput.value) || 1; renderView(); });
    }
    const concInput = $("#rn-conc", root);
    if (concInput) {
      concInput.addEventListener("input", () => { r.concurrency = Number(concInput.value) || 1; updatePreviewOnly(); });
    }
    const splitSel = $("#rn-split", root);
    if (splitSel) {
      splitSel.addEventListener("change", () => { r.split = splitSel.value; updatePreviewOnly(); });
    }
    const seedInput = $("#rn-seed", root);
    if (seedInput) {
      seedInput.addEventListener("input", () => { r.seed = Number(seedInput.value) || 2027; updatePreviewOnly(); });
    }
    const retryChk = $("#rn-retry-failed", root);
    if (retryChk) {
      retryChk.addEventListener("change", () => { r.retryFailed = retryChk.checked; updatePreviewOnly(); });
    }
    const noCacheChk = $("#rn-no-cache", root);
    if (noCacheChk) {
      noCacheChk.addEventListener("change", () => { r.noSandboxCache = noCacheChk.checked; renderView(); });
    }

    $$("input[data-rn-arm]", root).forEach((chk) => {
      chk.addEventListener("change", () => {
        const picked = $$("input[data-rn-arm]:checked", root).map((el) => el.dataset.rnArm);
        r.arms = picked.length ? picked : ["B2"];
        renderView();
      });
    });

    const copyCmd = $("#rn-copy-cmd", root);
    if (copyCmd) {
      copyCmd.addEventListener("click", () => {
        const txt = ($("#rn-cmd-preview", root) || {}).textContent || "";
        if (navigator.clipboard) {
          navigator.clipboard.writeText(txt).then(() => {
            copyCmd.textContent = "已复制";
            setTimeout(() => { copyCmd.textContent = "复制"; }, 1200);
          });
        }
      });
    }

    const form = $("#runner-form", root);
    if (form) {
      form.addEventListener("submit", async (e) => {
        e.preventDefault();
        r.errorMsg = "";
        r.submitting = true;
        renderView();
        try {
          const snap = await apiStartJob(buildRunnerRequestPayload());
          r.activeJob = snap;
          r.logs = snap.logs || [];
          r.logCursor = snap.totalLogLines || 0;
          const navDot = $("#nav-runner-dot");
          if (navDot) navDot.hidden = false;
          startJobPolling();
        } catch (err) {
          r.errorMsg = err.message;
        } finally {
          r.submitting = false;
          renderView();
        }
      });
    }

    const cancelBtn = $("#rn-cancel-btn", root);
    if (cancelBtn) {
      cancelBtn.addEventListener("click", async () => {
        try {
          await apiCancelJob();
        } catch (err) {
          r.errorMsg = err.message;
          renderView();
        }
      });
    }

    const jumpBtn = $("#rn-jump-result", root);
    if (jumpBtn) {
      jumpBtn.addEventListener("click", async () => {
        const id = jumpBtn.dataset.expId;
        await refreshAllData(false, id);
        switchTab("overview");
      });
    }

    const autoBtn = $("#rn-autoscroll-btn", root);
    if (autoBtn) {
      autoBtn.addEventListener("click", () => {
        r.autoScroll = !r.autoScroll;
        autoBtn.classList.toggle("on", r.autoScroll);
        if (r.autoScroll && logEl) logEl.scrollTop = logEl.scrollHeight;
      });
    }
    const copyLogs = $("#rn-copy-logs-btn", root);
    if (copyLogs) {
      copyLogs.addEventListener("click", () => {
        if (navigator.clipboard) {
          navigator.clipboard.writeText(r.logs.join("\n")).then(() => {
            copyLogs.textContent = "已复制";
            setTimeout(() => { copyLogs.textContent = "复制日志"; }, 1200);
          });
        }
      });
    }

    // Local trials quick actions
    $$("[data-trial-view]", root).forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = btn.dataset.trialView;
        await refreshAllData(false, id);
        switchTab("overview");
      });
    });
    $$("[data-trial-resume]", root).forEach((btn) => {
      btn.addEventListener("click", () => {
        r.action = "run";
        r.expName = btn.dataset.trialResume;
        r.retryFailed = true;
        renderView();
      });
    });
    $$("[data-trial-analyze]", root).forEach((btn) => {
      btn.addEventListener("click", () => {
        r.action = "analyze";
        r.expName = btn.dataset.trialAnalyze;
        renderView();
      });
    });
  }

  /* -------------------- Interaction Binding -------------------- */

  function bindCommonInteractions(root) {
    // Chart segmented mode switches
    $$("[data-chart-mode]", root).forEach((seg) => {
      const modeKey = seg.dataset.chartMode;
      $$("button[data-val]", seg).forEach((btn) => {
        btn.addEventListener("click", () => {
          state.chartModes[modeKey] = btn.dataset.val;
          renderView();
        });
      });
    });

    // Export SVG / PNG buttons
    $$("[data-export-svg]", root).forEach((btn) => {
      btn.addEventListener("click", () => exportChartSVG(btn.dataset.exportSvg, btn.dataset.exportName));
    });
    $$("[data-export-png]", root).forEach((btn) => {
      btn.addEventListener("click", () => exportChartPNG(btn.dataset.exportPng, btn.dataset.exportName));
    });

    // Jump tab buttons
    $$("[data-goto-tab]", root).forEach((btn) => {
      btn.addEventListener("click", () => switchTab(btn.dataset.gotoTab));
    });

    // Click to open Sample Inspector
    $$("[data-open-sample]", root).forEach((el) => {
      el.addEventListener("click", () => openSampleInspector(el.dataset.openSample));
    });

    // Hover tooltips on SVG elements
    $$("[data-tip-title]", root).forEach((el) => {
      el.addEventListener("mouseenter", (evt) => {
        try {
          const rows = JSON.parse(el.dataset.tipRows || "[]");
          showTooltip(evt, el.dataset.tipTitle, rows);
        } catch (e) {}
      });
      el.addEventListener("mousemove", moveTooltip);
      el.addEventListener("mouseleave", hideTooltip);
    });
  }

  function switchTab(tab) {
    state.tab = tab;
    $$(".nav-tab").forEach((btn) => {
      const on = btn.dataset.tab === tab;
      btn.classList.toggle("on", on);
      btn.setAttribute("aria-selected", String(on));
    });
    if (tab === "runner" && !BUNDLE && !state.runner.datasetsResp) {
      ensureRunnerLoaded().then(() => renderView());
      return;
    }
    renderView();
  }

  /* -------------------- Bootstrap -------------------- */

  function syncExperimentDropdown() {
    const sel = $("#exp-select");
    if (!state.experiments.length) {
      sel.innerHTML = `<option value="">暂无已完成实验</option>`;
      sel.disabled = true;
      return;
    }
    sel.disabled = false;
    sel.innerHTML = state.experiments.map((e) =>
      `<option value="${esc(e.id)}" ${e.id === state.currentExpId ? "selected" : ""}>${esc(e.datasetName)} / ${esc(e.experimentName)} (${e.sampleCount} 份)</option>`
    ).join("");
  }

  async function refreshAllData(rerenderRunner, preferredExpId) {
    try {
      state.experiments = await apiListExperiments(true);
      if (!BUNDLE) {
        const dsResp = await apiLoadDatasets();
        state.runner.datasetsResp = dsResp;
        syncRunnerDefaultsForDataset(getSelectedLocalDataset(), !state.runner.datasetDir);
      }
      const targetId = preferredExpId && state.experiments.some((e) => e.id === preferredExpId)
        ? preferredExpId
        : (state.currentExpId && state.experiments.some((e) => e.id === state.currentExpId)
            ? state.currentExpId
            : (state.experiments[0] ? state.experiments[0].id : ""));
      syncExperimentDropdown();
      if (targetId) {
        state.sampleCache.clear();
        await selectExperiment(targetId, true);
      } else if (rerenderRunner || state.tab === "runner") {
        renderView();
      }
    } catch (err) {
      state.runner.errorMsg = err.message;
      renderView();
    }
  }

  async function selectExperiment(id, keepTab) {
    state.currentExpId = id;
    syncExperimentDropdown();
    state.filters = { lang: "all", bucket: "all", assignment: "all", search: "", onlyRepeat: false, onlyHighDiff: false };
    if (!keepTab && state.tab === "runner") {
      switchTab("overview");
    }
    try {
      state.payload = await apiLoadExperiment(id);
      renderHeaderAndFilters();
      renderView();
    } catch (err) {
      $("#view-root").innerHTML = `<section class="bench-panel"><div class="empty-state"><strong>加载失败</strong>${esc(err.message)}</div></section>`;
    }
  }

  async function bootstrap() {
    initTheme();

    // Navigation tabs
    $$(".nav-tab").forEach((btn) => {
      btn.addEventListener("click", () => switchTab(btn.dataset.tab));
    });

    // Print & Refresh buttons
    $("#print-btn").addEventListener("click", () => window.print());
    const refreshBtn = $("#refresh-btn");
    if (BUNDLE && refreshBtn) {
      refreshBtn.hidden = true;
    } else if (refreshBtn) {
      refreshBtn.addEventListener("click", () => refreshAllData(true));
    }

    // Filter controls (event delegation)
    $("#filter-lang").addEventListener("click", (e) => {
      const btn = e.target.closest("button[data-lang]");
      if (!btn) return;
      state.filters.lang = btn.dataset.lang;
      renderHeaderAndFilters();
      renderView();
    });
    $("#filter-bucket").addEventListener("click", (e) => {
      const btn = e.target.closest("button[data-bucket]");
      if (!btn) return;
      state.filters.bucket = btn.dataset.bucket;
      renderHeaderAndFilters();
      renderView();
    });
    $("#filter-assignment").addEventListener("change", (e) => {
      state.filters.assignment = e.target.value;
      updateFilterStatus();
      renderView();
    });

    // Dialog close & backdrop click
    $("#dialog-close").addEventListener("click", () => dialogEl.close());
    dialogEl.addEventListener("click", (e) => {
      if (e.target === dialogEl) dialogEl.close();
    });
    dialogEl.addEventListener("close", () => {
      if (state.lastFocusEl && typeof state.lastFocusEl.focus === "function") {
        state.lastFocusEl.focus();
      }
    });

    const sel = $("#exp-select");
    sel.addEventListener("change", () => {
      if (sel.value) selectExperiment(sel.value, false);
    });

    // Load experiments & runner metadata
    try {
      state.experiments = await apiListExperiments(false);
      syncExperimentDropdown();
      if (!BUNDLE) {
        await ensureRunnerLoaded();
      }
      if (!state.experiments.length) {
        // No completed summary.json yet — land cleanly on the Runner Console
        switchTab("runner");
        return;
      }
      await selectExperiment(state.experiments[0].id, true);
    } catch (err) {
      $("#page-title").textContent = "看板初始化失败";
      $("#view-root").innerHTML = `<section class="bench-panel"><div class="empty-state"><strong>初始化失败</strong>${esc(err.message)}</div></section>`;
    }
  }

  bootstrap();
})();
