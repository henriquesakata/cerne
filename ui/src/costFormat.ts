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

export const fmtPct = (v: number) => `${Math.round(v * 100)}%`
