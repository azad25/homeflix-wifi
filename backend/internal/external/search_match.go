package external

import (
	"fmt"
	"strings"
	"unicode"
)

// searchMatch matches a search box query word by word, so "avengers endgame"
// finds "Avengers: Endgame" and "spiderman" finds "Spider-Man". Every word
// must appear in the title (or its TMDB name) or in the people; the whole
// query with spaces and punctuation removed may also match the title alone.
// title and people are SQL expressions; the words are passed as arguments.
func searchMatch(q, title, people string) (string, []any) {
	compact := fmt.Sprintf(`replace(replace(replace(replace(replace(replace(replace(lower(%s),' ',''),'-',''),':',''),'.',''),'''',''),',',''),'&','')`, title)
	all := "lower(" + title + "||' '||" + people + ")"
	words := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) > 8 {
		words = words[:8]
	}
	if len(words) == 0 {
		return "instr(" + all + ",lower(?))>0", []any{q}
	}
	parts := make([]string, 0, len(words))
	args := make([]any, 0, 2*len(words)+1)
	for _, w := range words {
		parts = append(parts, "(instr("+all+",?)>0 OR instr("+compact+",?)>0)")
		args = append(args, w, w)
	}
	return "((" + strings.Join(parts, " AND ") + ") OR instr(" + compact + ",?)>0)", append(args, strings.Join(words, ""))
}
