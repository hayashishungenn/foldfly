/**
 * DESIGN 色板/字体 token 的单一来源(P2-1)。
 * 与 docs/DESIGN.md、src/style.css 双向校验;渲染层不再出现裸 hex 或裸字体名。
 */

export const DESIGN_COLORS = {
  paper: '#FAF6EE',
  gridLine: '#C9DCEB',
  ink: '#1F3A5F',
  pencil: '#6B7280',
  sky: '#8FC7E8',
  skyHi: '#DCEFF9',
  grass: '#7FA86B',
  markRed: '#D9482B',
  gold: '#C9A227',
  paperBack: '#E8E2D4',
} as const;

export const CANVAS = {
  width: 960,
  height: 600,
  horizonY: 520,
  groundH: 80,
  foldHeight: 600,
} as const;

export function monoFont(px: number): string {
  return `${px}px 'IBM Plex Mono', monospace`;
}

export function handFont(px: number): string {
  return `${px}px 'LXGW WenKai', 'PingFang SC', sans-serif`;
}

/** hex → rgba(r,g,b,alpha),供 Canvas 半透明填充复用色板。 */
export function withAlpha(hex: string, alpha: number): string {
  const {r, g, b} = rgbChannels(hex);
  return `rgba(${r}, ${g}, ${b}, ${alpha})`;
}

/** hex → RGB 整数通道,供 SVG/数值颜色计算复用色板。 */
export function rgbChannels(hex: string): {r: number; g: number; b: number} {
  const value = hex.replace('#', '');
  return {
    r: parseInt(value.slice(0, 2), 16),
    g: parseInt(value.slice(2, 4), 16),
    b: parseInt(value.slice(4, 6), 16),
  };
}
