import {extract} from '../aero/extract';
import type {WorkshopDraft} from '../game/fold-draft';
import {replay} from '../fold/engine';
import {archives, planes, type PlaneId} from '../fold/planes';
import {materialProfile, grades, type PaperGradeId} from '../paper/material';
import {papers, weights, weightHints, type Paper} from '../paper/papers';
import {renderPlaneBlueprintSvg} from '../render/fold2d';
import {renderMaterialInfo, renderPlaneDetail} from './templates';
import {t} from '../i18n';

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
        <h2 id="workshop-heading">${t('从一张纸开始')}</h2>
        <p>${t('选一张纸，折出你的飞机，再去试飞场看看它能飞多远。')}</p>
        ${invalidShare ? `<p class="workshop-notice" role="status">${t('分享链接无效或来自旧版折序，请重新选择配置。')}</p>` : ''}
        ${invalidDesign ? `<p class="workshop-notice" role="status">${t('设计链接无效或来自不兼容版本。')}</p>` : ''}
        <div class="workshop-actions">
          ${draft ? `<button class="primary" id="resume-fold">${t('继续上次折纸')} →</button>` : ''}
          <button ${draft ? '' : 'class="primary" '}id="start">${draft ? t('开始新折') : t('开始折纸')} <span aria-hidden="true">→</span></button>
          <button id="design-start">${t('自由设计')}</button>
          <button id="career-start">${t('生涯模式')}</button>
        </div>
        ${draft ? `<p class="draft-note">${t('{name} · 已完成 {step} / {total} 步 · 本机保留一份进度', {name: t(planes[draft.plane].name), step: draft.history.cursor.step, total: planes[draft.plane].steps.length})}</p>` : ''}
      </div>
      <figure class="blueprint-board">
        <figcaption><span>${t('当前机型')}</span><strong>${t(selected.name)}</strong></figcaption>
        <div class="blueprint-art">${blueprint}</div>
        <dl class="blueprint-data">
          <div><dt>${t('翼展')}</dt><dd>${(aero.span * 100).toFixed(1)} <small>cm</small></dd></div>
          <div><dt>${t('质量')}</dt><dd>${(aero.mass * 1000).toFixed(2)} <small>g</small></dd></div>
          <div><dt>${t('折序')}</dt><dd>${selected.steps.length} <small>${t('步')}</small></dd></div>
        </dl>
      </figure>
    </div>
    <div class="workshop-grid">
      <div class="workshop-panel">
        <div class="panel-heading"><h3>${t('纸张配置')}</h3><p class="mono">${t(sheet.name)} · ${gsm} gsm · ${t(material.grade.name)}</p></div>
        <div class="paper-config">
          <div role="group" aria-labelledby="paper-size-title">
            <h4 id="paper-size-title">${t('规格')}</h4>
            <div class="paper-options">${papers.map((p, i) => `<button class="paper-option${paper === i ? ' selected' : ''}" data-paper="${i}" aria-pressed="${paper === i}">
              <span class="paper-icon ${p.id}" aria-hidden="true"></span><strong>${t(p.name)}</strong>
            </button>`).join('')}</div>
            <p class="config-note"><span class="mono">${dimensions(sheet)}</span> · ${t(sheet.hint)}</p>
          </div>
          <div role="group" aria-labelledby="weight-title">
            <h4 id="weight-title">${t('克重')}</h4>
            <div class="weights">${weights.map(w => `<button class="mono${gsm === w ? ' selected' : ''}" data-weight="${w}" aria-pressed="${gsm === w}">${w} gsm</button>`).join('')}</div>
            <p class="config-note">${t(weightHints[gsm])}</p>
          </div>
          <div>
            <label for="paper-grade">${t('材质')}</label>
            <select id="paper-grade">${grades.map(g => `<option value="${g.id}"${grade === g.id ? ' selected' : ''}>${t(g.name)}</option>`).join('')}</select>
            <details class="config-details" id="material-details"><summary>${t('查看材质参数')}</summary>${renderMaterialInfo(grade, gsm)}</details>
          </div>
        </div>
      </div>
      <div class="workshop-panel">
        <div class="panel-heading"><h3 id="plane-choice-title">${t('选择机型')}</h3><p>${t('预览随选纸和机型更新')}</p></div>
        <div class="plane-selector" role="group" aria-labelledby="plane-choice-title">
          ${Object.values(planes).map(p => `<button class="plane-option${plane === p.id ? ' selected' : ''}" data-plane="${p.id}" aria-pressed="${plane === p.id}">
            <strong>${t(p.name)}</strong><span class="mono">${t('{count} 步', {count: p.steps.length})}</span>
          </button>`).join('')}
        </div>
        <div class="plane-notes">
          <p>${t(selected.description)}</p>
          <p class="config-note">${t(selected.recommendation.note)}</p>
          <details class="config-details" id="plane-detail"><summary>${t('查看折序与克重对照')}</summary><div></div></details>
        </div>
      </div>
    </div>
    <div class="workshop-continue">
      <p>${t('已选')} <strong>${t(sheet.name)} · ${gsm} gsm · ${t(selected.name)}</strong></p>
      <button class="primary" id="continue-fold">${draft ? t('开始新折') : t('开始折纸')} <span aria-hidden="true">→</span></button>
    </div>
    <div class="archive" id="archive">
      <div class="archive-heading"><h3>${t('经典机型图鉴')}</h3><p>${t('查阅纪录故事，或用示例投掷配置开始折纸。')}</p></div>
      <div class="archive-grid">${archives.map(a => `<article class="record-card">
        <div class="rc-head"><span class="badge">${t(a.badge)}</span><h4>${t(a.name)}</h4><div class="sub">${t(a.designer)}</div></div>
        <div class="rc-body">
          <div class="archive-score mono">${t(a.score)}</div>
          <div class="stats"><div><span class="lbl">${t('推荐用纸')}</span><span class="val mono">${t(a.recommendedPaper)}</span></div><div><span class="lbl">${t('示例投掷')}</span><span class="val mono">${t(a.optimalAngle)}</span></div></div>
          <p>${t(a.story)}</p><p>${t(a.strategy)}</p>
          <div class="rc-foot"><a href="${a.source}" target="_blank" rel="noopener noreferrer">${t(a.sourceLabel)} ↗</a><button type="button" class="preset-btn" data-preset="${a.id}">${t('采用配置')}</button></div>
        </div>
      </article>`).join('')}</div>
    </div>
  </section>`;
}

export function populatePlaneDetail(panel: HTMLDetailsElement, plane: PlaneId, grade: PaperGradeId): void {
  const content = panel.querySelector('div')!;
  if (panel.open && !content.firstChild) content.innerHTML = renderPlaneDetail(plane, grade);
}
