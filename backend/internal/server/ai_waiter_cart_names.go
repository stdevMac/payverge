package server

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxWaiterNamedCartItems  = 8
	maxWaiterCartQuantity    = 20
	maxWaiterUnclearNameSize = 60
)

var waiterCartSentence = regexp.MustCompile(`[^.;!?\n]+[.;!?\n]*`)

// waiterCartCounts are the articles and numbers that open a dish in a cart
// request ("a burger", "dos cokes"), with the quantity they stand for.
var waiterCartCounts = map[string]int{
	"a": 1, "an": 1, "the": 1, "some": 1, "another": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5,
	"six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"un": 1, "una": 1, "uno": 1, "unos": 1, "unas": 1, "el": 1, "la": 1, "los": 1, "las": 1, "otro": 1, "otra": 1,
	"dos": 2, "tres": 3, "cuatro": 4, "cinco": 5, "seis": 6, "siete": 7, "ocho": 8, "nueve": 9, "diez": 10,
}

// waiterCartLinkWords keep the article after them in the same dish or phrase:
// "malbec by the glass", "to the order", "para la mesa".
var waiterCartLinkWords = []string{
	"to", "for", "in", "on", "at", "by", "of", "from", "table", "room", "para", "al", "en", "de", "por", "sobre", "mesa",
}

// waiterCartNotDishes start phrases with an article that name no dish.
var waiterCartNotDishes = []string{
	"bit", "lot", "little", "couple", "few", "moment", "minute", "second", "table", "cart", "order", "bill", "menu", "please", "favor",
	"poco", "momento", "minuto", "segundo", "mesa", "carrito", "pedido", "cuenta", "vez",
}

func waiterCartCount(token string) (int, bool) {
	if count, ok := waiterCartCounts[token]; ok {
		return count, true
	}
	count, err := strconv.Atoi(token)
	return count, err == nil
}

// waiterCartNamedSelections picks the dishes a cart request names, each with its
// quantity. They go into the cart without a second question, so a name has to
// point at one dish: "a malbec" matches the glass and the bottle, and "a chicken
// burger" also matches Chicken Wings. The clear dishes are returned, and
// notAdded says which names were unclear and which dishes are sold out.
func waiterCartNamedSelections(locale, userMessage string, snapshot WaiterMenuSnapshot, copy waiterV2Copy) (selections []waiterTrustedSelection, notAdded []string) {
	seen := make(map[WaiterMenuEntityKey]struct{})
	add := func(entity WaiterMenuEntity, quantity int) {
		key := WaiterMenuEntityKey{Type: entity.Type, ID: entity.ID}
		if _, repeated := seen[key]; repeated {
			return
		}
		seen[key] = struct{}{}
		orderable, ok := snapshot.OrderableByKey[key]
		if ok && representableWaiterEntityIdentity(orderable) && len(selections) < maxWaiterNamedCartItems {
			selections = append(selections, waiterTrustedSelection{entity: cloneWaiterMenuEntity(orderable), quantity: quantity})
			return
		}
		if !entity.Available {
			notAdded = append(notAdded, waiterEntityLine(entity, copy))
			return
		}
		notAdded = append(notAdded, waiterUnclearDishAnswer(locale, safeWaiterPresentation(entity.DisplayName)))
	}
	for _, named := range waiterCartNames(locale, waiterCartRequestText(locale, userMessage, snapshot), snapshot) {
		if named.unclear != "" {
			notAdded = append(notAdded, waiterUnclearDishAnswer(locale, named.unclear))
			continue
		}
		for _, entity := range named.entities {
			add(entity, named.quantity)
		}
	}
	if len(selections) == 0 {
		if whole := waiterDistinctlyNamedEntities(snapshot, userMessage, snapshot.MatchEntitiesInText(userMessage)); len(whole) == 1 {
			notAdded = nil
			clear(seen)
			add(whole[0], 1)
		}
	}
	return selections, notAdded
}

// waiterCartRequestText is the message without the questions in it, so "how much
// is the burger? Add a coke" orders the coke only. When the rest names no dish
// ("how much is the burger? Add one") the whole message counts. Clauses are
// separated by "|".
func waiterCartRequestText(locale, userMessage string, snapshot WaiterMenuSnapshot) string {
	var all, kept []string
	for _, sentence := range waiterCartSentence.FindAllString(userMessage, -1) {
		clauses := strings.FieldsFunc(sentence, func(r rune) bool { return strings.ContainsRune(waiterClauseBreaks, r) })
		asks := strings.Contains(sentence, "?") && !slices.ContainsFunc(clauses, func(clause string) bool {
			return waiterCartCommandClause(locale, normalizeWaiterSearchText(clause))
		})
		for _, clause := range clauses {
			clause = normalizeWaiterSearchText(clause)
			all = append(all, clause)
			if !asks && !waiterQuestionClause(locale, clause) {
				kept = append(kept, clause)
			}
		}
	}
	if text := strings.Join(kept, " | "); len(snapshot.MatchEntitiesInText(waiterMenuNumber(text, snapshot))) > 0 {
		return text
	}
	return strings.Join(all, " | ")
}

// waiterMenuNumber writes each word the menu does not use in the number the menu
// does use, so "2 burgers" finds Burger and "a taco" finds Tacos. Tokens keep
// their positions.
func waiterMenuNumber(text string, snapshot WaiterMenuSnapshot) string {
	if text == "" {
		return ""
	}
	words := make(map[string]struct{})
	index := func(name string) {
		for _, word := range strings.Fields(normalizeWaiterSearchText(name)) {
			words[word] = struct{}{}
		}
	}
	for _, entity := range snapshot.Entities {
		index(entity.DisplayName)
		for _, alias := range snapshot.sourceNamesByKey[WaiterMenuEntityKey{Type: entity.Type, ID: entity.ID}] {
			index(alias)
		}
	}
	tokens := strings.Fields(text)
	for i, token := range tokens {
		if _, known := words[token]; known || len([]rune(token)) < 4 {
			continue
		}
		for _, other := range []string{strings.TrimSuffix(token, "s"), strings.TrimSuffix(token, "es"), strings.TrimSuffix(token, "ies") + "y", token + "s"} {
			if _, known := words[other]; known {
				tokens[i] = other
				break
			}
		}
	}
	return strings.Join(tokens, " ")
}

type waiterCartName struct {
	entities []WaiterMenuEntity
	quantity int
	unclear  string
}

// waiterCartNames cuts a cart request into the dishes it lists and resolves each
// part on its own.
func waiterCartNames(locale, text string, snapshot WaiterMenuSnapshot) []waiterCartName {
	typed := strings.Fields(text)
	tokens := strings.Fields(waiterMenuNumber(text, snapshot))
	// A part can only name dishes the whole request names, so the parts are not
	// checked against the full menu again.
	snapshot.Entities = snapshot.MatchEntitiesInText(strings.Join(tokens, " "))

	// A name such as "Mac and Cheese" or "7 Up" must not be cut.
	inName, glued := make([]bool, len(tokens)), make([]bool, len(tokens))
	for _, phrase := range waiterMentionedPhrases(strings.Join(tokens, " "), snapshot) {
		for at := 0; at+len(phrase) <= len(tokens); at++ {
			if slices.Equal(tokens[at:at+len(phrase)], phrase) && !slices.Contains(inName[at:at+len(phrase)], true) {
				for k := range phrase {
					inName[at+k], glued[at+k] = true, k > 0
				}
			}
		}
	}

	var names []waiterCartName
	start := 0
	flush := func(end int, beforeVerb bool) {
		if start < end {
			name, ok := waiterResolveCartName(locale, typed[start:end], tokens[start:end], inName[start:end], snapshot)
			// "when you get a chance, add ...": only a dish counts before the verb.
			if ok && (!beforeVerb || name.unclear == "") {
				names = append(names, name)
			}
		}
	}
	for i, token := range tokens {
		if glued[i] {
			continue
		}
		verb := !inName[i] && (slices.Contains([]string{"add", "put", "order", "pedir"}, token) || waiterSpanishAddVerb(token))
		if verb || token == "|" || (!inName[i] && slices.Contains([]string{"and", "y", "e", "plus"}, token)) {
			flush(i, verb)
			start = i + 1
			continue
		}
		if _, counts := waiterCartCount(token); counts && i > start {
			if _, afterCount := waiterCartCount(tokens[i-1]); !afterCount && !slices.Contains(waiterCartLinkWords, tokens[i-1]) {
				flush(i, false)
				start = i
			}
		}
	}
	flush(len(tokens), false)
	return names
}

// waiterMentionedPhrases returns the menu names found in text, longest first.
func waiterMentionedPhrases(text string, snapshot WaiterMenuSnapshot) [][]string {
	padded := waiterPaddedSearchText(text)
	var phrases [][]string
	for _, entity := range snapshot.MatchEntitiesInText(text) {
		phrases = append(phrases, strings.Fields(waiterMatchedNamePhrase(snapshot, padded, entity)))
	}
	slices.SortStableFunc(phrases, func(a, b []string) int { return len(b) - len(a) })
	return phrases
}

func waiterResolveCartName(locale string, typed, tokens []string, inName []bool, snapshot WaiterMenuSnapshot) (waiterCartName, bool) {
	quantity, lead, countable := 1, 0, false
	for lead < len(tokens) && !inName[lead] {
		count, ok := waiterCartCount(tokens[lead])
		if !ok {
			break
		}
		if count != 1 {
			quantity = count
		}
		countable = countable || !slices.Contains([]string{"the", "el", "la", "los", "las"}, tokens[lead])
		lead++
	}
	body := strings.Join(tokens[lead:], " ")
	unclearFrom := lead
	if first := slices.Index(inName, true); lead == 0 && first > 0 {
		unclearFrom = first // leave out "add" and other words before the name
	}
	unclear := waiterCartName{unclear: waiterUnclearName(typed[unclearFrom:])}

	matched := waiterDistinctlyNamedEntities(snapshot, body, snapshot.MatchEntitiesInText(body))
	if len(matched) == 0 {
		return unclear, countable && unclear.unclear != "" && !slices.Contains(waiterCartNotDishes, tokens[lead])
	}
	if quantity < 1 || quantity > maxWaiterCartQuantity {
		return unclear, true
	}

	padded := waiterPaddedSearchText(body)
	fullNames := make(map[string]int, len(matched))
	for _, entity := range matched {
		fullNames[normalizeWaiterSearchText(entity.DisplayName)]++
	}
	var entities []WaiterMenuEntity
	partial := ""
	for _, entity := range matched {
		phrase := waiterMatchedNamePhrase(snapshot, padded, entity)
		if phrase != normalizeWaiterSearchText(entity.DisplayName) {
			if fullNames[phrase] > 0 {
				continue // "a burger" is the dish called Burger, not Cheese Burger
			}
			partial = phrase
		} else if fullNames[phrase] > 1 {
			return unclear, true
		}
		entities = append(entities, entity)
	}
	if partial != "" {
		if len(entities) > 1 {
			return unclear, true
		}
		// "a burger and cheese" does not ask for a Cheese Burger. A short name
		// counts after an article or number, or when it is the dish's main word.
		name := normalizeWaiterSearchText(entities[0].DisplayName)
		mainWord := strings.HasPrefix(name, partial+" ")
		if locale == "en" {
			mainWord = strings.HasSuffix(name, " "+partial)
		}
		if lead == 0 && !strings.Contains(partial, " ") && !mainWord {
			return unclear, true
		}
	}
	if len(entities) > 1 {
		quantity = 1
	}
	return waiterCartName{entities: entities, quantity: quantity}, true
}

// waiterUnclearName is the guest's own wording for a dish we could not place.
// The words are normalized to letters and digits, so they carry no markup.
func waiterUnclearName(words []string) string {
	for len(words) > 0 && slices.Contains([]string{"please", "favor", "por", "too", "thanks", "gracias"}, words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	name := []rune(strings.Join(words, " "))
	if len(name) > maxWaiterUnclearNameSize {
		name = name[:maxWaiterUnclearNameSize]
	}
	return strings.TrimSpace(string(name))
}

// waiterUnclearDishAnswer exists in the languages cart requests are read in.
func waiterUnclearDishAnswer(locale, name string) string {
	switch locale {
	case "es":
		return "No sé a qué te refieres con «" + name + "». Puedes elegirlo en el menú."
	case "es-AR":
		return "No sé a qué te referís con «" + name + "». Podés elegirlo en el menú."
	default:
		return "I'm not sure what you mean by \"" + name + "\". You can pick it from the menu."
	}
}
