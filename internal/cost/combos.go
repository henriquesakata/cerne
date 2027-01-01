package cost

// addCombo folds c, spent by role on model at effort, into m (F-0829).
func addCombo(m map[string]map[string]map[string]Counters, role, model, effort string, c Counters) map[string]map[string]map[string]Counters {
	if m == nil {
		m = map[string]map[string]map[string]Counters{}
	}
	m[role] = addModel(m[role], model, effort, c)
	return m
}

// addCombos folds a share's role, model and effort combinations into r.
func (r *Report) addCombos(from map[string]map[string]map[string]Counters) {
	for role, models := range from {
		for model, efforts := range models {
			for effort, c := range efforts {
				r.ByRoleModelEffort = addCombo(r.ByRoleModelEffort, role, model, effort, c)
			}
		}
	}
}
