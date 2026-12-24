import type { DreamProposal, DreamQueue } from './api'

// queueOf is the answer of GET /api/dream/proposals in a test: the open ones,
// and how many were decided (F-0738).
export const queueOf = (proposals: DreamProposal[], accepted = 0, rejected = 0): DreamQueue => ({ proposals, accepted, rejected })
