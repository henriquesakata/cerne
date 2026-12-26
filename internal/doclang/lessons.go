package doclang

// LessonsText is what cerne writes itself on the lessons page of a component
// (F-0752): the title, the four headings, in order, and an empty part.
type LessonsText struct {
	Title string // before the component
	Parts [4]string
	None  string
}

var lessonsText = map[Lang]LessonsText{
	PT: {"Lições de ", [4]string{"O que costuma dar errado", "O que funcionou", "O que foi tentado e abandonado", "O que ainda não se sabe"}, "Nada registrado."},
	EN: {"Lessons of ", [4]string{"What tends to go wrong", "What worked", "What was tried and abandoned", "What is not known yet"}, "Nothing recorded."},
}

// Lessons is the fixed text of a lessons page in l.
func Lessons(l Lang) LessonsText { return lessonsText[l] }
