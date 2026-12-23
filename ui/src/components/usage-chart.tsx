import { useState, type PointerEvent } from 'react'
import type { Sample } from '@/lib/api'
import { clock, t } from '@/lib/i18n'

const W = 720, H = 220, L = 64, R = 8, T = 10, B = 26
const series = [
  { key: 'cpu', label: 'CPU', stroke: 'stroke-chart-1', fill: 'fill-chart-1', bg: 'bg-chart-1' },
  { key: 'mem', label: 'RAM', stroke: 'stroke-chart-2', fill: 'fill-chart-2', bg: 'bg-chart-2' },
] as const

// CPU and RAM share one 0-100% axis, so they share one chart.
export function UsageChart({ points }: { points: Sample[] }) {
  const [at, setAt] = useState<number | null>(null)
  if (points.length < 2) return <p className="grid h-52 place-content-center text-muted-foreground">{t('Đang thu thập số liệu, biểu đồ sẽ hiện sau vài giây.', 'Collecting data, the chart appears in a few seconds.')}</p>
  const t0 = points[0].t, t1 = points[points.length - 1].t
  const mins = Math.max(1, Math.round((t1 - t0) / 60))
  const x = (v: number) => L + ((v - t0) / Math.max(1, t1 - t0)) * (W - L - R)
  const y = (v: number) => T + (1 - v / 100) * (H - T - B)
  const move = (e: PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    const px = ((e.clientX - r.left) / r.width) * W
    let best = 0
    points.forEach((p, i) => { if (Math.abs(x(p.t) - px) < Math.abs(x(points[best].t) - px)) best = i })
    setAt(best)
  }
  const p = at == null ? undefined : points[at]
  const step = Math.max(1, Math.floor(points.length / 10))
  return (
    <div className="grid gap-3">
      <div className="flex gap-4 text-muted-foreground">{series.map((s) => <span key={s.key} className="flex items-center gap-2"><i className={`h-0.75 w-3.5 rounded ${s.bg}`} />{s.label} <b className="font-semibold text-foreground tabular-nums">{Math.round(points[points.length - 1][s.key])}%</b></span>)}</div>
      <div className="relative">
        <svg viewBox={`0 0 ${W} ${H}`} className="block w-full touch-pan-y" role="img" data-chart aria-label={t('CPU và RAM trong 30 phút gần nhất', 'CPU and memory, last 30 minutes')} onPointerMove={move} onPointerLeave={() => setAt(null)}>
          {[0, 50, 100].map((v) => <g key={v}><line x1={L} x2={W - R} y1={y(v)} y2={y(v)} className="stroke-border" /><text x={L - 8} y={y(v) + 4} textAnchor="end" className="fill-muted-foreground text-[24px] sm:text-xs">{v}%</text></g>)}
          <text x={L} y={H - 5} className="fill-muted-foreground text-[24px] sm:text-xs">{t(`${mins} phút trước`, `${mins} min ago`)}</text>
          <text x={W - R} y={H - 5} textAnchor="end" className="fill-muted-foreground text-[24px] sm:text-xs">{t('Bây giờ', 'Now')}</text>
          {series.map((s) => <path key={s.key} fill="none" strokeWidth="2" strokeLinejoin="round" vectorEffect="non-scaling-stroke" className={s.stroke} d={points.map((q, i) => `${i ? 'L' : 'M'}${x(q.t).toFixed(1)} ${y(q[s.key]).toFixed(1)}`).join('')} />)}
          {p && <><line x1={x(p.t)} x2={x(p.t)} y1={T} y2={H - B} className="stroke-muted-foreground" />{series.map((s) => <circle key={s.key} cx={x(p.t)} cy={y(p[s.key])} r="4.5" strokeWidth="2" className={`${s.fill} stroke-card`} />)}</>}
        </svg>
        {p && (
          <div data-tip className="pointer-events-none absolute top-0 rounded-md border bg-popover px-2.5 py-1.5 text-xs whitespace-nowrap shadow-md" style={x(p.t) > W / 2 ? { right: `${100 - (x(p.t) / W) * 100 + 2}%` } : { left: `${(x(p.t) / W) * 100 + 2}%` }}>
            <b>{clock(p.t)}</b>{series.map((s) => <div key={s.key} className="flex items-center gap-2"><i className={`h-0.75 w-3 rounded ${s.bg}`} />{s.label} {Math.round(p[s.key])}%</div>)}
          </div>
        )}
      </div>
      <details className="text-muted-foreground"><summary className="cursor-pointer">{t('Xem dạng bảng', 'View as table')}</summary>
        <table className="mt-2 w-full max-w-xs text-left"><thead><tr><th>{t('Lúc', 'Time')}</th><th>CPU</th><th>RAM</th></tr></thead>
          <tbody>{points.filter((_, i) => i % step === 0).map((q) => <tr key={q.t}><td>{clock(q.t)}</td><td>{Math.round(q.cpu)}%</td><td>{Math.round(q.mem)}%</td></tr>)}</tbody></table>
      </details>
    </div>
  )
}
