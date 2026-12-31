import { test, expect } from '@playwright/test';
import { readFile } from 'node:fs/promises';

// The canned story from tests/fakellm/main.go
const FAKE_TITLE = 'Der kleine Hase und der Fuchs';
const FAKE_FIRST_SENTENCE = 'Es war einmal ein kleiner Hase.';
const FAKE_LAST_SENTENCE = 'dann spielen sie noch heute.';

async function fillForm(page) {
  await page.fill('#thema', 'Freundschaft');
  await page.fill('#personen', 'Ein kleiner Hase');
  await page.fill('#ort', 'im Wald');
  await page.fill('#stimmung', 'fröhlich');
}

// Answers story requests in the browser, for cases the fake LLM can't produce.
// Returns the list of request bodies the page sent.
async function mockStory(page, events) {
  const requests = [];
  await page.route('**/api/generate-story', async (route) => {
    requests.push(route.request().postDataJSON());
    await route.fulfill({
      contentType: 'application/x-ndjson',
      body: events.map((event) => JSON.stringify(event) + '\n').join(''),
    });
  });
  return requests;
}

const DONE_EVENT = { type: 'done', grundwortschatz: ['Hase', 'Wald'] };

// Dismisses alert()s and returns their texts
function collectAlerts(page) {
  const alerts = [];
  page.on('dialog', async (dialog) => {
    alerts.push(dialog.message());
    await dialog.accept();
  });
  return alerts;
}

test.describe('mAIrchen Story Generation', () => {
  test('should generate a random story', async ({ page }) => {
    // Navigate to the app
    await page.goto('http://localhost:80');
    
    // Wait for page to load
    await expect(page.locator('header h1')).toContainText('mAIrchen');
    
    // Click the random button to fill all fields
    await page.click('#random-btn');
    
    // Verify that fields are filled
    for (const id of ['#thema', '#personen', '#ort', '#stimmung', '#stil']) {
      await expect(page.locator(id)).not.toHaveValue('');
    }
    
    // Set story length to 5 minutes by clicking the 5 Min button
    await page.click('button.length-btn[data-length="5"]');
    
    // Click the generate story button
    await page.click('#generate-btn');
    
    // Wait for the story display to be visible (max 90 seconds for longer story)
    await page.waitForSelector('#story-display', { state: 'visible', timeout: 90000 });

    // Story text streams in progressively (pen-reveal animation) - wait for
    // the stream to fully drain before reading title/content, otherwise we
    // might only capture partial text
    await page.waitForSelector('#story-display[data-stream-complete="true"]', { timeout: 90000 });

    // Verify story title is present
    const storyTitle = await page.locator('#story-title').textContent();
    expect(storyTitle).toBe(FAKE_TITLE);
    
    // Verify the whole story arrived, without the format markers
    const storyContent = await page.locator('#story-content').textContent();
    expect(storyContent.startsWith(FAKE_FIRST_SENTENCE)).toBe(true);
    expect(storyContent).toContain(FAKE_LAST_SENTENCE);
    expect(storyContent).toContain('★ ENDE ★');
    expect(storyContent).not.toContain('TITEL:');
    
    // Verify Grundwortschatz words are displayed
    const gwsInfo = await page.locator('#info-grundwortschatz').textContent();
    expect(gwsInfo.length).toBeGreaterThan(0);

    // The closing line is centered, unlike the story text
    const endeLine = page.locator('#story-content p').last();
    await expect(endeLine).toHaveText('★ ENDE ★');
    await expect(endeLine).toHaveCSS('text-align', 'center');

    // Story text should be left-aligned (not justified) and hyphenate/wrap
    // long German compound words instead of overflowing narrow columns
    const storyTextStyle = await page.locator('#story-content').evaluate((el) => {
      const cs = getComputedStyle(el);
      return { textAlign: cs.textAlign, hyphens: cs.hyphens, overflowWrap: cs.overflowWrap };
    });
    expect(storyTextStyle.textAlign).toBe('left');
    expect(storyTextStyle.hyphens).toBe('auto');
    expect(storyTextStyle.overflowWrap).toBe('break-word');

    console.log(`Story generated successfully with title: "${storyTitle}"`);
    console.log(`Story length: ${storyContent.length} characters`);
    console.log(`Grundwortschatz info: ${gwsInfo}`);
  });

  test('should fill form manually and generate story', async ({ page }) => {
    // Navigate to the app
    await page.goto('http://localhost:80');
    
    // Fill in required fields manually
    await page.fill('#thema', 'Freundschaft');
    await page.fill('#personen', 'Ein kleiner Hase');
    await page.fill('#ort', 'im Wald');
    await page.fill('#stimmung', 'fröhlich');
    await page.fill('#stil', 'Astrid Lindgren');
    
    // Select 10 minute story
    await page.click('button.length-btn[data-length="10"]');
    
    // Click generate button
    await page.click('#generate-btn');
    
    // Wait for story to be generated
    await page.waitForSelector('#story-display', { state: 'visible', timeout: 90000 });

    // Story text streams in progressively - wait for the stream to fully
    // drain before reading title/content
    await page.waitForSelector('#story-display[data-stream-complete="true"]', { timeout: 90000 });

    // Verify story was created
    const storyTitle = await page.locator('#story-title').textContent();
    expect(storyTitle).toBe(FAKE_TITLE);
    
    // Verify info fields are populated correctly
    const infoThema = await page.locator('#info-thema').textContent();
    expect(infoThema).toBe('Freundschaft');
    
    const infoPersonen = await page.locator('#info-personen').textContent();
    expect(infoPersonen).toBe('Ein kleiner Hase');
    
    console.log(`Manual form test passed with story: "${storyTitle}"`);
  });

  test('should show inline validation errors for empty required fields', async ({ page }) => {
    // Navigate to the app
    await page.goto('http://localhost:80');

    // Click generate without filling in any fields
    await page.click('#generate-btn');

    // No native dialog should appear; inline errors should be shown instead
    const themaError = page.locator('#thema-error');
    await expect(themaError).toBeVisible();
    await expect(themaError).not.toBeEmpty();

    // The first invalid field should be marked and focused
    const thema = page.locator('#thema');
    await expect(thema).toHaveAttribute('aria-invalid', 'true');
    await expect(thema).toBeFocused();

    // All other required fields should also be marked invalid
    for (const id of ['#personen-error', '#ort-error', '#stimmung-error']) {
      await expect(page.locator(id)).toBeVisible();
    }

    // The story form should still be visible (no navigation happened)
    await expect(page.locator('#input-form')).toBeVisible();
    await expect(page.locator('#story-display')).toBeHidden();

    // Filling in a field should clear its own error again
    await page.fill('#thema', 'Freundschaft');
    await expect(themaError).toBeHidden();
    await expect(thema).not.toHaveAttribute('aria-invalid', 'true');
  });
});

test.describe('mAIrchen Story Actions', () => {
  test('copy and print buttons let you copy/print the finished story', async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write']);

    // window.print() would otherwise pop up an OS print dialog that blocks
    // the test; replace it with a spy so we can assert it was invoked
    await page.addInitScript(() => {
      window.__printCalled = false;
      window.print = () => { window.__printCalled = true; };
    });

    await page.goto('http://localhost:80');

    await page.fill('#thema', 'Freundschaft');
    await page.fill('#personen', 'Ein kleiner Hase');
    await page.fill('#ort', 'im Wald');
    await page.fill('#stimmung', 'fröhlich');
    await page.click('button.length-btn[data-length="5"]');
    await page.click('#generate-btn');

    await page.waitForSelector('#story-display', { state: 'visible', timeout: 90000 });
    await page.waitForSelector('#story-display[data-stream-complete="true"]', { timeout: 90000 });

    const storyTitle = await page.locator('#story-title').textContent();
    const storyContent = await page.locator('#story-content').textContent();

    // Copying puts title + text on the clipboard and shows brief feedback
    const copyBtn = page.locator('#copy-btn');
    await expect(copyBtn).toHaveAttribute('aria-label', 'Geschichte in die Zwischenablage kopieren');
    await copyBtn.click();
    await expect(copyBtn).toHaveClass(/copied/);
    await expect(copyBtn).toHaveAttribute('aria-label', 'In die Zwischenablage kopiert');

    const clipboardText = await page.evaluate(() => navigator.clipboard.readText());
    expect(clipboardText).toContain(storyTitle);
    expect(clipboardText).toContain(storyContent.trim().slice(0, 50));

    // Feedback reverts back to the normal copy icon/label after a moment
    await expect(copyBtn).not.toHaveClass(/copied/, { timeout: 5000 });
    await expect(copyBtn).toHaveAttribute('aria-label', 'Geschichte in die Zwischenablage kopieren');

    // Printing calls window.print()
    await page.click('#print-btn');
    expect(await page.evaluate(() => window.__printCalled)).toBe(true);

    // The print stylesheet hides chrome (header buttons, cover, footer) and
    // force-expands the details grid, even though it was never opened
    await page.emulateMedia({ media: 'print' });
    await expect(page.locator('.book-header')).toBeHidden();
    await expect(page.locator('#story-cover')).toBeHidden();
    await expect(page.locator('footer')).toBeHidden();
    await expect(page.locator('#story-display .form-footer')).toBeHidden();
    await expect(page.locator('#story-title')).toBeVisible();
    await expect(page.locator('#story-content')).toBeVisible();
    await expect(page.locator('.story-details-body')).toBeVisible();
    await page.emulateMedia({ media: 'screen' });
  });
});

test.describe('mAIrchen Grundwortschatz Wortliste', () => {
  test('recognized Grundwortschatz words are listed but not highlighted in the story text', async ({ page }) => {
    await page.goto('http://localhost:80');

    await page.fill('#thema', 'Freundschaft');
    await page.fill('#personen', 'Ein kleiner Hase');
    await page.fill('#ort', 'im Wald');
    await page.fill('#stimmung', 'fröhlich');
    await page.click('button.length-btn[data-length="5"]');
    await page.click('#generate-btn');

    await page.waitForSelector('#story-display', { state: 'visible', timeout: 90000 });
    await page.waitForSelector('#story-display[data-stream-complete="true"]', { timeout: 90000 });

    const gwsInfo = await page.locator('#info-grundwortschatz').textContent();
    const gwsWords = gwsInfo.split(',').map(w => w.trim().toLowerCase()).filter(Boolean);
    expect(gwsWords.length).toBeGreaterThan(0);

    // The story text itself must not highlight the Grundwortschatz words -
    // they are only listed in the info panel above.
    await expect(page.locator('#story-content mark')).toHaveCount(0);

    // Highlighting must not leak <mark> markup into the copied plain text
    const storyTitle = await page.locator('#story-title').textContent();
    const copyBtn = page.locator('#copy-btn');
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
    await copyBtn.click();
    const clipboardText = await page.evaluate(() => navigator.clipboard.readText());
    expect(clipboardText).toContain(storyTitle);
    expect(clipboardText).not.toContain('<mark');
    expect(clipboardText).not.toContain('gws-highlight');
  });
});

test.describe('mAIrchen Accessibility', () => {
  test('grade and length buttons expose their selection state to assistive tech', async ({ page }) => {
    // Navigate to the app
    await page.goto('http://localhost:80');

    // Groups are marked as radiogroups, labelled by their existing text label
    await expect(page.locator('.grade-buttons')).toHaveAttribute('role', 'radiogroup');
    await expect(page.locator('.length-buttons')).toHaveAttribute('role', 'radiogroup');

    const gradeButtons = page.locator('.grade-btn');
    const lengthButtons = page.locator('.length-btn');

    // Every button is a radio and exposes aria-checked
    for (const buttons of [gradeButtons, lengthButtons]) {
      const count = await buttons.count();
      for (let i = 0; i < count; i++) {
        await expect(buttons.nth(i)).toHaveAttribute('role', 'radio');
      }
    }

    // Default selection (3./4. Klasse, 10 Min) is reflected in aria-checked
    await expect(page.locator('.grade-btn[data-grade="34"]')).toHaveAttribute('aria-checked', 'true');
    await expect(page.locator('.grade-btn[data-grade="12"]')).toHaveAttribute('aria-checked', 'false');
    await expect(page.locator('.length-btn[data-length="10"]')).toHaveAttribute('aria-checked', 'true');

    // Clicking a different grade button updates aria-checked on both buttons
    await page.click('.grade-btn[data-grade="12"]');
    await expect(page.locator('.grade-btn[data-grade="12"]')).toHaveAttribute('aria-checked', 'true');
    await expect(page.locator('.grade-btn[data-grade="34"]')).toHaveAttribute('aria-checked', 'false');

    // Clicking a different length button updates aria-checked on all three buttons
    await page.click('.length-btn[data-length="15"]');
    await expect(page.locator('.length-btn[data-length="15"]')).toHaveAttribute('aria-checked', 'true');
    await expect(page.locator('.length-btn[data-length="10"]')).toHaveAttribute('aria-checked', 'false');
    await expect(page.locator('.length-btn[data-length="5"]')).toHaveAttribute('aria-checked', 'false');
  });
});

test.describe('mAIrchen About Page', () => {
  test('reuses the shared design tokens instead of duplicated inline styles', async ({ page }) => {
    // Navigate straight to the About page
    await page.goto('http://localhost:80/about.html');

    // Styling now lives in the shared stylesheet, not an inline <style> block
    const inlineStyleCount = await page.locator('head style').count();
    expect(inlineStyleCount).toBe(0);

    // Section headings pick up the app's branded heading font/size instead
    // of falling back to the browser default h2
    const firstHeading = page.locator('.about-card h2').first();
    await expect(firstHeading).toBeVisible();
    const headingStyle = await firstHeading.evaluate((el) => {
      const computed = window.getComputedStyle(el);
      return { fontFamily: computed.fontFamily, fontSize: computed.fontSize };
    });
    expect(headingStyle.fontFamily).toContain('Quicksand');
    expect(headingStyle.fontSize).not.toBe('');

    // The back link returns to the main app
    await page.click('.back-link');
    await expect(page).toHaveURL(/index\.html$|\/$/);
    await expect(page.locator('header h1')).toContainText('mAIrchen');
  });
});

test.describe('mAIrchen Security Headers', () => {
  test('the frontend response sets hardening headers', async ({ request }) => {
    const response = await request.get('http://localhost:80/');
    const headers = response.headers();

    expect(headers['x-content-type-options']).toBe('nosniff');
    expect(headers['x-frame-options']).toBe('DENY');
    expect(headers['referrer-policy']).toBe('strict-origin-when-cross-origin');
    expect(headers['permissions-policy']).toContain('camera=()');

    const csp = headers['content-security-policy'];
    expect(csp).toBeTruthy();
    expect(csp).toContain("default-src 'self'");
    expect(csp).toContain("frame-ancestors 'none'");
    expect(csp).toContain("object-src 'none'");
  });

  test('the proxied API response also sets hardening headers', async ({ request }) => {
    const response = await request.get('http://localhost:80/api/random');
    const headers = response.headers();

    expect(headers['x-content-type-options']).toBe('nosniff');
    expect(headers['x-frame-options']).toBe('DENY');
    expect(headers['content-security-policy']).toBeTruthy();
  });
});

test.describe('mAIrchen PWA', () => {
  test('manifest and service worker are served with the right headers', async ({ request }) => {
    const manifestResponse = await request.get('http://localhost:80/manifest.webmanifest');
    expect(manifestResponse.ok()).toBe(true);
    expect(manifestResponse.headers()['content-type']).toContain('application/manifest+json');
    const manifest = await manifestResponse.json();
    expect(manifest.name).toBe('mAIrchen');
    expect(manifest.display).toBe('standalone');

    // Must never be served from a long-lived cache - otherwise clients only
    // pick up a new deployment once a stale sw.js finally expires.
    const swResponse = await request.get('http://localhost:80/sw.js');
    expect(swResponse.ok()).toBe(true);
    expect(swResponse.headers()['cache-control']).toContain('no-cache');

    // Unversioned filenames: app.js must be revalidated too, never "immutable".
    const appResponse = await request.get('http://localhost:80/app.js');
    expect(appResponse.headers()['cache-control']).toContain('no-cache');
    expect(appResponse.headers()['cache-control']).not.toContain('immutable');
  });

  test('the default iOS icon paths serve the app icon', async ({ request }) => {
    const icon = await (await request.get('http://localhost:80/app_icon.png')).body();
    for (const path of ['apple-touch-icon.png', 'apple-touch-icon-precomposed.png', 'apple-touch-icon-120x120.png']) {
      const response = await request.get(`http://localhost:80/${path}`);
      expect(response.status()).toBe(200);
      expect(response.headers()['content-type']).toBe('image/png');
      expect((await response.body()).equals(icon)).toBe(true);
    }
  });

  test('HTML is revalidated and fonts come from the app itself', async ({ page, request }) => {
    const htmlResponse = await request.get('http://localhost:80/');
    expect(htmlResponse.headers()['cache-control']).toContain('no-cache');

    const external = [];
    page.on('request', (r) => { if (!r.url().startsWith('http://localhost')) external.push(r.url()); });
    await page.goto('http://localhost:80');
    await page.evaluate(() => Promise.all(['700 1em Quicksand', '400 1em Karla'].map((f) => document.fonts.load(f))));
    const loaded = await page.evaluate(() => [...document.fonts].filter((f) => f.status === 'loaded').map((f) => f.family.replace(/["']/g, '')));
    expect(loaded).toEqual(expect.arrayContaining(['Quicksand', 'Karla']));
    expect(external).toEqual([]);
  });

  test('index.html and about.html link the manifest and theme color', async ({ page }) => {
    for (const path of ['/', '/about.html']) {
      await page.goto(`http://localhost:80${path}`);
      await expect(page.locator('link[rel="manifest"]')).toHaveAttribute('href', 'manifest.webmanifest');
      await expect(page.locator('meta[name="theme-color"]')).toHaveAttribute('content', /^#/);
    }
  });

  test('the update notice reloads the page', async ({ page }) => {
    // Fake an already activated update: sw.js skips waiting on its own, so no
    // controllerchange event follows the click any more.
    await page.addInitScript(() => {
      const worker = Object.assign(new EventTarget(), { state: 'installed', postMessage() {} });
      const registration = Object.assign(new EventTarget(), { installing: worker });
      const container = Object.assign(new EventTarget(), {
        controller: {},
        register: async () => {
          setTimeout(() => {
            registration.dispatchEvent(new Event('updatefound'));
            worker.dispatchEvent(new Event('statechange'));
          }, 50);
          return registration;
        },
      });
      Object.defineProperty(navigator, 'webdriver', { get: () => false });
      Object.defineProperty(navigator, 'serviceWorker', { get: () => container });
    });
    await page.goto('http://localhost:80');
    await page.evaluate(() => { window.__beforeReload = true; });

    await page.click('.sw-update-notice-btn');
    await page.waitForFunction(() => !window.__beforeReload, null, { timeout: 5000 });
  });

  test('the app shell keeps working offline once installed', async ({ browser }) => {
    // sw-register.js skips registration when navigator.webdriver is set, so
    // that the rest of the E2E suite never runs against a cached app shell
    // that could mask a real regression. This test opts back in explicitly
    // to verify the offline path the Service Worker exists for.
    const context = await browser.newContext();
    await context.addInitScript(() => {
      Object.defineProperty(navigator, 'webdriver', { get: () => false });
    });
    const page = await context.newPage();

    await page.goto('http://localhost:80');
    await page.evaluate(() => navigator.serviceWorker.ready);

    // The very first load isn't controlled yet - the Service Worker only
    // starts controlling clients after 'activate'. Reload once so the app
    // shell actually gets served through its cache-first fetch handler.
    await page.reload();
    await page.waitForFunction(() => navigator.serviceWorker.controller !== null);

    // API answers must never come from the cache, /api without a slash included
    const cachedApi = await page.evaluate(async () => {
      await (await fetch('/api')).text();
      await new Promise((resolve) => setTimeout(resolve, 300)); // the worker stores in the background
      return (await caches.match('/api')) !== undefined;
    });
    expect(cachedApi).toBe(false);

    await context.setOffline(true);
    await page.reload();

    await expect(page.locator('header h1')).toContainText('mAIrchen');

    await context.setOffline(false);
    await context.close();
  });
});

test.describe('mAIrchen Error Handling', () => {
  test('a rate-limited request shows the server message and keeps the form', async ({ page }) => {
    const alerts = collectAlerts(page);
    await page.route('**/api/generate-story', (route) => route.fulfill({
      status: 429, json: { detail: 'Zu viele Anfragen. Bitte warte ~5 Minuten.' },
    }));
    await page.goto('http://localhost:80');
    await fillForm(page);
    await page.click('#generate-btn');

    await expect.poll(() => alerts).toEqual(['Zu viele Anfragen. Bitte warte ~5 Minuten.']);
    await expect(page.locator('#loading')).toBeHidden();
    await expect(page.locator('#story-display')).toBeHidden();
    await expect(page.locator('#thema')).toHaveValue('Freundschaft');
    await expect(page.locator('#generate-btn')).toBeEnabled();
  });

  test('an error before the title keeps the form', async ({ page }) => {
    const alerts = collectAlerts(page);
    await mockStory(page, [{ type: 'error', detail: 'Kein Modell erreichbar.' }]);
    await page.goto('http://localhost:80');
    await fillForm(page);
    await page.click('#generate-btn');

    await expect.poll(() => alerts).toEqual(['Kein Modell erreichbar.']);
    await expect(page.locator('#loading')).toBeHidden();
    await expect(page.locator('#story-display')).toBeHidden();
    await expect(page.locator('#generate-btn')).toBeEnabled();
  });

  const text = 'Der Hase lief über die Wiese und suchte seinen Freund.';
  const start = [{ type: 'title', title: 'Halbe Geschichte' }, { type: 'chunk', text: `${text}\n` }];
  for (const [name, events, message] of [
    ['an error mid-story', [...start, { type: 'error', detail: 'Abgebrochen.' }], 'Abgebrochen.'],
    ['a dropped connection', start, 'Verbindung wurde unterbrochen, bevor die Geschichte fertig war.'],
  ]) {
    test(`${name} is reported and keeps all text received so far`, async ({ page }) => {
      const alerts = collectAlerts(page);
      await mockStory(page, events);
      await page.goto('http://localhost:80');
      await fillForm(page);
      await page.click('#generate-btn');

      await expect.poll(() => alerts).toEqual([message]);
      await expect(page.locator('#story-content')).toHaveText(text);
      await expect(page.locator('#generate-btn')).toBeEnabled();
    });
  }

  test('lost connections are reported in German', async ({ page }) => {
    const alerts = collectAlerts(page);
    const message = 'Keine Verbindung zum Server. Bitte prüfe das Internet und versuche es noch einmal.';
    await page.goto('http://localhost:80');
    await fillForm(page);

    await page.route('**/api/generate-story', (route) => route.abort('internetdisconnected'));
    await page.click('#generate-btn');
    await expect.poll(() => alerts).toEqual([message]);

    // Cut off in the middle of an event
    await page.route('**/api/generate-story', (route) => route.fulfill({ body: '{"type":"title","ti' }));
    await page.click('#generate-btn');
    await expect.poll(() => alerts).toEqual([message, message]);
  });

  test('a story that breaks off shows its own details and can be saved', async ({ page }) => {
    const alerts = collectAlerts(page);
    await mockStory(page, [{ type: 'title', title: 'Erste' }, { type: 'chunk', text: 'Text.' }, DONE_EVENT]);
    await page.goto('http://localhost:80');
    await fillForm(page);
    await page.click('#generate-btn');
    await page.waitForSelector('#story-display[data-stream-complete="true"]');
    await expect(page.locator('#info-grundwortschatz')).toHaveText('Hase, Wald');
    await page.click('#new-story-btn');

    await mockStory(page, [...start, { type: 'error', detail: 'Abgebrochen.' }]);
    await page.fill('#thema', 'Mut');
    await page.click('#generate-btn');
    await expect.poll(() => alerts).toEqual(['Abgebrochen.']);
    await expect(page.locator('#info-thema')).toHaveText('Mut');
    await expect(page.locator('#info-grundwortschatz')).toHaveText('–');

    const [download] = await Promise.all([page.waitForEvent('download'), page.click('#share-btn')]);
    expect(await readFile(await download.path(), 'utf8')).toContain(text);
  });

  test('failing random suggestions are reported and leave the form alone', async ({ page }) => {
    const alerts = collectAlerts(page);
    await page.route('**/api/random', (route) => route.fulfill({ status: 500, json: { detail: 'kaputt' } }));
    await page.goto('http://localhost:80');
    await page.fill('#thema', 'Mut');
    await page.click('#random-btn');

    await expect.poll(() => alerts.length).toBe(1);
    await expect(page.locator('#thema')).toHaveValue('Mut');
  });
});

test.describe('mAIrchen Loading Animation', () => {
  test('the book page turns in front of the book in both directions', async ({ page }) => {
    await page.goto('http://localhost:80');
    const { still, turning } = await page.evaluate(() => {
      document.getElementById('loading').style.display = 'flex';
      const flip = document.querySelector('.book-loader-flip');
      const height = (el) => el.getBoundingClientRect().height;
      const [animation] = flip.getAnimations();
      animation.pause();
      const { duration } = animation.effect.getComputedTiming();
      return {
        still: height(document.querySelector('.book-loader-page.right')),
        // Upright page on the way to the left and on the way back
        turning: [0.285, 0.715].map((progress) => {
          animation.currentTime = progress * duration;
          return height(flip);
        }),
      };
    });
    // Perspective: closer to the viewer means taller than the resting page
    for (const height of turning) expect(height).toBeGreaterThan(still);
  });
});

test.describe('mAIrchen Story Form and Download', () => {
  test('mood chips fill the mood field and follow manual input', async ({ page }) => {
    await page.goto('http://localhost:80');
    const mood = page.locator('#stimmung');
    const happy = page.locator('.mood-chip[data-mood="Fröhlich"]');
    const exciting = page.locator('.mood-chip[data-mood="Spannend"]');

    await happy.click();
    await expect(mood).toHaveValue('Fröhlich');
    await exciting.click();
    await expect(mood).toHaveValue('Spannend');
    await expect(happy).not.toHaveClass(/active/);
    await exciting.click();
    await expect(mood).toHaveValue('');

    await mood.fill('fröhlich'); // as in the random suggestions
    await expect(happy).toHaveClass(/active/);
    await mood.fill('Fröhlich und spannend');
    await expect(happy).not.toHaveClass(/active/);
  });

  test('sends the selected grade and length and shows them on the story', async ({ page }) => {
    const requests = await mockStory(page, [{ type: 'title', title: 'T' }, { type: 'chunk', text: 'Text.' }, DONE_EVENT]);
    await page.goto('http://localhost:80');
    await fillForm(page);
    await page.click('.grade-btn[data-grade="12"]');
    await page.click('.length-btn[data-length="5"]');
    await page.click('#generate-btn');

    await expect(page.locator('#badge-grade')).toHaveText('1./2. Klasse');
    await expect(page.locator('#badge-length')).toHaveText('5 Min');
    expect(requests).toEqual([{
      thema: 'Freundschaft', personen_tiere: 'Ein kleiner Hase', ort: 'im Wald',
      stimmung: 'fröhlich', stil: '', laenge: 5, klassenstufe: '12',
    }]);
  });

  test('going back mid-story cancels it and the next story starts clean', async ({ page }) => {
    const alerts = collectAlerts(page);
    await page.goto('http://localhost:80');
    await fillForm(page);
    await page.click('#generate-btn');
    await expect(page.locator('#story-title')).toHaveText(FAKE_TITLE);
    await page.click('#back-btn');
    await expect(page.locator('#story-display')).toBeHidden();
    await expect(page.locator('#thema')).toHaveValue('Freundschaft');

    await mockStory(page, [{ type: 'title', title: 'Zweite' }, { type: 'chunk', text: 'Neuer Text.' }, DONE_EVENT]);
    await page.click('#generate-btn');
    await page.waitForSelector('#story-display[data-stream-complete="true"]');
    await expect(page.locator('#story-title')).toHaveText('Zweite');
    await expect(page.locator('#story-content')).toHaveText('Neuer Text.');

    await page.click('#new-story-btn');
    await expect(page.locator('#input-form')).toBeVisible();
    await expect(page.locator('#story-display')).toBeHidden();
    expect(alerts).toEqual([]);
  });

  test('an emoji as the first character stays whole', async ({ page }) => {
    await mockStory(page, [{ type: 'title', title: 'Stern' }, { type: 'chunk', text: '🌟 Es war einmal.' }, DONE_EVENT]);
    await page.goto('http://localhost:80');
    await fillForm(page);
    await page.click('#generate-btn');

    // While the text is still being revealed, and in the final markup
    await expect(page.locator('#story-content .story-initial')).toHaveText('🌟');
    await page.waitForSelector('#story-display[data-stream-complete="true"]');
    await expect(page.locator('#story-content .story-initial')).toHaveText('🌟');
    await expect(page.locator('#story-content')).toHaveText('🌟 Es war einmal.');
  });

  test('HTML from the model stays plain text on the page and in the download', async ({ page }) => {
    const html = '<img src=x onerror="window.__injected=1">';
    await mockStory(page, [
      { type: 'title', title: `Titel ${html}` },
      { type: 'chunk', text: `A ${html}\n` },
      DONE_EVENT,
    ]);
    await page.goto('http://localhost:80');
    await fillForm(page);
    await page.fill('#thema', html);
    await page.fill('#stil', html);
    await page.click('#generate-btn');
    await page.waitForSelector('#story-display[data-stream-complete="true"]');

    await expect(page.locator('#story-title')).toHaveText(`Titel ${html}`);
    await expect(page.locator('#story-content')).toHaveText(`A ${html}`);
    await expect(page.locator('#story-display img')).toHaveCount(0);

    const [download] = await Promise.all([page.waitForEvent('download'), page.click('#share-btn')]);
    expect(download.suggestedFilename()).toMatch(/^titel-[a-z0-9-]+\.html$/);
    const file = await readFile(await download.path(), 'utf8');
    expect(file).not.toContain('<img');
    expect(file).toContain('A &lt;img src=x');
    expect(file).toContain('Hase, Wald');
    expect(file).toContain('<svg');
  });
});

test.describe('mAIrchen Nginx Proxy', () => {
  const story = {
    thema: 'Mut', personen_tiere: 'Hase', ort: 'Wald', stimmung: 'froh', laenge: 5, klassenstufe: '12',
  };
  const postStory = (headers = {}) => fetch('http://localhost:80/api/generate-story', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...headers },
    body: JSON.stringify(story),
  });

  test('streams the first paragraph while the story is still being generated', async () => {
    const response = await postStory();
    // Tells an outer Nginx (e.g. Nginx Proxy Manager) not to buffer either
    expect(response.headers.get('x-accel-buffering')).toBe('no');

    // The fake LLM pauses for 1s after the first paragraph; a buffered response would
    // deliver everything at once.
    let received = '';
    let firstTextAt = 0;
    const decoder = new TextDecoder();
    for await (const bytes of response.body) {
      received += decoder.decode(bytes, { stream: true });
      if (!firstTextAt && received.includes('Es war einmal')) {
        firstTextAt = Date.now();
      }
    }
    expect(received).toContain('"type":"done"');
    expect(Date.now() - firstTextAt).toBeGreaterThan(500);
  });

  test('a client cannot dodge the rate limit by faking its IP', async ({ request }) => {
    const activeIPs = async () => (await (await request.get('http://localhost:80/api/stats')).json()).active_ips;
    // As behind an outer proxy: it appends the real client address (last
    // entry), everything before it comes from the client.
    const client = `198.18.${Math.floor(Math.random() * 256)}.${Math.floor(Math.random() * 256)}`;

    const before = await activeIPs();
    await Promise.all([1, 2, 3].map(async (i) => {
      const response = await postStory({ 'X-Forwarded-For': `203.0.113.${i}, ${client}`, 'X-Real-IP': `203.0.113.${i}` });
      expect(await response.text()).toContain('"type":"done"');
    }));
    expect(await activeIPs()).toBe(before + 1);
  });
});
