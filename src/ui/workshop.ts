import {extract} from '../aero/extract';
import type {WorkshopDraft} from '../game/fold-draft';
import {replay} from '../fold/engine';
import {archives, planes, type PlaneId} from '../fold/planes';
import {materialProfile, grades, type PaperGradeId} from '../paper/material';
import {papers, weights, weightHints, type Paper} from '../paper/papers';
import {renderPlaneBlueprintSvg} from '../render/fold2d';
import {renderMaterialInfo, renderPlaneDetail} from './templates';

type WorkshopOptions = {
  paper: number;
  gsm: (typeof weights)[number];
  grade: PaperGradeId;
  plane: PlaneId;
  invalidShare: boolean;
  invalidDesign: boolean;
  draft: WorkshopDraft | null;
};

const dimensions = (paper: Paper) => `${Number((paper.width * 1000).toFixed(1))} × ${Number((paper.height * 1000).toFixed(1))} mm`;

export function renderWorkshop({paper, gsm, grade, plane, invalidShare, invalidDesign, draft}: WorkshopOptions): string {
  const sheet = papers[paper];
  const selected = planes[plane];
  const material = materialProfile(grade, gsm);
  const folded = replay(sheet, selected.steps.length, selected.steps);
  const aero = extract(folded, gsm);
  const blueprint = renderPlaneBlueprintSvg(folded, aero, sheet);

  return `<section class="workshop" aria-labelledby="workshop-heading">
    <div class="workshop-hero">
      <div class="workshop-intro">
        <h2 id="workshop-heading">从一张纸开始</h2>
        <p>选一张纸，折出你的飞机，再去试飞场看看它能飞多远。</p>
        ${invalidShare ? '<p class="workshop-notice" role="status">分享链接无效或来自旧版折序，请重新选择配置。</p>' : ''}
        ${invalidDesign ? '<p class="workshop-notice" role="status">设计链接无效或来自不兼容版本。</p>' : ''}
        <div class="workshop-actions">
          ${draft ? '<button class="primary" id="resume-fold">继续上次折纸 →</button>' : ''}
          <button ${draft ? '' : 'class="primary" '}id="start">${draft ? '开始新折' : '开始折纸'} <span aria-hidden="true">→</span></button>
          <button id="design-start">自由设计</button>
          <button id="career-start">生涯模式</button>
        </div>
        ${draft ? `<p class="draft-note">${planes[draft.plane].name} · 已完成 ${draft.history.cursor.step} / ${planes[draft.plane].steps.length} 步 · 本机保留一份进度</p>` : ''}
      </div>
      <figure class="blueprint-board">
        <figcaption><span>当前机型</span><strong>${selected.name}</strong></figcaption>
        <div class="blueprint-art">${blueprint}</div>
        <dl class="blueprint-data">
          <div><dt>翼展</dt><dd>${(aero.span * 100).toFixed(1)} <small>cm</small></dd></div>
          <div><dt>质量</dt><dd>${(aero.mass * 1000).toFixed(2)} <small>g</small></dd></div>
          <div><dt>折序</dt><dd>${selected.steps.length} <small>步</small></dd></div>
        </dl>
      </figure>
    </div>
    <div class="workshop-grid">
      <div class="workshop-panel">
        <div class="panel-heading"><h3>纸张配置</h3><p class="mono">${sheet.name} · ${gsm} gsm · ${material.grade.name}</p></div>
        <div class="paper-config">
          <div role="group" aria-labelledby="paper-size-title">
            <h4 id="paper-size-title">规格</h4>
            <div class="paper-options">${papers.map((p, i) => `<button class="paper-option${paper === i ? ' selected' : ''}" data-paper="${i}" aria-pressed="${paper === i}">
              <span class="paper-icon ${p.id}" aria-hidden="true"></span><strong>${p.name}</strong>
            </button>`).join('')}</div>
            <p class="config-note"><span class="mono">${dimensions(sheet)}</span> · ${sheet.hint}</p>
          </div>
          <div role="group" aria-labelledby="weight-title">
            <h4 id="weight-title">克重</h4>
            <div class="weights">${weights.map(w => `<button class="mono${gsm === w ? ' selected' : ''}" data-weight="${w}" aria-pressed="${gsm === w}">${w} gsm</button>`).join('')}</div>
            <p class="config-note">${weightHints[gsm]}</p>
          </div>
          <div>
            <label for="paper-grade">材质</label>
            <select id="paper-grade">${grades.map(g => `<option value="${g.id}"${grade === g.id ? ' selected' : ''}>${g.name}</option>`).join('')}</select>
            <details class="config-details" id="material-details"><summary>查看材质参数</summary>${renderMaterialInfo(grade, gsm)}</details>
          </div>
        </div>
      </div>
      <div class="workshop-panel">
        <div class="panel-heading"><h3 id="plane-choice-title">选择机型</h3><p>预览随选纸和机型更新</p></div>
        <div class="plane-selector" role="group" aria-labelledby="plane-choice-title">
          ${Object.values(planes).map(p => `<button class="plane-option${plane === p.id ? ' selected' : ''}" data-plane="${p.id}" aria-pressed="${plane === p.id}">
            <strong>${p.name}</strong><span class="mono">${p.steps.length} 步</span>
          </button>`).join('')}
        </div>
        <div class="plane-notes">
          <p>${selected.description}</p>
          <p class="config-note">${selected.recommendation.note}</p>
          <details class="config-details" id="plane-detail"><summary>查看折序与克重对照</summary><div></div></details>
        </div>
      </div>
    </div>
    <div class="workshop-continue">
      <p>已选 <strong>${sheet.name} · ${gsm} gsm · ${selected.name}</strong></p>
      <button class="primary" id="continue-fold">${draft ? '开始新折' : '开始折纸'} <span aria-hidden="true">→</span></button>
    </div>
    <div class="archive" id="archive">
      <div class="archive-heading"><h3>经典机型图鉴</h3><p>查阅纪录故事，或用示例投掷配置开始折纸。</p></div>
      <div class="archive-grid">${archives.map(a => `<article class="record-card">
        <div class="rc-head"><span class="badge">${a.badge}</span><h4>${a.name}</h4><div class="sub">${a.designer}</div></div>
        <div class="rc-body">
          <div class="archive-score mono">${a.score}</div>
          <div class="stats"><div><span class="lbl">推荐用纸</span><span class="val mono">${a.recommendedPaper}</span></div><div><span class="lbl">示例投掷</span><span class="val mono">${a.optimalAngle}</span></div></div>
          <p>${a.story}</p><p>${a.strategy}</p>
          <div class="rc-foot"><a href="${a.source}" target="_blank" rel="noopener noreferrer">${a.sourceLabel} ↗</a><button type="button" class="preset-btn" data-preset="${a.id}">采用配置</button></div>
        </div>
      </article>`).join('')}</div>
    </div>
  </section>`;
}

export function populatePlaneDetail(panel: HTMLDetailsElement, plane: PlaneId, grade: PaperGradeId): void {
  const content = panel.querySelector('div')!;
  if (panel.open && !content.firstChild) content.innerHTML = renderPlaneDetail(plane, grade);
}
