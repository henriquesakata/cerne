// The UI's side of domain.BaseCitations (F-0766): plat:N-0136 is never this
// project's N-0136. A name glued to more of a word (the "er:" of Ver:, the "o:"
// of Decisão:) and the reserved words are no base names. Both sides read
// internal/domain/testdata/basecites.json.
export const RESERVED = ['card', 'cerne', 'link', 'tighten', 'wiki']
const WORD = '[\\p{L}\\p{M}\\p{N}-]'
const ESCAPE = '(?:[nrt]|u[0-9a-fA-F]{4})' // of encoded JSON, after its "\"
const NAME_START = `(?:(?<=\\\\${ESCAPE}_*)|(?<!${WORD}_*)(?!(?<=\\\\)${ESCAPE}))`
const NOT_BASE = `(?<!${NAME_START}(?!(?:${RESERVED.join('|')}):)(?:[a-z][a-z0-9-]*:)+)`

// localIds is rx, an id expression run on prose, without the ids of linked
// bases. It needs the u flag: a caller taking only .source gives it too.
export const localIds = (rx: RegExp) => new RegExp(NOT_BASE + rx.source, rx.flags.includes('u') ? rx.flags : rx.flags + 'u')
