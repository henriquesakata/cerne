// The UI's side of domain.BaseCitations (F-0766): plat:N-0136 is never this
// project's N-0136. A name glued to more of a word (the "er:" of Ver:) and the
// reserved wiki: and cerne: are no base names.
const NOT_BASE = '(?<!(?<![A-Za-z0-9-])(?!(?:wiki|cerne):)[a-z][a-z0-9-]*:)'

// localIds is rx, an id expression run on prose, without the ids of linked bases.
export const localIds = (rx: RegExp) => new RegExp(NOT_BASE + rx.source, rx.flags)
