package analysis

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sebastiansucker/mAIrchen/backend/pkg/data"
)

func TestExtractGrundwortschatzWords(t *testing.T) {
	// Execute
	words := ExtractGrundwortschatzWords(data.GrundwortschatzContent)

	// Assert
	if len(words) == 0 {
		t.Error("Expected words to be extracted, got empty map")
	}

	// The Grundwortschatz file has ~599 entries; article-prefixed lines
	// (e.g. "- der Hund (Hunde)") must not collapse into a single "der"/"die"/"das" key.
	if len(words) < 500 {
		t.Errorf("Expected close to 599 extracted words, got %d (article-prefixed nouns may be lost)", len(words))
	}

	// Nouns with an article prefix must resolve to the noun, not the article.
	nounCases := map[string]string{ // keys keep their case
		"Hund":  "Hund",
		"Katze": "Katze",
		"Auto":  "Auto",
	}
	for lower, expected := range nounCases {
		word, exists := words[lower]
		if !exists {
			t.Errorf("Expected key %q to exist in extracted words", lower)
			continue
		}
		if word != expected {
			t.Errorf("Expected %q, got %q", expected, word)
		}
	}

	// "der"/"die"/"das" themselves must not appear as extracted words.
	for _, article := range []string{"der", "die", "das"} {
		if word, exists := words[article]; exists {
			t.Errorf("Did not expect article %q to be extracted as a word, got %q", article, word)
		}
	}
}

func TestExtractGrundwortschatzWords_FormsInParentheses(t *testing.T) {
	words := ExtractGrundwortschatzWords(data.GrundwortschatzContent)

	// Forms that don't start with the head word map back to it.
	for form, head := range map[string]string{
		"sieht":  "sehen",     // sehen (sieht, sah)
		"wacht":  "aufwachen", // aufwachen (wacht auf, ...)
		"Äpfel":  "Apfel",     // der Apfel (Äpfel)
		"Freude": "freuen",    // freuen (die Freude)
		"Hund":   "Hund",      // head words still map to themselves
		"spielt": "spielen",   // generated verb form
	} {
		if got := words[form]; got != head {
			t.Errorf("expected %q -> %q, got %q", form, head, got)
		}
	}

	// Only the given content counts: the Klasse 1/2 section has no 3/4 words.
	klasse12 := data.GrundwortschatzContent[:strings.Index(data.GrundwortschatzContent, "Jahrgangsstufen 3 und 4")]
	if _, ok := ExtractGrundwortschatzWords(klasse12)["plötzlich"]; ok {
		t.Error("expected the 3/4 word 'plötzlich' to be missing from the 1/2 section")
	}
}

func TestFindGrundwortschatzInText(t *testing.T) {
	// Setup - create a simple test dictionary
	gwsDict := map[string]string{
		"Hund":   "Hund",
		"Katze":  "Katze",
		"Haus":   "Haus",
		"Baum":   "Baum",
		"Sonne":  "Sonne",
		"Ei":     "Ei",
		"ab":     "ab",
		"fing":   "fangen",
		"Finger": "Finger",
	}

	tests := []struct {
		name     string
		text     string
		expected []string
	}{
		{
			name:     "Single word match",
			text:     "Der Hund bellt laut.",
			expected: []string{"Hund"},
		},
		{
			name:     "Multiple word matches",
			text:     "Der Hund und die Katze spielen im Haus.",
			expected: []string{"Haus", "Hund", "Katze"},
		},
		{
			name:     "Nouns need a capital letter",
			text:     "Die Sonne scheint und der hund spielt.",
			expected: []string{"Sonne"},
		},
		{
			name:     "No matches",
			text:     "Der Vogel fliegt.",
			expected: []string{},
		},
		{
			name:     "Exact word matches only",
			text:     "Der Hund und die Katze spielen zusammen.",
			expected: []string{"Hund", "Katze"},
		},
		{
			name:     "Short entries match whole words only",
			text:     "Es war einmal ein Mann. Am Abend fand er ein Ei.",
			expected: []string{"Ei"},
		},
		{
			name:     "Short entry does not match a longer word",
			text:     "Es war einmal ein Mann am Abend.",
			expected: []string{},
		},
		{
			name:     "Longer entries still match inflected forms",
			text:     "Die Hunde spielen.",
			expected: []string{"Hund"},
		},
		{
			name:     "Only the longest matching entry counts",
			text:     "Der Finger tut weh.",
			expected: []string{"Finger"},
		},
		{
			name:     "Empty text",
			text:     "",
			expected: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Execute
			result := FindGrundwortschatzInText(tt.text, gwsDict)

			// Assert
			if !reflect.DeepEqual(result, tt.expected) {
				t.Errorf("Expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestFindGrundwortschatzInText_Sorting(t *testing.T) {
	// Setup
	gwsDict := map[string]string{
		"Zebra": "Zebra",
		"Apfel": "Apfel",
		"Maus":  "Maus",
	}
	text := "Die Zebra, Maus und Apfel sind hier."

	// Execute
	result := FindGrundwortschatzInText(text, gwsDict)

	// Assert - should be sorted alphabetically
	expected := []string{"Apfel", "Maus", "Zebra"}
	if !reflect.DeepEqual(result, expected) {
		t.Errorf("Expected sorted %v, got %v", expected, result)
	}
}

func TestFindGrundwortschatzInText_UmlautWordStart(t *testing.T) {
	// Setup - words starting with an umlaut, as found in the embedded
	// Grundwortschatz (e.g. "über", "ähnlich", "ändern", "ärgern").
	gwsDict := map[string]string{
		"über":    "über",
		"ähnlich": "ähnlich",
		"ändern":  "ändern",
		"ärgern":  "ärgern",
	}

	tests := []struct {
		name     string
		text     string
		expected []string
	}{
		{
			name:     "umlaut word after whitespace",
			text:     "Der Hase sprang über den Zaun.",
			expected: []string{"über"},
		},
		{
			name:     "umlaut word at sentence start",
			text:     "Ähnlich sah es gestern schon aus.",
			expected: []string{"ähnlich"},
		},
		{
			name:     "multiple umlaut words",
			text:     "Er wollte nichts ändern, doch das würde ihn nur ärgern.",
			expected: []string{"ändern", "ärgern"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FindGrundwortschatzInText(tt.text, gwsDict)
			if !reflect.DeepEqual(result, tt.expected) {
				t.Errorf("Expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestFindGrundwortschatzInText_NoDuplicates(t *testing.T) {
	// Setup
	gwsDict := map[string]string{
		"Hund": "Hund",
	}
	text := "Der Hund läuft. Der Hund bellt. Die Hunde spielen."

	// Execute
	result := FindGrundwortschatzInText(text, gwsDict)

	// Assert - should appear only once
	expected := []string{"Hund"}
	if !reflect.DeepEqual(result, expected) {
		t.Errorf("Expected %v, got %v", expected, result)
	}
}

// Against the real list: inflected forms count, other words that merely start
// with an entry don't.
func TestFindGrundwortschatzInText_RealList(t *testing.T) {
	gwsDict := ExtractGrundwortschatzWords(data.GrundwortschatzContent)

	for text, expected := range map[string][]string{
		"Er spielte, lachte und baute.":        {"bauen", "lachen", "spielen"},
		"Sie warteten und arbeiteten.":         {"arbeiten", "warten"},
		"Die kleinen Hunde gingen.":            {"Hund", "gehen", "klein"},
		"Spielte er? „Kleine Hasen“, rief sie": {"Hase", "klein", "rufen", "spielen"},
		"Das Spielen war schön.":               {"schön", "spielen"},
		// "zwei", "weil", "können", "acht", "eins", "Land", "Bett", "Bein", "Ball", "Hand"
		"Ein Zweig, eine Weile, die Kanne, Achtung, einsam.": {},
		"Er landete, bettelte beinahe, mit Ballon und Handy": {"Handy"},
		// Nouns that look like a verb form: "macht", "sucht"
		"Er hatte die Macht und eine Sucht.": {"haben"},
	} {
		if got := FindGrundwortschatzInText(text, gwsDict); !reflect.DeepEqual(got, expected) {
			t.Errorf("%q: expected %v, got %v", text, expected, got)
		}
	}
}

// BenchmarkFindGrundwortschatzInText measures FindGrundwortschatzInText against
// the full embedded Grundwortschatz dictionary and a realistic story-sized text,
// guarding against regressions like comparing every token against every
// dictionary entry instead of looking up prefixes directly (see issue #46).
func BenchmarkFindGrundwortschatzInText(b *testing.B) {
	gwsDict := ExtractGrundwortschatzWords(data.GrundwortschatzContent)
	text := strings.Repeat(
		"Der kleine Hund lief mit der Katze durch den Wald und über die Wiese zum Haus, "+
			"wo die Sonne schien und ein Vogel fröhlich sang, während Mutter und Vater "+
			"gemeinsam ein Buch über einen mutigen Bären lasen. ",
		20,
	)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		FindGrundwortschatzInText(text, gwsDict)
	}
}
