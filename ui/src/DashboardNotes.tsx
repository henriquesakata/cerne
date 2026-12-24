import { useLayoutEffect, useRef, useState } from 'react'
import type { NotesHistory, NotesMark, NotesWeek } from './api'
import { WeekColumns, type Column } from './CostCharts'
import { fmtTok } from './costFormat'
import { isoWeek, isPartial } from './costStats'
import { useT } from './i18n'
import { useDay } from './UsageCharts'

// As notas semana a semana no Dashboard (F-0737): quantas são, quanto texto têm
// e em quantos cards serviram, na mesma linha do tempo, com as rodadas do
// dreaming marcadas. Três gráficos, cada um com a sua escala.

const SERIES = ['cards', 'helped', 'noise']
const LISTED = 6 // passes listed open; more than that fold, as daily passes bury the charts
// helped is the good one and noise the warning one, in the system's own colours
const seg = (part: string) => (part === 'cards' ? 'costs-seg-1' : `costs-seg-${part}`)

export default function DashboardNotes({ history, until = '' }: { history: NotesHistory | null | undefined; until?: string }) {
  const { t, lang } = useT()
  const short = useDay()
  const [picked, setPicked] = useState<string | null>(null) // the week's start: the period moves the places
  // a narrow screen shows part of a drawing: the latest weeks, not the oldest
  const box = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    for (const el of box.current?.querySelectorAll('.dash-process-scroll') ?? []) el.scrollLeft = el.scrollWidth
  }, [history?.weeks.length])
  if (!history) return null
  const m = t.dashboard.notesHistory
  const { weeks, answers_since: since } = history
  const found = weeks.findIndex((w) => w.start === picked)
  const at = found < 0 ? weeks.length - 1 : found
  const pickAt = (i: number) => setPicked(weeks[i].start)
  const num = (v: number) => new Intl.NumberFormat(lang).format(v)
  const day = (iso: string) => short(iso.slice(0, 10))
  const now = Date.parse(`${until}T12:00:00Z`) // the report's clock, not this machine's
  const answered = weeks.some((w) => w.answers)
  const inChart = (w: NotesWeek) => since !== '' && w.start >= since

  const column = (w: NotesWeek, extra: Partial<Column>): Column => {
    const start = Date.parse(`${w.start}T00:00:00Z`)
    return { week: isoWeek(start), start, total: 0, byRole: {}, ...extra }
  }
  const of = (c: Column) => weeks.findIndex((w) => Date.parse(`${w.start}T00:00:00Z`) === c.start)
  const title = (w: NotesWeek) =>
    m.week(day(w.start)) + (isPartial(Date.parse(`${w.start}T00:00:00Z`), weeks[0].start, until, now) ? ` (${t.costs.charts.partial})` : '')
  const size = (w: NotesWeek) => (w.chars === null ? m.unmeasured : m.chars(num(w.chars)))
  const answers = (w: NotesWeek) => (w.answers ? m.answers(w.answers.cards, w.answers.helped, w.answers.noise) : m.noAnswer)
  const said = (x: NotesMark) => (x.pass ? m.pass : m.accepts)(day(x.at), m.kinds[x.kind] ?? x.kind, x.accepted)
  const values = (w: NotesWeek) => [
    m.activeNotes(num(w.active)),
    m.entered(num(w.in)),
    m.left(num(w.out)),
    size(w),
    ...(inChart(w) ? [answers(w)] : []),
    ...w.marks.map(said),
  ]
  const line = (w: NotesWeek) => `${title(w)}: ${values(w).join('; ')}`

  // one label a week: its days, or how many passes when the days are many
  // the picked week's are already in its detail
  const elsewhere = weeks.flatMap((w, i) => (i === at ? [] : w.marks))
  const marks = weeks.flatMap((w) => {
    if (w.marks.length === 0) return []
    const days = [...new Set(w.marks.map((x) => day(x.at)))]
    const passes = w.marks.filter((x) => x.pass).length
    const id = days.length <= 2 ? days.join(', ') : passes > 1 ? m.passes(passes) : `${days[0]}–${days[days.length - 1]}`
    return [{ id, at: w.marks[0].at }]
  })

  const list = (
    <ul className="dash-changes" aria-label={m.marks}>
      {[...elsewhere].reverse().map((x, i) => (
        <li key={i}>{said(x)}</li>
      ))}
    </ul>
  )

  const chart = (name: string, columns: Column[], extra: Partial<Parameters<typeof WeekColumns>[0]>) => (
    <>
      <h3>{name}</h3>
      <WeekColumns
        weeks={columns}
        total={columns.reduce((a, c) => a + c.total, 0)}
        since={weeks[0].start}
        until={until}
        now={now}
        order={(a, b) => SERIES.indexOf(a) - SERIES.indexOf(b)}
        name={(p) => m.series[p]}
        seg={seg}
        whole="costs-seg-1"
        labelOf={(c) => day(new Date(c.start).toISOString())}
        marks={marks}
        format={(v) => fmtTok(v, lang)}
        label={() => name}
        partsName={t.dashboard.charts.legend(name)}
        weeksName={t.dashboard.charts.values(name)}
        pick={{ at, on: pickAt }}
        keepEmpty
        marksBehind
        {...extra}
      />
    </>
  )

  return (
    <div className="dash-process dash-charts dash-notes" ref={box}>
      <section className="dash-card">
        <h2>
          <a href="#/notes">{m.title}</a>
        </h2>
        {!answered && <p className="muted dash-note">{m.fewer}</p>}
        {chart(
          m.active,
          weeks.map((w) => column(w, { total: w.active })),
          { describe: (c) => line(weeks[of(c)]), pick: { at, on: pickAt, label: (c) => line(weeks[of(c)]) } },
        )}
        {/* what a mouse, a key or a finger asks of one week */}
        <div className="dash-notes-week" data-testid="notes-week">
          <strong>{title(weeks[at])}</strong>
          <ul>
            {/* two passes of one day can read the same: the place tells them apart */}
            {values(weeks[at]).map((v, i) => (
              <li key={i}>{v}</li>
            ))}
          </ul>
        </div>
        {chart(
          m.size,
          weeks.map((w) => column(w, { total: w.chars ?? 0, empty: w.chars === null })),
          { describe: (c) => `${title(weeks[of(c)])}: ${size(weeks[of(c)])}`, emptyMark: '—' },
        )}
        {since !== '' && (
          <>
            {chart(
              m.use,
              weeks.map((w) => {
                const a = inChart(w) ? w.answers : null
                const byRole: Record<string, number> = a ? { cards: a.cards, helped: a.helped, noise: a.noise } : {}
                return column(w, { total: a?.cards ?? 0, byRole, empty: inChart(w) && !a, skip: !inChart(w) })
              }),
              { whole: undefined, beside: true, emptyMark: '—', describe: (c) => `${title(weeks[of(c)])}: ${answers(weeks[of(c)])}` },
            )}
            <p className="muted dash-note">
              {m.since(day(since))} {weeks.some((w) => inChart(w) && !w.answers) && m.blank}
            </p>
          </>
        )}
        {elsewhere.length > LISTED ? (
          <details className="dash-changes">
            <summary>{`${m.marks} (${elsewhere.length})`}</summary>
            {list}
          </details>
        ) : (
          elsewhere.length > 0 && list
        )}
      </section>
    </div>
  )
}
