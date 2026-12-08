/**
 * Resolves design tokens (tokens.css) to concrete colours for ECharts, which cannot read CSS
 * variables and does not parse oklch(). Colours are converted to rgb() via a 1×1 canvas.
 */

export interface ChartPalette {
  foreground: string;
  muted: string;
  border: string;
  background: string;
  /** Font of the page, so ECharts measures legend/axis text correctly. */
  fontFamily: string;
  /** Resolved colour per requested token, e.g. { '--chart-1': 'rgb(…)' }. */
  tokens: Record<string, string>;
}

export function resolveChartPalette(doc: Document, tokens: readonly string[]): ChartPalette {
  const style = doc.defaultView?.getComputedStyle(doc.documentElement);
  const raw = (name: string) => style?.getPropertyValue(name).trim() ?? '';
  const toRgb = createColorConverter(doc);
  const resolve = (name: string) => toRgb(raw(name)) || raw(name);
  return {
    foreground: resolve('--foreground'),
    muted: resolve('--muted-foreground'),
    border: resolve('--border'),
    background: resolve('--background'),
    fontFamily:
      (doc.body && doc.defaultView?.getComputedStyle(doc.body).fontFamily) || 'sans-serif',
    tokens: Object.fromEntries(tokens.map((t) => [t, resolve(t)])),
  };
}

function createColorConverter(doc: Document): (color: string) => string {
  let ctx: CanvasRenderingContext2D | null = null;
  try {
    const canvas = doc.createElement('canvas');
    canvas.width = canvas.height = 1;
    ctx = canvas.getContext('2d', { willReadFrequently: true });
  } catch {
    ctx = null;
  }
  return (color: string) => {
    if (!ctx || !color) {
      return '';
    }
    ctx.clearRect(0, 0, 1, 1);
    ctx.fillStyle = color;
    ctx.fillRect(0, 0, 1, 1);
    const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
    return a === 255 ? `rgb(${r}, ${g}, ${b})` : `rgba(${r}, ${g}, ${b}, ${(a / 255).toFixed(3)})`;
  };
}
