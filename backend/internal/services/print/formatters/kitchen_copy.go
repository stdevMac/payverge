package formatters

import "strings"

// The menu stores allergens as ids, and guest checkout stores its order notes
// in English. Both are shown in the venue's language on the kitchen screen by
// frontend/src/utils/allergenLabel.ts and kitchenTicketCopy.ts. This is their
// Go mirror for paper tickets. Keep the two in step.

var allergenLabelsES = map[string]string{
	"celery":      "Apio",
	"crustaceans": "Crustáceos",
	"dairy":       "Lácteos",
	"eggs":        "Huevos",
	"fish":        "Pescado",
	"gluten":      "Gluten",
	"lupin":       "Altramuces",
	"mollusc":     "Moluscos",
	"mustard":     "Mostaza",
	"peanut":      "Cacahuetes",
	"sesame":      "Sésamo",
	"so2":         "Dióxido de azufre",
	"soya":        "Soja",
	"treenuts":    "Frutos de cáscara",
}

var allergenLabels = map[printLang]map[string]string{
	printLangEN: {
		"celery":      "Celery",
		"crustaceans": "Crustaceans",
		"dairy":       "Dairy",
		"eggs":        "Eggs",
		"fish":        "Fish",
		"gluten":      "Gluten",
		"lupin":       "Lupin",
		"mollusc":     "Mollusc",
		"mustard":     "Mustard",
		"peanut":      "Peanut",
		"sesame":      "Sesame",
		"so2":         "Sulphur Dioxide",
		"soya":        "Soya",
		"treenuts":    "Tree Nuts",
	},
	printLangES:   allergenLabelsES,
	printLangESAR: allergenLabelsES,
}

// AllergenLabels returns the printed names of menu allergen ids. A value
// outside the catalog prints as stored: a warning must never disappear.
func AllergenLabels(language string, ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	labels := allergenLabels[resolvePrintLang(language)]
	out := make([]string, len(ids))
	for i, id := range ids {
		if label, ok := labels[strings.ToLower(strings.TrimSpace(id))]; ok {
			out[i] = label
		} else {
			out[i] = id
		}
	}
	return out
}

// missingChoicePrefix is services.MissingChoicePrefix, which this package
// cannot import.
const missingChoicePrefix = "Not chosen: "

// LocalizeItemNote translates the note guest checkout writes on a bundle dish
// that was ordered without a required option.
func LocalizeItemNote(language, note string) string {
	options, automatic := strings.CutPrefix(note, missingChoicePrefix)
	lang := resolvePrintLang(language)
	if !automatic || (lang != printLangES && lang != printLangESAR) {
		return note
	}
	return "Sin elegir: " + options
}

type orderNoteCopy struct {
	additionalItems, initialOrder, table, counter string
}

var orderNoteCopyES = orderNoteCopy{"Artículos adicionales", "Pedido inicial", "Mesa", "Barra"}

var orderNoteCopies = map[printLang]orderNoteCopy{
	printLangES:   orderNoteCopyES,
	printLangESAR: orderNoteCopyES,
}

// LocalizeOrderNote translates the note guest checkout writes by itself
// ("Table 1 - Additional Items"). Table names that were changed by the venue
// and everything a person typed print as stored.
func LocalizeOrderNote(language, note string) string {
	words, ok := orderNoteCopies[resolvePrintLang(language)]
	if !ok {
		return note // stored in English
	}
	trimmed := strings.TrimSpace(note)
	for _, chrome := range []struct{ suffix, label string }{
		{" - Additional Items", words.additionalItems},
		{" - Initial Order", words.initialOrder},
	} {
		cut := len(trimmed) - len(chrome.suffix)
		if cut <= 0 || !strings.EqualFold(trimmed[cut:], chrome.suffix) {
			continue
		}
		place := trimmed[:cut]
		if seed := englishSeedRe.FindStringSubmatch(strings.TrimSpace(place)); seed != nil {
			word := words.table
			if strings.EqualFold(seed[1], "counter") {
				word = words.counter
			}
			place = word + " " + seed[2]
		}
		return place + " - " + chrome.label
	}
	return note
}
