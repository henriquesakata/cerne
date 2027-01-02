import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import type { NoteRank, NotesHistory, NotesMark, NotesWeek } from './api'
import { WeekColumns, type Column } from './CostCharts'
import { fmtTok } from './costFormat'
import { isoWeek, isPartial } from './costStats'
import { useT } from './i18n'
import { Bars, useDay } from './UsageCharts'
import { weekChange, type WeekPoint } from './weekChange'
import { running, useSaid } from './weekSaid'

// As notas semana a semana no Dashboard (F-0737): quantas são, quanto texto têm
// e quanto serviram e atrapalharam por card, na mesma linha do tempo, com as
// rodadas do dreaming marcadas. Três gráficos, cada um com a sua escala, e as
// notas para olhar (F-0817).

const SERIES = ['helped', 'noise']
const LISTED = 6 // passes listed open; more than that fold, as daily passes bury the charts
// helped is the good one and noise the warning one, in the system's own colours
const seg = (part: string) => `costs-seg-${part}`

type Props = { history: NotesHistory | null | undefined; since?: string; until?: string; minSample?: number }

export default function DashboardNotes({ history, since: from = '', until = '', minSample = 0 }: Props) {
  const { t, lang } = useT()
  const short = useDay()
  const say = useSaid()
  const [picked, setPicked] = useState<string | null>(null) // the week's start: the period moves the places
  // a narrow screen shows part of a drawing: the latest weeks, not the oldest
  const box = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    for (const el of box.current?.querySelectorAll('.dash-process-scroll') ?? []) el.scrollLeft = el.scrollWidth
  }, [history?.weeks.length])
  if (!history) return null
  const m = t.dashboard.notesHistory
  const c = t.dashboard.change
  const { weeks, answers_since: since } = history
  const found = weeks.findIndex((w) => w.start === picked)
  const at = found < 0 ? weeks.length - 1 : found
  const pickAt = (i: number) => setPicked(weeks[i].start)
  const num = (v: number) => new Intl.NumberFormat(lang).format(v)
  const day = (iso: string) => short(iso.slice(0, 10))
  const now = Date.parse(`${until}T12:00:00Z`) // the report's clock, not this machine's
  const answered = weeks.some((w) => w.answers)
  const counted = history.top_helped !== undefined // an older server sends neither the totals nor the lists
  const inChart = (w: NotesWeek) => since !== '' && w.start >= since

  const column = (w: NotesWeek, extra: Partial<Column>): Column => {
    const start = Date.parse(`${w.start}T00:00:00Z`)
    return { week: isoWeek(start), start, total: 0, byRole: {}, ...extra }
  }
  const of = (c: Column) => weeks.findIndex((w) => Date.parse(`${w.start}T00:00:00Z`) === c.start)
  const title = (w: NotesWeek) =>
    m.week(day(w.start)) + (isPartial(Date.parse(`${w.start}T00:00:00Z`), weeks[0].start, until, now) ? ` (${t.costs.charts.partial})` : '')
  const size = (w: NotesWeek) => (w.chars === null ? m.unmeasured : m.chars(num(w.chars)))
  const perCard = (v: number) => new Intl.NumberFormat(lang, { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(v)
  const answers = (w: NotesWeek) => (w.answers ? m.answers(w.answers.cards, w.answers.helped, w.answers.noise) : m.noAnswer)
  // the numbers the two bars come from
  const totals = (w: NotesWeek) => {
    const a = w.answers
    if (a?.helped_notes === undefined || a.noise_notes === undefined) return []
    const cited = a.helped_notes + a.noise_notes
    return [
      m.perCard(perCard(a.helped_notes / a.cards), perCard(a.noise_notes / a.cards)),
      m.totals(a.helped_notes, a.noise_notes),
      ...(cited > 0 ? [m.noiseShare(`${Math.round((a.noise_notes / cited) * 100)}%`)] : []),
    ]
  }
  const said = (x: NotesMark) => (x.pass ? m.pass : m.accepts)(day(x.at), m.kinds[x.kind] ?? x.kind, x.accepted)
  const values = (w: NotesWeek) => [
    m.activeNotes(num(w.active)),
    m.entered(num(w.in)),
    m.left(num(w.out)),
    size(w),
    ...(inChart(w) ? [answers(w), ...totals(w)] : []),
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

  const chart = (name: string, said: ReactNode, columns: Column[], extra: Partial<Parameters<typeof WeekColumns>[0]>) => (
    <>
      <h3>{name}</h3>
      <p className="dash-said">{said}</p>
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

  // the sentences: the two situations by the newest week and the one before,
  // the use by the two newest weeks with the sample
  const point = (w: NotesWeek, value: number | null, n?: number): WeekPoint => ({
    label: day(w.start),
    value,
    n,
    running: running(Date.parse(`${w.start}T00:00:00Z`), until),
  })
  const state = (of: (w: NotesWeek) => number | null) => weekChange(weeks.map((w) => point(w, of(w))), { type: 'state' })
  const used = (of: 'helped_notes' | 'noise_notes', good: 'down' | 'up') =>
    weekChange(
      weeks.filter((w) => inChart(w) && w.answers).map((w) => point(w, (w.answers![of] ?? 0) / w.answers!.cards, w.answers!.cards)),
      { type: 'perCard', good, minSample },
    )
  const useSentence = () => {
    const noise = used('noise_notes', 'down')
    const first = say(noise, (v) => c.noise(perCard(v), Math.round(v * 10) / 10), perCard, { dated: true })
    if (noise.why) return first
    return (
      <>
        {first} {say(used('helped_notes', 'up'), (v) => c.helped(perCard(v)), perCard, { again: true })}
      </>
    )
  }

  // by the colour its side has in the chart above
  const top = (title: string, list: NoteRank[] | undefined, side: 'helped' | 'noise', note?: string) =>
    !!list?.length && (
      <>
        <h3>{title}</h3>
        {note && <p className="muted dash-note">{note}</p>}
        <Bars
          name={title}
          bars={list.map((n) => ({
            key: n.id,
            label: <a href={`#/n/${encodeURIComponent(n.id)}`}>{`${n.id} ${n.title}`}</a>,
            title: n.title,
            value: n[side],
            seg: seg(side),
            text: m.counts(n.helped, n.noise, n.starred),
          }))}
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
          say(state((w) => w.active), (v) => m.activeNotes(num(v)), num, { dated: true }),
          weeks.map((w) => column(w, { total: w.active })),
          { describe: (col) => line(weeks[of(col)]), pick: { at, on: pickAt, label: (col) => line(weeks[of(col)]) } },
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
          say(state((w) => w.chars), (v) => m.chars(num(v)), num, { dated: true }),
          weeks.map((w) => column(w, { total: w.chars ?? 0, empty: w.chars === null })),
          { describe: (col) => `${title(weeks[of(col)])}: ${size(weeks[of(col)])}`, emptyMark: '—' },
        )}
        {since !== '' && counted && (
          <>
            {chart(
              m.use,
              useSentence(),
              weeks.map((w) => {
                const a = inChart(w) ? w.answers : null
                const byRole: Record<string, number> = a ? { helped: (a.helped_notes ?? 0) / a.cards, noise: (a.noise_notes ?? 0) / a.cards } : {}
                // side by side, so the scale is the taller of the two
                return column(w, { total: Math.max(0, ...Object.values(byRole)), byRole, empty: inChart(w) && !a, skip: !inChart(w) })
              }),
              {
                whole: undefined,
                beside: true,
                emptyMark: '—',
                format: perCard,
                describe: (col) => {
                  const w = weeks[of(col)]
                  return `${title(w)}: ${[answers(w), ...totals(w)].join('; ')}`
                },
              },
            )}
            <p className="muted dash-note">
              {m.since(day(since))} {weeks.some((w) => inChart(w) && !w.answers) && m.blank}
            </p>
          </>
        )}
        {top(m.topHelped(day(from), day(until)), history.top_helped, 'helped')}
        {top(m.topNoise(day(from), day(until)), history.top_noise, 'noise', m.noiseMeans)}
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
