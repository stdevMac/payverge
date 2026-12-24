package server

import (
	"regexp"
	"slices"
	"strings"

	"github.com/stdevmac/payverge/backend/internal/services"
)

// Issue 942: guests state an allergy by NAMING the allergen — "soy alérgico al
// maní", "tengo intolerancia a la lactosa", "I have a peanut allergy" — but
// services.DetectDietaryTags only recognizes the avoidance phrasing ("sin
// maní", "lactose free"). With no dietary tag the deterministic finalizer had
// nothing to filter on, so the guest got either the refuse-all allergen hedge
// or a plain catalog list with no safety notice at all.
//
// This maps a named allergen onto the canonical dietary tag the snapshot can
// already filter on, so the same reviewed machinery (RecommendableEntities'
// allergen-exclusion fallback, the avoid-dish walk-through, the staff
// disclaimer) answers a stated allergy.
//
// Deliberately conservative in two ways:
//   - An avoidance marker is REQUIRED, so "¿tienen algo con maní?" is not read
//     as an allergy.
//   - Only allergens with a dietary tag are mapped. Sesame, egg, fish and the
//     rest have no snapshot-level "free of" signal, so those keep the refusal
//     rather than getting a guess dressed up as a safe answer.
var waiterAllergenAvoidanceTagOrder = []string{"gluten-free", "dairy-free", "nut-free"}

// waiterAvoidanceMarkers are allergy / intolerance / avoidance stems. They are
// matched as plain substrings (not whole tokens) so inflections are covered
// ("alergia", "alérgico", "allergic", "intolerante"), and the list is applied
// regardless of locale: these stems do not collide across languages, and this
// is only ever consulted on a message that already reads as an allergen ask.
var waiterAvoidanceMarkers = []string{
	"allerg", "alerg", "alérg", "alerj",
	"intoleran", "intoler", "unverträg", "unvertrag", "nietoleran", "непереносим",
	"avoid", "evitar", "éviter", "eviter", "vermeiden", "undgå", "unngå", "undvika", "unikać", "избегать",
	"can't have", "cant have", "cannot have", "can't eat", "cant eat", "no puedo comer", "no puedo tomar",
	"حساسية", "एलर्जी", "アレル", "알레르", "แพ้", "dị ứng", "过敏", "不耐",
}

// waiterAllergenAvoidanceNouns supplements services.DietaryTagAvoidedAllergens
// with the words guests actually type. That table is written for matching a
// dish's stored allergen chips, so it misses plurals and the specific tree nuts
// ("nueces" is there, "nuez" is not). Nouns match as whole tokens so "nut"
// cannot fire inside "minuto".
var waiterAllergenAvoidanceNouns = map[string][]string{
	"dairy-free": {"lactosa", "lacteos", "lácteos", "queso", "cheese"},
	"nut-free": {
		"nuez", "nueces", "nuts", "frutos secos", "frutas secas", "manies", "manís",
		"cacahuetes", "cacahuates", "almendra", "almendras", "avellana", "avellanas",
		"pistacho", "pistachos", "anacardo", "anacardos", "castaña", "castañas",
		"peanuts", "almond", "almonds", "cashew", "cashews", "hazelnut", "hazelnuts",
		"pistachio", "pistachios", "walnut", "walnuts", "tree nuts",
	},
}

// waiterMessageStatesAvoidance reports whether the guest framed the message as
// an allergy, intolerance or avoidance rather than a request FOR the ingredient.
func waiterMessageStatesAvoidance(userMessage string) bool {
	lower := strings.ToLower(userMessage)
	if strings.TrimSpace(lower) == "" {
		return false
	}
	for _, marker := range waiterAvoidanceMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// waiterAllergenAvoidanceTags returns the canonical dietary tags implied by the
// allergens a guest named. Empty when the message states no avoidance, or names
// only allergens the snapshot cannot filter on.
func waiterAllergenAvoidanceTags(userMessage string) []string {
	if !waiterMessageStatesAvoidance(userMessage) {
		return nil
	}
	tags := make([]string, 0, len(waiterAllergenAvoidanceTagOrder))
	for _, tag := range waiterAllergenAvoidanceTagOrder {
		nouns := append(append([]string(nil), services.DietaryTagAvoidedAllergens(tag)...), waiterAllergenAvoidanceNouns[tag]...)
		if containsAnyWaiterPhrase(userMessage, nouns) {
			tags = append(tags, tag)
		}
	}
	if len(tags) == 0 {
		return nil
	}
	return tags
}

// waiterUntaggedAllergenIDs are the menu allergens no dietary tag stands for.
var waiterUntaggedAllergenIDs = []string{
	"celery", "crustaceans", "eggs", "fish", "lupin", "mollusc", "mustard", "sesame", "so2", "soya",
}

// waiterUntaggedAllergenNouns are other words guests use for them, and foods
// people are often allergic to that the menu does not record at all.
var waiterUntaggedAllergenNouns = []string{
	"shellfish", "seafood", "crustacean", "prawn", "prawns", "shrimp", "shrimps", "crab", "crabs", "lobster", "lobsters", "crayfish",
	"molluscs", "mollusk", "mollusks", "mussel", "mussels", "oyster", "oysters", "clam", "clams", "scallop", "scallops", "squid", "octopus",
	"egg", "salmon", "tuna", "cod", "anchovy", "anchovies", "soja", "soybean", "soybeans", "tofu", "sulfite", "sulfites", "sulphite", "sulphites",
	"kiwi", "banana", "bananas", "strawberry", "strawberries", "avocado", "mango", "pineapple", "peach", "peaches", "coconut",
	"tomato", "tomatoes", "garlic", "onion", "onions", "mushroom", "mushrooms", "corn", "lentils", "chickpeas",
	"marisco", "mariscos", "crustaceo", "crustaceos", "crustáceo", "camaron", "camarón", "camarones", "gamba", "gambas", "langostino", "langostinos",
	"cangrejo", "langosta", "molusco", "mejillon", "mejillón", "mejillones", "almeja", "almejas", "ostras", "calamar", "calamares", "pulpo",
	"huevo", "pescados", "salmon", "salmón", "atun", "atún", "anchoa", "anchoas", "soya", "sesamo", "ajonjoli", "ajonjolí", "sulfito", "sulfitos",
	"banano", "plátano", "platano", "fresa", "fresas", "frutilla", "frutillas", "palta", "aguacate", "piña", "ananá", "durazno", "coco",
	"tomate", "tomates", "ajo", "cebolla", "cebollas", "hongos", "champiñones", "maiz", "maíz", "choclo", "lentejas", "garbanzos",
	"fruits de mer", "crevette", "crevettes", "oeuf", "oeufs", "œuf", "meeresfrüchte", "garnelen", "eiern", "frutti di mare", "gamberi", "uovo",
	"frutos do mar", "camarão", "ovo", "garnalen", "rejer", "reker", "räkor", "krewetki", "jajko", "jajka", "ryby",
	"морепродукты", "морепродуктам", "креветки", "яйцо", "яйца", "рыбу", "рыбе", "karides", "deniz ürünleri",
	"مأكولات بحرية", "جمبري", "अंडा", "झींगा", "エビ", "えび", "海老", "カニ", "새우", "계란", "꽃게", "แพ้งา", "และงา", "เมล็ดงา", "กุ้ง", "อาหารทะเล", "tôm", "cua", "hải sản", "虾", "蟹", "海鲜", "鸡蛋", "鱼",
}

// waiterEnglishAllergyWords tell the English "soy" from the Spanish "I am".
var waiterEnglishAllergyWords = []string{"allergic", "allergy", "allergies", "avoid", "intolerant", "intolerance", "can t", "cannot", "cant"}

// waiterUnspacedScript matches text written without spaces between words, or
// with particles attached to them, where a name is found inside a longer run.
var waiterUnspacedScript = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}\p{Thai}\p{Hangul}\p{Arabic}]`)

// waiterNamesUntaggedAllergen reports whether the message names an allergen the
// menu has no "free of" tag for.
func waiterNamesUntaggedAllergen(locale, userMessage string) bool {
	if containsAnyWaiterPhrase(userMessage, waiterUntaggedAllergenNouns) ||
		(containsWaiterPhrase(userMessage, "soy") && containsAnyWaiterPhrase(userMessage, waiterEnglishAllergyWords)) {
		return true
	}
	inside := func(name string) bool {
		return waiterUnspacedScript.MatchString(name) && strings.Contains(userMessage, name)
	}
	for labelLocale, labels := range waiterAllergenLabelsByLocale {
		for _, id := range waiterUntaggedAllergenIDs {
			label := labels[id]
			// A short name is another word elsewhere: "vis" is fish in Dutch and
			// "show" in Norwegian. Thai "งา" (sesame) sits inside common words.
			if label == "งา" || (len([]rune(label)) <= 3 && labelLocale != locale && !waiterUnspacedScript.MatchString(label)) {
				continue
			}
			if containsWaiterPhrase(userMessage, label) || inside(label) {
				return true
			}
		}
	}
	return slices.ContainsFunc(waiterUntaggedAllergenNouns, inside)
}

// waiterUnfilterableAllergy reports a stated allergy the menu data cannot filter
// on ("allergic to shellfish"). One such allergen is enough: a nut-free dish is
// no answer to "allergic to nuts and shellfish".
func waiterUnfilterableAllergy(locale, userMessage string) bool {
	return waiterMessageStatesAvoidance(userMessage) &&
		(!services.DietaryAskAvoidsAllergens(waiterDietaryTags(locale, userMessage)) || waiterNamesUntaggedAllergen(locale, userMessage))
}

// waiterDietaryTags is the dietary constraint set a finalizer filters on: the
// tags the guest asked for by name ("sin gluten", "vegetariano") plus the tags
// implied by an allergen they stated ("soy alérgico al maní").
func waiterDietaryTags(locale, userMessage string) []string {
	tags := services.DetectDietaryTags(locale, userMessage)
	seen := make(map[string]struct{}, len(tags)+len(waiterAllergenAvoidanceTagOrder))
	for _, tag := range tags {
		seen[tag] = struct{}{}
	}
	for _, tag := range waiterAllergenAvoidanceTags(userMessage) {
		if _, exists := seen[tag]; exists {
			continue
		}
		seen[tag] = struct{}{}
		tags = append(tags, tag)
	}
	return tags
}
