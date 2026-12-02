import { useState } from 'react'
import type { DayActivity, TesterActivity } from '../api'
import { STACK_ORDER, STATUS_LABEL } from './ui'

/** Rounds a max value up to a tidy axis ceiling and returns tick values. */
function niceTicks(max: number): number[] {
  if (max <= 0) return [0, 1]
  const rough = max / 4
  const mag = 10 ** Math.floor(Math.log10(rough))
  const step = [1, 2, 5, 10].map((m) => m * mag).find((s) => s >= rough)!
  const ticks = []
  for (let v = 0; v <= max + step - 1e-9; v += step) ticks.push(Math.round(v))
  return ticks
}

const shortDate = (d: string) => {
  const [, m, day] = d.split('-')
  return `${Number(m)}/${Number(day)}`
}

/** Results recorded per day, stacked by status. */
export function ActivityChart({ data }: { data: DayActivity[] }) {
  const [hover, setHover] = useState<number | null>(null)
  const [asTable, setAsTable] = useState(false)
  const totals = data.map((d) => STACK_ORDER.reduce((n, s) => n + d[s], 0))
  const ticks = niceTicks(Math.max(...totals, 0))
  const top = ticks[ticks.length - 1]

  const W = 640, H = 220, padL = 32, padB = 22, padT = 8
  const plotW = W - padL, plotH = H - padB - padT
  const slot = plotW / data.length
  const barW = Math.max(4, Math.min(28, slot * 0.6))
  const y = (v: number) => padT + plotH - (v / top) * plotH
  const labelEvery = Math.ceil(data.length / 10)

  return (
    <figure className="chart">
      <figcaption>
        <span className="chart-title">Results per day</span>
        <button className="link small" onClick={() => setAsTable(!asTable)}>{asTable ? 'Show chart' : 'Show table'}</button>
      </figcaption>
      <div className="legend">
        {STACK_ORDER.map((s) => (
          <span key={s}><i className={`swatch fill-${s}`} aria-hidden="true" />{STATUS_LABEL[s]}</span>
        ))}
      </div>
      {asTable ? (
        <table className="table compact">
          <thead><tr><th>Date</th>{STACK_ORDER.map((s) => <th key={s} className="num">{STATUS_LABEL[s]}</th>)}<th className="num">Total</th></tr></thead>
          <tbody>
            {data.map((d, i) => (
              <tr key={d.date}><td>{d.date}</td>{STACK_ORDER.map((s) => <td key={s} className="num">{d[s]}</td>)}<td className="num">{totals[i]}</td></tr>
            ))}
          </tbody>
        </table>
      ) : (
        <div className="chart-plot" onMouseLeave={() => setHover(null)}>
          <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Stacked column chart of test results per day by status">
            {ticks.map((t) => (
              <g key={t}>
                <line x1={padL} x2={W} y1={y(t)} y2={y(t)} className={t === 0 ? 'axis' : 'grid'} />
                <text x={padL - 6} y={y(t) + 4} textAnchor="end" className="tick">{t}</text>
              </g>
            ))}
            {data.map((d, i) => {
              const cx = padL + slot * i + slot / 2
              let acc = 0
              const segs = STACK_ORDER.filter((s) => d[s] > 0)
              return (
                <g key={d.date}>
                  {hover === i && <rect x={padL + slot * i} y={padT} width={slot} height={plotH} className="hover-band" />}
                  {segs.map((s, k) => {
                    const y0 = y(acc), y1 = y(acc + d[s])
                    acc += d[s]
                    const isTop = k === segs.length - 1
                    // 2px surface gap between stacked segments; only the top segment gets rounded corners.
                    const h = Math.max(0, y0 - y1 - (k > 0 ? 2 : 0))
                    return isTop ? (
                      <path key={s} className={`fill-${s}`} d={roundedTop(cx - barW / 2, y1, barW, h, Math.min(4, h, barW / 2))} />
                    ) : (
                      <rect key={s} className={`fill-${s}`} x={cx - barW / 2} y={y1} width={barW} height={h} />
                    )
                  })}
                  {i % labelEvery === 0 && <text x={cx} y={H - 6} textAnchor="middle" className="tick">{shortDate(d.date)}</text>}
                  <rect x={padL + slot * i} y={padT} width={slot} height={plotH} fill="transparent" onMouseEnter={() => setHover(i)} />
                </g>
              )
            })}
          </svg>
          {hover !== null && (
            <div
              className="tooltip"
              style={{
                left: `${((padL + slot * hover + slot / 2) / W) * 100}%`,
                // Keep the tooltip inside the plot near either edge.
                transform: hover < data.length * 0.2 ? 'translateX(-10%)' : hover > data.length * 0.8 ? 'translateX(-90%)' : 'translateX(-50%)',
              }}
            >
              <div className="tooltip-title">{data[hover].date} · {totals[hover]} results</div>
              {STACK_ORDER.filter((s) => data[hover][s] > 0).map((s) => (
                <div key={s}><i className={`swatch fill-${s}`} aria-hidden="true" />{STATUS_LABEL[s]} <b>{data[hover][s]}</b></div>
              ))}
            </div>
          )}
        </div>
      )}
    </figure>
  )
}

function roundedTop(x: number, y: number, w: number, h: number, r: number) {
  if (h <= 0) return ''
  return `M${x},${y + h} V${y + r} Q${x},${y} ${x + r},${y} H${x + w - r} Q${x + w},${y} ${x + w},${y + r} V${y + h} Z`
}

/** Results per tester, one stacked bar each, scaled to the busiest tester. */
export function TesterChart({ testers }: { testers: TesterActivity[] }) {
  const max = Math.max(1, ...testers.map((t) => t.total))
  return (
    <figure className="chart">
      <figcaption><span className="chart-title">Results by tester</span></figcaption>
      {testers.length === 0 && <div className="muted small">No results in this period.</div>}
      {testers.map((t) => (
        <div key={t.user_id ?? 0} className="tester-row">
          <span className="tester-name">{t.name}</span>
          <div className="tester-bar" style={{ width: `${(t.total / max) * 100}%` }}>
            {STACK_ORDER.filter((s) => t[s] > 0).map((s) => (
              <div key={s} className={`seg fill-${s}`} style={{ flexGrow: t[s] }} title={`${t.name} · ${STATUS_LABEL[s]}: ${t[s]}`} />
            ))}
          </div>
          <span className="num small">{t.total}</span>
        </div>
      ))}
    </figure>
  )
}
