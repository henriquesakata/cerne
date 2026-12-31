// The one place the UI formats an instant with a time of day (F-0493).
// Automatic follows the computer — the browser's first usable locale and its
// time zone — and a choice made by hand in Settings overrides each one. The
// interface language (PT/EN) only decides the texts, never the date format;
// the one exception is calendarDay, which spells the month (F-0814).
// A browser language with a region it has no format for (en-BR) takes the
// language of that region instead (pt-BR) (F-0677).
// UTC-pinned dates (Costs, the dashboard windows) do not come through here.

// The 12 or 24 hour clock is not a style: it comes from the locale.
export type InstantStyle =
  | 'short' // day, month, hour, minute
  | 'datetime' // short date and time, the year included
  | 'date' // short date, no time of day (a delivery day)
  | 'time' // hour and minute
  | 'full' // whole date and time, with the zone (titles, the preview)
  | 'calendarDay' // a day with no hour, the month in letters: pass the screen language and UTC

// timeZone undefined = the zone the browser assumes.
export type DatePrefs = { locale: string; timeZone?: string }
// What the person picked, already validated; a missing field is automatic.
export type StoredDatePrefs = { locale?: string; timeZone?: string }

// Next to cerne-lang (i18n.tsx): a viewer's choice, kept in this browser.
export const DATE_LOCALE_KEY = 'cerne-date-locale'
export const TIME_ZONE_KEY = 'cerne-time-zone'

const OPTIONS: Record<InstantStyle, Intl.DateTimeFormatOptions> = {
  short: { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' },
  datetime: { dateStyle: 'short', timeStyle: 'short' },
  date: { dateStyle: 'short' },
  time: { hour: '2-digit', minute: '2-digit' },
  full: {
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    timeZoneName: 'short',
  },
  calendarDay: { day: 'numeric', month: 'short', year: 'numeric' },
}

// The formats the Settings list offers (F-0493 crit. 7): a short, named set,
// not every locale the browser has.
export const DATE_LOCALES = ['pt-BR', 'pt-PT', 'en-US', 'en-GB', 'es-ES', 'es-MX', 'fr-FR', 'de-DE', 'it-IT', 'ja-JP', 'zh-CN']

export function isValidLocale(locale: string): boolean {
  try {
    return Intl.DateTimeFormat.supportedLocalesOf([locale]).length > 0
  } catch {
    return false
  }
}

export function isValidTimeZone(timeZone: string): boolean {
  try {
    new Intl.DateTimeFormat('en', { timeZone })
    return true
  } catch {
    return false
  }
}

// A locale whose region the browser drops when formatting (en-BR formats as
// plain en) is the region's own language and format: en-BR -> pt-BR. No table:
// the browser's CLDR data names the region's language (F-0677). Anything that
// fails or does not keep the region stays as asked.
function regionalLocale(locale: string): string {
  try {
    const asked = new Intl.Locale(locale)
    const region = asked.region
    // What the browser formats a tag as: its own resolved locale, compared by part, never by text.
    const formats = (tag: string) => new Intl.Locale(new Intl.DateTimeFormat(tag).resolvedOptions().locale)
    if (!region || formats(locale).region === region) return locale
    const language = new Intl.Locale('und', { region }).maximize().language
    // Only the language changes: script, region and -u- extensions stay as asked.
    const candidate = new Intl.Locale(locale, { language }).toString()
    const got = formats(candidate)
    return got.language === language && got.region === region ? candidate : locale
  } catch {
    return locale
  }
}

// The computer's locale: the first usable entry of navigator.languages, else
// the interface language (fallback) when the browser gives none that works.
export function detectLocale(fallback: string): string {
  const asked = typeof navigator === 'undefined' ? [] : (navigator.languages ?? [])
  const found = asked.find(isValidLocale)
  return found ? regionalLocale(found) : fallback
}

// The computer's zone; undefined when the browser does not say (the formatter
// then assumes its own).
export function detectTimeZone(): string | undefined {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || undefined
  } catch {
    return undefined
  }
}

// The zones the Settings list offers: every one the browser knows plus UTC
// (the browser's own list leaves it out) and the one in use; a browser that
// cannot list them offers only the detected zone and UTC (crit. 7). complete
// tells the list apart: only a full one is worth grouping by region.
export function listTimeZones(detected?: string, chosen?: string): { zones: string[]; complete: boolean } {
  let known: string[] = []
  try {
    known = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : []
  } catch {
    known = []
  }
  const zones = new Set(known.length > 0 ? known : detected ? [detected] : [])
  zones.add('UTC')
  if (chosen) zones.add(chosen)
  return { zones: [...zones].sort(), complete: known.length > 0 }
}

export function resolvePrefs(stored: StoredDatePrefs, lang: string): DatePrefs {
  return { locale: stored.locale ?? detectLocale(lang), timeZone: stored.timeZone ?? detectTimeZone() }
}

// What localStorage holds, validated: an unknown locale or zone, or a storage
// that throws, reads as automatic.
export function readStored(): StoredDatePrefs {
  const read = (key: string, valid: (v: string) => boolean) => {
    try {
      const v = localStorage.getItem(key)
      return v !== null && valid(v) ? v : undefined
    } catch {
      return undefined
    }
  }
  return {
    locale: read(DATE_LOCALE_KEY, isValidLocale),
    timeZone: read(TIME_ZONE_KEY, isValidTimeZone),
  }
}

// Writes a choice, or clears the key for undefined (back to automatic).
// False when the storage refuses: the caller stays on what it had.
export function writeStored(key: string, value: string | undefined): boolean {
  try {
    if (value === undefined) localStorage.removeItem(key)
    else localStorage.setItem(key, value)
    return true
  } catch {
    return false
  }
}

// One formatter per locale, zone and style: lists format many rows.
const formatters = new Map<string, Intl.DateTimeFormat>()

// '' for an empty or invalid instant: the caller shows nothing.
export function formatInstant(iso: string, style: InstantStyle, prefs: DatePrefs): string {
  const at = new Date(iso)
  if (iso === '' || Number.isNaN(at.getTime())) return ''
  const key = `${prefs.locale}|${prefs.timeZone ?? ''}|${style}`
  let f = formatters.get(key)
  if (!f) {
    f = new Intl.DateTimeFormat(prefs.locale, { ...OPTIONS[style], timeZone: prefs.timeZone })
    formatters.set(key, f)
  }
  return f.format(at)
}
