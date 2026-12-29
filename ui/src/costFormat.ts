// Formatadores da tela de custos, compartilhados pelas abas Features e Trabalhos.

// fmtTok: tokens ponderados, compactos (1,2 mi / 1.2M).
export const fmtTok = (v: number, lang: string) =>
  new Intl.NumberFormat(lang, { notation: 'compact', maximumFractionDigits: 1 }).format(v)

// fmtDur: segundos como "1h 12min" / "45min" / "30s" — a mesma forma do CLI e do carimbo.
export const fmtDur = (sec: number) => {
  if (sec < 60) return `${sec}s`
  const m = Math.floor((sec + 30) / 60)
  if (m < 60) return `${m}min`
  return m % 60 === 0 ? `${m / 60}h` : `${Math.floor(m / 60)}h ${m % 60}min`
}

// fmtMs: how long a command took (F-0781). Under an hour it keeps the seconds
// fmtDur rounds off: 71s and 95s are what the table is there to tell apart.
export function fmtMs(ms: number, lang: string): string {
  if (ms < 1000) return `${ms}ms`
  if (ms < 59_950) return `${new Intl.NumberFormat(lang, { maximumFractionDigits: 1 }).format(ms / 1000)}s`
  const sec = Math.round(ms / 1000)
  if (sec >= 3600 || sec % 60 === 0) return fmtDur(sec)
  return `${Math.floor(sec / 60)}min ${sec % 60}s`
}

export const fmtPct = (v: number) => `${Math.round(v * 100)}%`
// fmtShare: a small part is not nothing.
export const fmtShare = (v: number) => (v > 0 && v < 0.005 ? '<1%' : fmtPct(v))

// fmtTimes: how many times another value; far below it is not zero times.
export const fmtTimes = (v: number, lang: string) => {
  const f = (x: number) => new Intl.NumberFormat(lang, { maximumFractionDigits: 1 }).format(x)
  return v > 0 && v < 0.05 ? `<${f(0.1)}` : f(v)
}

// "—" when nothing went in: no rate, never 0% (F-0686).
export const fmtRate = (v: number | null | undefined) => (v == null ? '—' : fmtPct(v))

// fmtBytes: o volume devolvido, na unidade que o torna legível.
export function fmtBytes(n: number, lang: string): string {
  const f = (v: number) => new Intl.NumberFormat(lang, { maximumFractionDigits: 1 }).format(v)
  // ponytail: 1000 como corte, não 1024 — "1.008 B" se lê como um número com decimais
  return n < 1000 ? `${f(n)} B` : n < 1000 * 1024 ? `${f(n / 1024)} KB` : `${f(n / (1024 * 1024))} MB`
}

// fmtSpan: a duration in the unit that reads (F-0708): min, h from an hour, d
// from two days; anything above zero is never "0".
export function fmtSpan(sec: number, lang: string): string {
  const f = (v: number) => new Intl.NumberFormat(lang, { maximumFractionDigits: 1 }).format(v)
  if (sec > 0 && sec < 60) return '<1 min'
  if (sec < 3600) return `${f(Math.round(sec / 60))} min`
  return sec < 48 * 3600 ? `${f(sec / 3600)} h` : `${f(sec / 86400)} d`
}
