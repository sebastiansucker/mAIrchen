import { test, expect } from '@playwright/test';
import { readFileSync } from 'node:fs';
import '../frontend/illustration.js'; // registers itself on globalThis outside a browser

const { buildStoryIllustration, _internals } = globalThis.mairchenIllustration;
const characters = (text) => _internals.detectCharacters(text, 3);
const scene = (text) => _internals.detectFromText(text, _internals.SCENE_KEYWORDS, null);

// The suggestions behind the "Zufall" button, straight from the backend source
const mainGo = readFileSync(new URL('../backend/main.go', import.meta.url), 'utf8');
function suggestions(field) {
  const block = mainGo.match(new RegExp(`\\t${field}: \\[\\]string\\{([^}]*)\\}`))[1];
  return [...block.matchAll(/"([^"]+)"/g)].map((match) => match[1]);
}

test.describe('mAIrchen Cover Illustration', () => {
  test('every random suggestion has a matching character and scene', () => {
    const people = suggestions('PersonenTiere');
    const places = suggestions('Orte');
    expect(people.length).toBeGreaterThan(5);
    expect(places.length).toBeGreaterThan(5);
    expect(people.filter((text) => characters(text).length === 0)).toEqual([]);
    expect(places.filter((text) => !scene(text))).toEqual([]);
  });

  test('recognizes the characters that are meant', () => {
    for (const [text, expected] of [
      ['Ein kleiner Hase namens Erwin, ein Hund namens Bruno', ['hase', 'hund']],
      ['Ein neugieriges Eichhörnchen', ['eichhoernchen']],
      ['Eine singende Nachtigall', ['vogel']],
      ['Eine mutige Prinzessin', ['prinzessin']],
      // "jung" is an adjective here, not a boy
      ['Ein junger Drache', ['drache']],
      ['Eine junge Katze', ['katze']],
      ['Junges Einhorn', ['einhorn']],
      ['Ein kluger Junge', ['kind']],
      ['Zwei Jungen und ein Hund', ['kind', 'hund']],
    ]) {
      expect(characters(text), text).toEqual(expected);
    }
    expect(scene('im Zauberwald')).toBe('wald');
  });

  test('renders a valid, reproducible cover for every suggestion', () => {
    for (const personenTiere of suggestions('PersonenTiere')) {
      for (const ort of suggestions('Orte')) {
        for (const stimmung of suggestions('Stimmungen')) {
          const params = { titel: 'Titel', thema: 'Zauber', personenTiere, ort, stimmung };
          const svg = buildStoryIllustration(params);
          expect(svg).toMatch(/^<svg [\s\S]*<\/svg>$/);
          expect(svg).not.toMatch(/NaN|undefined|Infinity/);
          expect(buildStoryIllustration(params)).toBe(svg);
        }
      }
    }
  });

  test('never copies user input into the markup', () => {
    // The cover is inserted via innerHTML and embedded in the download
    const evil = '"><script>alert(1)</script>';
    const svg = buildStoryIllustration({ titel: evil, thema: evil, personenTiere: evil, ort: evil, stimmung: evil });
    expect(svg).not.toContain('script');
  });
});
