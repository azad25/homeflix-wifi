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

// genreAliases lists other spellings of a genre name. Library genres use
// TMDB's movie names ("Science Fiction"), TMDB series use combined names
// ("Sci-Fi & Fantasy", "Action & Adventure") and ISP providers their own.
var genreAliases = map[string][]string{
	"science fiction":    {"science fiction", "sci-fi", "sci fi", "scifi"},
	"sci-fi":             {"science fiction", "sci-fi", "sci fi", "scifi"},
	"sci-fi & fantasy":   {"science fiction", "sci-fi", "sci fi", "scifi", "fantasy"},
	"action & adventure": {"action", "adventure"},
	"war & politics":     {"war", "politic"},
	"animation":          {"animation", "animated", "anime", "cartoon"},
	"documentary":        {"documentar"},
	"romance":            {"romance", "romantic"},
	"comedy":             {"comedy", "comedies"},
	"thriller":           {"thriller", "suspense"},
	"kids":               {"kids", "children"},
	"family":             {"family", "kids"},
	"musical":            {"musical", "music"},
}

// genreMatch returns a WHERE clause matching any spelling of genre in field.
func genreMatch(genre, field string) (string, []any) {
	g := strings.ToLower(strings.TrimSpace(genre))
	terms := genreAliases[g]
	if len(terms) == 0 {
		terms = []string{g}
	}
	parts := make([]string, len(terms))
	args := make([]any, len(terms))
	for i, t := range terms {
		parts[i] = "instr(lower(" + field + "),?)>0"
		args[i] = t
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}
