// The numbers of #/costs that come from the report's own cards (F-0703): pure
// functions, no DOM.

export const ROLE_ORDER = ['builder', 'critic', 'judge', 'main', 'other', 'unknown']

// roleSeg is a role's colour class: fixed by the role, not by which roles the
// period happens to have. A role the list does not know takes a spare colour.
export function roleSeg(role: string): string {
  if (role === 'unknown') return 'costs-seg-unknown'
  const i = ROLE_ORDER.indexOf(role)
  return `costs-seg-${i < 0 ? 6 : i + 1}`
}
