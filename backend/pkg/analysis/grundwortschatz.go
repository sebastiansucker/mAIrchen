package analysis

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// ExtractGrundwortschatzWords extracts the words from the given
// Grundwortschatz markdown (all of data.GrundwortschatzContent, or just the
// Klasse 1/2 section). Keys are word forms in their own spelling, values the
// head words. Keys keep their case, because in German it tells nouns from
// other words: "Land" is not "landete". Besides the head word, the keys are
// the forms listed in parentheses ("sehen (sieht, sah)", "der Apfel (Äpfel)")
// and regular verb forms ("spielt" for "spielen"), which don't start with the
// head word and would otherwise never match.
func ExtractGrundwortschatzWords(content string) map[string]string {
	gwsDict := make(map[string]string)
	aliases := make(map[string]string)
	generated := make(map[string]string)
	re := regexp.MustCompile(`(?m)^\s*-\s+(?:(?:der|die|das)\s+)?(\S+)(?:[^(]*\(([^)]*)\))?`)

	for _, line := range strings.Split(content, "\n") {
		matches := re.FindStringSubmatch(line)
		if len(matches) < 2 {
			continue
		}
		word := matches[1]
		gwsDict[word] = word
		// "wacht auf, wachte auf; die Freude" -> "wacht", "wachte", "Freude"
		for _, form := range strings.FieldsFunc(matches[2], func(r rune) bool { return r == ',' || r == ';' }) {
			fields := strings.Fields(form)
			if len(fields) > 1 && (fields[0] == "der" || fields[0] == "die" || fields[0] == "das") {
				fields = fields[1:]
			}
			if len(fields) > 0 {
				aliases[fields[0]] = word
			}
		}
		for _, form := range verbForms(word) {
			generated[form] = word
		}
	}

	// Head words win over listed forms of other entries ("die Ampel" vs. a
	// form "Ampel"), listed forms over generated ones.
	for _, forms := range []map[string]string{aliases, generated} {
		for form, word := range forms {
			if _, ok := gwsDict[form]; !ok {
				gwsDict[form] = word
			}
		}
	}

	return gwsDict
}

// verbForms returns the regular present-tense forms of a verb: "spielt",
// "spiele", "spielst" for "spielen", "badet" for "baden". With an inflection
// added they also cover the past tense ("spielte", "badeten"). The list does
// not mark verbs, so other words ending in -en get forms too; those are no
// real words ("morgt") and never occur.
func verbForms(word string) []string {
	if unicode.IsUpper([]rune(word)[0]) {
		return nil
	}
	stem, ok := strings.CutSuffix(word, "en")
	if strings.HasSuffix(word, "ern") || strings.HasSuffix(word, "eln") {
		stem, ok = strings.TrimSuffix(word, "n"), true
	}
	if !ok || stem == "" {
		return nil
	}
	return []string{stem + "t", stem + "e", stem + "st", stem + "et"}
}

// minPrefixMatchLen is the longest Grundwortschatz entry (in runes) that
// only counts on an exact token match, never with an inflection.
const minPrefixMatchLen = 3

// inflections are the endings a text word may add to an entry: "Hunde",
// "kleiner", "spielten". Anything else makes it another word: "Zweig" is not
// "zwei", "Ballon" not "Ball".
var inflections = map[string]bool{}

func init() {
	for _, ending := range strings.Fields("e en er es em n s ern nen t te ten st est et d de den der des dem ere eren erer eres erem ste sten ster stes stem") {
		inflections[ending] = true
	}
}

// sentenceOpeners are followed by a word that is capitalized whatever its kind.
const sentenceOpeners = ".!?:\n\"„“»«‚'"

// FindGrundwortschatzInText finds Grundwortschatz words in the given text. A
// text word counts if it is an entry or an entry plus an inflection ("Hunde"
// for "Hund"); only the longest entry counts ("Finger" is not also "fing").
// Returns a sorted list of head words.
func FindGrundwortschatzInText(text string, gwsDict map[string]string) []string {
	foundWords := make(map[string]bool)

	sentenceStart := true
	var token []rune
	flush := func() {
		if len(token) == 0 {
			return
		}
		if word, ok := matchToken(token, sentenceStart, gwsDict); ok {
			foundWords[word] = true
		}
		token = token[:0]
		sentenceStart = false
	}
	// Tokens are runs of Unicode letters, so umlauts and ß are word characters.
	for _, r := range text {
		if unicode.IsLetter(r) {
			token = append(token, r)
			continue
		}
		flush()
		if strings.ContainsRune(sentenceOpeners, r) {
			sentenceStart = true
		}
	}
	flush()

	result := make([]string, 0, len(foundWords))
	for word := range foundWords {
		result = append(result, word)
	}
	sort.Strings(result)

	return result
}

func matchToken(token []rune, sentenceStart bool, gwsDict map[string]string) (string, bool) {
	for i := len(token); i > 0; i-- {
		exact := i == len(token)
		// Short entries ("Ei", "ab", "wer") must match the whole token,
		// otherwise "Eier", "aber", "werden" count as practiced.
		if !exact && (i <= minPrefixMatchLen || !inflections[string(token[i:])]) {
			continue
		}
		if word, ok := gwsDict[string(token[:i])]; ok {
			return word, true
		}
		// A capitalized token is a noun ("die Macht" is not "macht"), unless
		// it starts a sentence ("Spielte er?") or is a head word ("das Spielen").
		if unicode.IsUpper(token[0]) {
			lower := string(unicode.ToLower(token[0])) + string(token[1:i])
			if word, ok := gwsDict[lower]; ok && (sentenceStart || exact && word == lower) {
				return word, true
			}
		}
	}
	return "", false
}
