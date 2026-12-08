/**
 * Tree-shaken ECharts build (ADR-0003): only the chart types and components we use.
 * Loaded lazily by the chart components, so pages without charts don't pay for it.
 */
import { BarChart, LineChart } from 'echarts/charts';
import {
  AriaComponent,
  BrushComponent,
  GridComponent,
  LegendComponent,
  MarkLineComponent,
  ToolboxComponent,
  TooltipComponent,
} from 'echarts/components';
import * as echarts from 'echarts/core';
import { SVGRenderer } from 'echarts/renderers';

echarts.use([
  LineChart,
  BarChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  MarkLineComponent,
  BrushComponent,
  ToolboxComponent,
  AriaComponent,
  SVGRenderer,
]);

export { echarts };
