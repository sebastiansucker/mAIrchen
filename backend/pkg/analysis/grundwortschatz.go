package analysis

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// ExtractGrundwortschatzWords extracts the words from the given
// Grundwortschatz markdown (all of data.GrundwortschatzContent, or just the
// Klasse 1/2 section). Returns a map where keys are lowercase words and
// values are the correctly capitalized head words. Word forms listed in
// parentheses ("sehen (sieht, sah)", "der Apfel (Äpfel)") are added as extra
// keys pointing to their head word, because conjugated or umlauted forms
// don't start with the head word and would otherwise never match.
func ExtractGrundwortschatzWords(content string) map[string]string {
	gwsDict := make(map[string]string)
	aliases := make(map[string]string)
	re := regexp.MustCompile(`(?m)^\s*-\s+(?:(?:der|die|das)\s+)?(\S+)(?:[^(]*\(([^)]*)\))?`)

	for _, line := range strings.Split(content, "\n") {
		matches := re.FindStringSubmatch(line)
		if len(matches) < 2 {
			continue
		}
		word := matches[1]
		gwsDict[strings.ToLower(word)] = word
		// "wacht auf, wachte auf; die Freude" -> "wacht", "wachte", "Freude"
		for _, form := range strings.FieldsFunc(matches[2], func(r rune) bool { return r == ',' || r == ';' }) {
			fields := strings.Fields(form)
			if len(fields) > 1 && (fields[0] == "der" || fields[0] == "die" || fields[0] == "das") {
				fields = fields[1:]
			}
			if len(fields) > 0 {
				aliases[strings.ToLower(fields[0])] = word
			}
		}
	}

	// Head words win over forms of other entries ("die Ampel" vs. a form "Ampel").
	for alias, word := range aliases {
		if _, ok := gwsDict[alias]; !ok {
			gwsDict[alias] = word
		}
	}

	return gwsDict
}

// minPrefixMatchLen is the longest Grundwortschatz entry (in runes) that
// only counts on an exact token match, never as a prefix.
const minPrefixMatchLen = 3

// FindGrundwortschatzInText finds Grundwortschatz words in the given text.
// A text word counts as a match if it starts with a Grundwortschatz word
// (e.g. "Hunde" matches the dictionary entry "hund"). For each token, this
// looks up successive prefixes directly in gwsDict instead of comparing the
// token against every dictionary entry, so cost scales with token length
// rather than dictionary size.
// Returns a sorted list of words with correct capitalization
func FindGrundwortschatzInText(text string, gwsDict map[string]string) []string {
	foundWords := make(map[string]bool)

	checked := make(map[string]bool)
	for _, token := range extractWordTokens(text) {
		lowerToken := strings.ToLower(token)
		if checked[lowerToken] {
			continue
		}
		checked[lowerToken] = true

		runes := []rune(lowerToken)
		// Longest match only: "Finger" is "Finger", not also "fangen" via "fing".
		for i := len(runes); i > 0; i-- {
			// Short entries ("Ei", "ab", "wer") must match the whole token,
			// otherwise "ein", "Abend", "werden" count as practiced.
			if i <= minPrefixMatchLen && i < len(runes) {
				continue
			}
			if correctWord, ok := gwsDict[string(runes[:i])]; ok {
				foundWords[correctWord] = true
				break
			}
		}
	}

	result := make([]string, 0, len(foundWords))
	for word := range foundWords {
		result = append(result, word)
	}
	sort.Strings(result)

	return result
}

// extractWordTokens splits text into runs of Unicode letters, so German
// umlauts (ä, ö, ü) and ß are treated as word characters instead of the
// ASCII-only definition used by regexp's \b/\w.
func extractWordTokens(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r)
	})
}
