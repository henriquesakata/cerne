package doclang

// DreamWorkTitle is the title of the work a dreaming pass opens for itself
// (F-0731), over the notes or over the sessions.
func DreamWorkTitle(l Lang, notes bool) string {
	t := map[Lang][2]string{
		PT: {"Dreaming: passada pelas sessões", "Dreaming: revisão das notas"},
		EN: {"Dreaming: pass over the sessions", "Dreaming: review of the notes"},
	}[l]
	if notes {
		return t[1]
	}
	return t[0]
}
