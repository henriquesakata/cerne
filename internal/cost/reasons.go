package cost

// The reasons of the automatic cost bookkeeping writes to a result (the
// `cost` command family): one source for the writers and for the process
// panel, which does not count them as rework (F-0690).
const (
	ReasonStamp          = "cost stamp (F-0309)"
	ReasonRolesBackfill  = "cost roles backfill (F-0396)"
	ReasonEffortBackfill = "cost effort backfill (F-0448)"
)

// BookkeepingReason reports whether reason names an automatic cost write.
func BookkeepingReason(reason string) bool {
	return reason == ReasonStamp || reason == ReasonRolesBackfill || reason == ReasonEffortBackfill
}
