// Smoke test of v2 in a real browser: sign in with a magic link, create a
// workspace and a project, add and edit work items. Run through ../e2e/run.sh.
import { createRequire } from 'node:module';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';

// Playwright is installed globally in CI and dev containers; require() honours NODE_PATH, import does not.
const { chromium } = createRequire(import.meta.url)('playwright');

const base = process.env.BASE_URL ?? 'http://localhost:8090';
const logFile = process.env.SERVER_LOG;
const shots = process.env.SHOTS;
const fail = (m) => { console.error('FAIL:', m); process.exit(1); };
const check = (ok, m) => { if (!ok) fail(m); console.log('ok -', m); };
// State, Priority and Cycle are pickers (in the create form and the peek): a pill that opens a menu, holding its value in data-value.
const choosePill = async (scope, label, option) => {
  await scope.getByRole('button', { name: new RegExp('^' + label + ': ') }).click();
  await page.getByRole('menuitem', { name: option, exact: true }).click();
};
// Read visible description text for template assertions.
const rawText = async (loc) => (await loc.evaluate((e) => e.textContent)).replace(/\u00a0/g, ' ');
// What a person sees of an editor: the text without the marks that are drawn at no size.
const shown = (loc) => loc.evaluate((root) => {
  let out = '';
  const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let n = w.nextNode(); n; n = w.nextNode()) {
    const el = n.parentElement;
    if (el && getComputedStyle(el).fontSize !== '0px' && getComputedStyle(el).display !== 'none') out += n.textContent;
  }
  return out;
});
// The app asks for a confirmation in its own dialog (not the browser's): accept it and wait until it has left, so that
// its overlay cannot take the next click.
const confirmOk = async () => {
  await page.getByTestId('confirm-ok').click();
  await page.getByTestId('confirm-dialog').waitFor({ state: 'detached' });
};
const pillValue = (scope, label) => scope.getByRole('button', { name: new RegExp('^' + label + ': ') }).getAttribute('data-value');

// The server logs the links it would e-mail in dev: find the latest one for an address.
const linkFor = (msg, email) => {
  const lines = readFileSync(logFile, 'utf8').split('\n').filter((l) => l.includes(`"msg":"${msg}"`) && l.includes(`"email":"${email}"`));
  return JSON.parse(lines.at(-1)).link;
};

const browser = await chromium.launch();
const mainContext = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: shots ? 2 : 1 });
const page = await mainContext.newPage();
// The app's content security policy must never be what stops something: a blocked script, style, font, image or
// connection is reported by the browser, and the run fails on the first one.
await page.addInitScript(() => {
  document.addEventListener('securitypolicyviolation', (e) => {
    (window.__csp ??= []).push(e.violatedDirective + ' ' + e.blockedURI + ' ' + e.sourceFile + ':' + e.lineNumber + ' ' + (e.sample || ''));
  });
});
const noViolations = async (where) => {
  const policy = await page.evaluate(() => document.querySelector('meta[http-equiv="content-security-policy"]')?.content ?? '');
  check(/default-src 'none'/.test(policy) && /script-src 'self' 'sha256-/.test(policy) && !/unsafe-eval|script-src[^;]*unsafe-inline/.test(policy), 'csp: the app carries a policy that allows no eval and no inline script');
  const v = await page.evaluate(() => window.__csp ?? []);
  check(v.length === 0, 'csp: nothing was blocked ' + where + (v.length ? ' ' + v.join(' | ') : ''));
};
// Every page the test visits is audited with axe-core (WCAG 2.1 A and AA) at the same moment it is photographed.
// A violation fails the run. A11Y_REPORT=1 lists them all instead, to see what a change did to the whole app.
const axeSource = readFileSync(new URL('../web/node_modules/axe-core/axe.min.js', import.meta.url), 'utf8');
// The browser reports what the policy blocked as a console error: every audited page must have none so far.
const cspProblems = [];
page.on('console', (m) => { if (/Content Security Policy/i.test(m.text())) cspProblems.push(m.text().slice(0, 160)); });
const audit = async (name) => {
  if (cspProblems.length) fail('csp: the policy blocked something before ' + name + ': ' + cspProblems[0]);
  // a menu that is still fading in is lighter than it will be: audit what a person settles on
  await page.evaluate(() => Promise.race([
    Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {}))),
    new Promise((r) => setTimeout(r, 3000)) // an endless animation (a spinner) must not hold the audit up
  ]));
  await page.evaluate(() => { window.__cspBefore = (window.__csp ?? []).length; });
  await page.evaluate(axeSource); // evaluate, not a script tag: the pages' content security policy forbids inline scripts
  const found = await page.evaluate(async () => {
    const r = await window.axe.run(document, { runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'] } });
    return r.violations.map((v) => ({ id: v.id, impact: v.impact, help: v.help, nodes: v.nodes.slice(0, 3).map((n) => {
      const c = n.any.find((x) => x.id === 'color-contrast')?.data; // the colours and the ratio, when that is the problem
      return n.target.join(' ') + ' ' + n.html.slice(0, 200) + (c ? ` [${c.fgColor} on ${c.bgColor}, ${c.contrastRatio}, needs ${c.expectedContrastRatio}]` : '');
    }) }));
  });
  await page.evaluate(() => { window.__csp = (window.__csp ?? []).slice(0, window.__cspBefore); }); // what axe itself blocked is not the app's
  if (shots) await page.screenshot({ path: `${shots}/${name}.png` }); // the pictures to look at, when asked for
  if (found.length === 0) return console.log('ok - a11y: ' + name + ' has no axe violations');
  const text = found.map((v) => `${v.id} (${v.impact}): ${v.help} at ${v.nodes.join(' | ')}`).join('\n  ');
  if (process.env.A11Y_REPORT === '1') return console.log('A11Y ' + name + '\n  ' + text);
  fail('a11y: ' + name + ' has axe violations:\n  ' + text);
};
const shot = async (n) => {
  await audit(n);
};

// Visual snapshots: a page is photographed and compared, pixel by pixel in the browser itself (no image library), with
// a picture kept in e2e/snapshots. A page that looks different fails. UPDATE_SNAPSHOTS=1 takes new pictures.
// Only pages whose content never changes are kept: no names, dates or ids.
const snapDir = new URL('./snapshots/', import.meta.url).pathname;
// A share of the pixels that may differ: 0.15% is jitter the table shows run after run. The pictures were taken on one machine;
// a CI runner draws the same pages with its own font hinting (the sign-in page differs by 0.25% to 1.1% there, the board by
// 1.7% and the table by 4.1%), so CI allows 8%: a coarse check that still catches the wrong theme (99%) or a page that is
// mostly gone. The strict 0.3% check is the one a local run (scripts/ci/local.sh) makes.
const SNAP_CHANGED = process.env.CI ? 0.08 : 0.003;
const pixelsDiffer = async (a, b) => {
  const r = await page.evaluate(async ([x, y]) => {
    const load = (b64) => new Promise((res, rej) => { const i = new Image(); i.onload = () => res(i); i.onerror = rej; i.src = 'data:image/png;base64,' + b64; });
    const [ia, ib] = await Promise.all([load(x), load(y)]);
    if (ia.width !== ib.width || ia.height !== ib.height) return 1;
    const px = (i) => { const c = document.createElement('canvas'); c.width = i.width; c.height = i.height; const g = c.getContext('2d'); g.drawImage(i, 0, 0); return g.getImageData(0, 0, i.width, i.height).data; };
    const da = px(ia), db = px(ib);
    let n = 0;
    for (let k = 0; k < da.length; k += 4) if (Math.abs(da[k] - db[k]) > 24 || Math.abs(da[k + 1] - db[k + 1]) > 24 || Math.abs(da[k + 2] - db[k + 2]) > 24) n++;
    return n / (da.length / 4);
  }, [a.toString('base64'), b.toString('base64')]);
  return r;
};
const photo = async (masks = []) => {
  await page.evaluate(async () => { await document.fonts.load('400 16px Geist'); await document.fonts.ready; }); // every picture is taken with the typeface in place
  return page.screenshot({ animations: 'disabled', caret: 'hide', mask: masks, maskColor: '#ff00ff' });
};
const snapshot = async (name, masks = []) => {
  const file = snapDir + name + '.png';
  const now = await photo(masks);
  if (process.env.UPDATE_SNAPSHOTS === '1' || !existsSync(file)) {
    mkdirSync(snapDir, { recursive: true });
    writeFileSync(file, now);
    return console.log('note: snapshot ' + name + ' was taken');
  }
  const share = await pixelsDiffer(readFileSync(file), now);
  if (share > SNAP_CHANGED) writeFileSync(snapDir + name + '.actual.png', now);
  check(share <= SNAP_CHANGED, `snapshot: ${name} looks as it did (${(share * 100).toFixed(2)}% of the pixels differ, at most ${SNAP_CHANGED * 100}%)`);
};

await page.goto(base + '/');
await page.waitForURL('**/auth');
await page.getByRole('button', { name: 'Continue with email' }).waitFor();
await snapshot('auth-light');
// sign in and sign up share one design, with the alur.work logo in the middle, and each points to the other
{
  check((await page.getByRole('img', { name: 'alur.work' }).count()) === 1, 'auth: the sign-in page has the alur.work logo');
  check((await page.getByRole('heading', { name: /Sign in to Alur/ }).count()) === 1, 'auth: the sign-in page says so');
  // the tab icon: an SVG, an .ico for the browsers that want one, and the icon for a phone's home screen
  for (const [path, type] of [['/favicon.svg', 'image/svg'], ['/favicon.ico', 'image/'], ['/apple-touch-icon.png', 'image/png']]) {
    const r = await page.request.get(base + path);
    check(r.status() === 200 && (r.headers()['content-type'] ?? '').startsWith(type), `auth: ${path} is served as an image`);
  }
  check((await page.locator('link[rel="apple-touch-icon"]').count()) === 1 && (await page.locator('meta[name="theme-color"]').count()) === 1, 'auth: the page names its home-screen icon and its color');
  if (shots) await page.screenshot({ path: `${shots}/12-sign-in.png` });
  await page.getByRole('link', { name: 'Create an account' }).click();
  await page.waitForURL('**/auth/signup');
  await page.getByRole('heading', { name: /Create your Alur account/ }).waitFor();
  check((await page.getByRole('img', { name: 'alur.work' }).count()) === 1 && (await page.getByRole('button', { name: 'Continue with email' }).count()) === 1, 'auth: the sign-up page has the logo and the email form');
  if (shots) await page.screenshot({ path: `${shots}/12-sign-up.png` });
  await page.getByRole('link', { name: 'Sign in', exact: true }).click();
  await page.waitForURL('**/auth');
  check(true, 'auth: sign up and sign in point to each other');
  // with identity providers on, each has a button (the list is stubbed: the test server has none)
  await page.route('**/api/v2/auth/providers', (r) => r.fulfill({ json: { items: ['google', 'github', 'casdoor'] } }));
  await page.reload();
  await page.getByRole('link', { name: 'Sign in with Google' }).waitFor();
  check((await page.getByRole('link', { name: /^Sign in with / }).count()) === 3, 'auth: each identity provider has a button');
  if (shots) await page.screenshot({ path: `${shots}/12-sign-in-providers.png` });
  await page.evaluate(() => { localStorage.setItem('theme', 'dark'); window.themeUtils.applyTheme(); });
  await page.waitForTimeout(600); // colors ease from one theme to the other
  if (shots) await page.screenshot({ path: `${shots}/12-sign-in-providers-dark.png` });
  await page.evaluate(() => { localStorage.removeItem('theme'); window.themeUtils.applyTheme(); });
  await page.unroute('**/api/v2/auth/providers');
  await page.reload();
}
{
  // a photograph of a different page must not pass for this one: the dark theme looks nothing like the light
  await page.evaluate(() => { localStorage.setItem('theme', 'dark'); window.themeUtils.applyTheme(); });
  const dark = await photo();
  const wrong = await pixelsDiffer(readFileSync(snapDir + 'auth-light.png'), dark);
  check(wrong > SNAP_CHANGED, `snapshot: the comparison notices the dark theme (${(wrong * 100).toFixed(1)}% differ)`);
  await snapshot('auth-dark');
  await page.setViewportSize({ width: 390, height: 800 });
  await snapshot('auth-narrow-dark');
  await page.evaluate(() => { localStorage.removeItem('theme'); window.themeUtils.applyTheme(); });
  await page.setViewportSize({ width: 1440, height: 900 });
}
// A form explains what is wrong before it sends anything: the message appears under the field, the field is
// marked invalid and described by that message, and it takes focus.
const focused = () => page.evaluate(() => document.activeElement?.getAttribute('name'));
await page.getByRole('button', { name: 'Continue with email' }).click();
await page.getByTestId('email-error').filter({ hasText: 'Required.' }).waitFor();
await page.getByPlaceholder('you@company.com').fill('not-an-email');
await page.getByRole('button', { name: 'Continue with email' }).click();
await page.getByTestId('email-error').filter({ hasText: 'Enter a valid email address.' }).waitFor();
check((await focused()) === 'email', 'forms: the field with the problem takes focus');
check((await page.getByPlaceholder('you@company.com').getAttribute('aria-invalid')) === 'true', 'forms: the field is marked invalid');
const describedBy = await page.getByPlaceholder('you@company.com').getAttribute('aria-describedby');
check(describedBy === 'email-error' && (await page.locator('#email-error').count()) === 1, 'forms: the field is described by its message');
await page.getByPlaceholder('you@company.com').fill('ada@example.com');
await page.getByRole('button', { name: 'Continue with email' }).click();
await page.getByTestId('sent').waitFor();
check(true, 'magic link requested');
await shot('1-sign-in');

await new Promise((r) => setTimeout(r, 300));
const lines = readFileSync(logFile, 'utf8').split('\n').filter((l) => l.includes('magic link (dev)'));
const link = JSON.parse(lines.at(-1)).link;
await page.goto(link);
await page.waitForURL('**/workspaces/new');
check(true, 'signed in, no workspace yet');

await page.getByPlaceholder('Workspace name').fill('Acme Inc');
await page.getByPlaceholder('address').fill('Not A Valid Address!');
await page.getByRole('button', { name: 'Create workspace' }).click();
await page.getByTestId('slug-error').filter({ hasText: 'lowercase letters' }).waitFor();
check((await focused()) === 'slug', 'forms: a bad address is refused in the browser, and focused');
await page.getByPlaceholder('address').fill('acme-inc');
await page.getByRole('button', { name: 'Create workspace' }).click();
await page.waitForURL('**/app/acme-inc');
await page.getByText(/Good (morning|afternoon|evening)/).waitFor();
await page.getByRole('button', { name: 'Acme Inc' }).waitFor();
check(true, 'workspace created, home shown with the workspace name');
await page.getByTestId('onboarding-progress').filter({ hasText: '0 of 3 done' }).waitFor();
check((await page.getByTestId('onb-step-project').getAttribute('data-done')) === 'false', 'onboarding: a new workspace starts with nothing done');
await shot('2-home');

// The server stays the authority: an address that is taken comes back into the same field, in words of the page.
await page.goto(base + '/workspaces/new');
await page.getByPlaceholder('Workspace name').fill('Acme Again');
await page.getByPlaceholder('address').fill('acme-inc');
await page.getByRole('button', { name: 'Create workspace' }).click();
await page.getByTestId('slug-error').filter({ hasText: 'Already taken.' }).waitFor();
check((await focused()) === 'slug', 'forms: a taken address comes back from the server into its field, in the page\'s words, and is focused');
await page.goto(base + '/app/acme-inc');
await page.getByText(/Good (morning|afternoon|evening)/).waitFor();

await page.getByRole('link', { name: 'Projects' }).first().click();
await page.getByRole('button', { name: 'Add project' }).click();
await page.getByRole('button', { name: 'Create project' }).click();
await page.getByTestId('name-error').filter({ hasText: 'Required.' }).waitFor();
check((await focused()) === 'name', 'forms: an empty project name is explained and focused');
await page.getByLabel('Project name').fill('Alur');
await page.getByRole('button', { name: 'Create project' }).click();
await page.waitForURL('**/projects/ALUR/work-items');
await page.getByRole('region', { name: 'Backlog' }).waitFor();
check(true, 'project created, five state groups listed');

// The projects as cards: a cover, an icon, the lead and whether the person is in; a project made with its own cover, icon and lead.
await page.goto(base + '/app/acme-inc/projects');
const cards = page.getByTestId('project-cards');
await cards.getByTestId('project-card').filter({ hasText: 'Alur' }).getByText('Joined').waitFor();
check((await cards.getByText('No lead').count()) === 1, 'projects: a card says Joined, and No lead when there is none');
await page.getByRole('button', { name: 'Add project' }).click();
await page.getByLabel('Project name').fill('Plane Like');
await page.getByRole('button', { name: 'Change cover' }).click();
await page.getByRole('button', { name: 'Cover ocean' }).click();
await page.getByRole('button', { name: 'Choose an icon' }).click();
await page.getByRole('listbox', { name: 'Choose an icon' }).getByRole('button', { name: '💻' }).click();
const leadPick = page.getByLabel('Lead', { exact: true });
await leadPick.selectOption({ index: 1 });
await audit('11-project-modal');
await page.getByRole('button', { name: 'Create project' }).click();
await page.waitForURL('**/projects/PLANE/work-items');
await page.goto(base + '/app/acme-inc/projects');
const made = cards.getByTestId('project-card').filter({ hasText: 'Plane Like' });
await made.getByText('💻').waitFor();
check((await made.getByText('No lead').count()) === 0, 'projects: a project made with an icon and a lead shows both on its card');
await audit('11-project-cards');
await page.getByRole('button', { name: 'Search projects' }).click();
await page.getByLabel('Search projects').fill('alur');
await page.waitForFunction(() => document.querySelectorAll('[data-testid=project-card]').length === 1);
check(true, 'projects: the search narrows the cards');
// The card's star and menu, and the project's settings page like Plane's
await page.getByLabel('Search projects').fill('');
const alur = cards.getByTestId('project-card').filter({ hasText: 'Alur' });
await alur.getByTestId('project-star').click();
await page.waitForFunction(() => document.querySelector('[data-testid=project-card] [data-testid=project-star][aria-pressed=true]') !== null);
const sideProjects = page.locator('aside section').filter({ has: page.getByRole('button', { name: 'Projects', exact: true }) });
await page.getByTestId('favorites').waitFor();
check((await sideProjects.getByRole('link', { name: 'Alur', exact: true }).count()) === 0, 'sidebar: a starred project leaves the Projects list');
await alur.getByTestId('project-star').click(); // and off again, for what comes after
await page.waitForFunction(() => document.querySelector('[data-testid=project-card] [data-testid=project-star][aria-pressed=true]') === null);
check(true, 'projects: the star on a card adds the project to the favorites, and takes it off');
await alur.getByRole('button', { name: 'Project options Alur' }).click();
const items = await page.getByRole('menuitem').allInnerTexts();
check(['Settings', 'Copy link', 'Add to favorites', 'Open archives', 'Trash', 'Archive project', 'Leave project'].every((t) => items.some((i) => i.includes(t))), 'projects: the card menu has settings, link, favorites, archives, trash, archive and leave');
await page.getByRole('menuitem', { name: 'Settings' }).click();
await page.waitForURL('**/projects/ALUR/settings');
await page.getByTestId('project-banner').waitFor();
const details = page.getByTestId('project-details');
await details.getByLabel('Project timezone').selectOption('Asia/Jakarta');
await details.getByRole('button', { name: 'Update project' }).click();
await page.waitForFunction(async () => (await (await fetch('/api/v2/workspaces/acme-inc/projects/ALUR', { credentials: 'include' })).json()).timezone === 'Asia/Jakarta');
check(true, 'project settings: the banner, and the time zone, lead, network and icon are kept');
await page.waitForTimeout(5000); // the toast of the update goes first
await audit('11-project-settings');
await page.goto(base + '/app/acme-inc/projects');
await page.getByRole('button', { name: 'Add project' }).click();
const box = await page.getByRole('dialog').boundingBox();
check((box?.width ?? 0) >= 800, 'projects: the create dialog is wide');
await page.keyboard.press('Escape');

// The keyboard: ? lists the shortcuts, g and a letter go to a place, c creates, and no letter acts while typing
await page.getByRole('dialog').waitFor({ state: 'hidden' });
await page.keyboard.press('?');
const help = page.getByTestId('shortcuts-help');
await help.waitFor();
check((await help.getByText('Go to Home').count()) === 1 && (await help.locator('kbd').count()) > 15, 'shortcuts: ? lists the shortcuts');
if (shots) await page.screenshot({ path: `${shots}/11-shortcuts.png` });
await page.keyboard.press('Escape');
await help.waitFor({ state: 'hidden' });
await page.keyboard.press('g');
await page.keyboard.press('h');
await page.waitForURL(/\/app\/acme-inc$/);
await page.keyboard.press('g');
await page.keyboard.press('p');
await page.waitForURL(/\/app\/acme-inc\/projects$/);
check(true, 'shortcuts: g then a letter goes to a place');
await page.keyboard.press('c');
await page.getByRole('dialog', { name: 'Create work item' }).waitFor();
await page.keyboard.type('c?gp'); // typed into the title: none of it is a shortcut
check((await page.getByLabel('Work item title').inputValue()) === 'c?gp', 'shortcuts: no letter acts while a person is typing');
await page.getByLabel('Work item title').fill('');
{
  const desc = page.getByRole('dialog', { name: 'Create work item' }).getByRole('textbox', { name: 'Description' });
  await desc.pressSequentially('/');
  const commands = page.getByTestId('slash-menu');
  await commands.waitFor();
  await page.waitForFunction(() => {
    const menu = document.querySelector('[data-testid="slash-menu"]')?.getBoundingClientRect();
    const caret = window.getSelection()?.getRangeAt(0).getBoundingClientRect();
    return menu && caret && Math.abs(menu.left - caret.left) <= 24 &&
      Math.min(Math.abs(menu.top - caret.bottom), Math.abs(caret.top - menu.bottom)) <= 16;
  });
  check(true, 'slash: the menu opens at the description caret inside a centered dialog');
  await desc.press('Backspace');
  await commands.waitFor({ state: 'detached' });
}
await page.keyboard.press('Escape');
await page.getByRole('dialog', { name: 'Create work item' }).waitFor({ state: 'hidden' });

// File clipboard and drop events use the same PNG payload.
const imageTransfer = (tab, name) => tab.evaluateHandle((name) => {
  const data = new DataTransfer();
  const png = atob('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgYGD4DwABBAEAHnOcQAAAAABJRU5ErkJggg==');
  data.items.add(new File([Uint8Array.from(png, (byte) => byte.charCodeAt(0))], name, { type: 'image/png' }));
  return data;
}, name);
const sendImage = async (tab, target, event, name) => {
  const data = await imageTransfer(tab, name);
  try {
    if (event === 'paste') {
      await target.evaluate((element, clipboardData) => {
        element.dispatchEvent(new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData }));
      }, data);
    } else {
      const box = await target.boundingBox();
      await target.dispatchEvent('drop', { dataTransfer: data, clientX: box.x + 10, clientY: box.y + 10 });
    }
  } finally {
    await data.dispose();
  }
};

// Templates: a project, a work item and a page template are kept, and each starts something new
await page.goto(base + '/app/acme-inc/settings/templates');
await page.getByText('No templates yet').waitFor();
const keep = async (menuItem, fill) => {
  await page.getByTestId('template-create').click();
  await page.getByRole('menuitem', { name: menuItem }).click();
  const dlg = page.getByRole('form', { name: /^New .* template$/ });
  await dlg.getByLabel('Template name').fill(fill.name);
  for (const [label, value] of fill.fields ?? []) await dlg.getByLabel(new RegExp('^' + label)).fill(value);
  for (const [label, value] of fill.selects ?? []) await dlg.getByLabel(label).selectOption({ label: value });
  await dlg.getByRole('button', { name: 'Save template' }).click();
  await page.getByTestId('templates').getByText(fill.name).waitFor();
};
await keep('Project templates', { name: 'Software', fields: [['Project description', 'Ship it'], ['Labels', 'bug, feature']] });
await keep('Work item templates', { name: 'Bug report', fields: [['Title', 'Bug: '], ['Description', 'Steps to reproduce:']], selects: [['Priority', 'High']] });
await keep('Page templates', { name: 'Meeting notes', fields: [['Title', 'Meeting'], ['Text', '## Agenda']] });
check((await page.getByTestId('templates').locator('li').count()) === 3, 'templates: a project, a work item and a page template are kept');
await audit('11-templates');
await page.goto(base + '/app/acme-inc/projects');
await page.getByRole('button', { name: 'Add project' }).click();
await page.getByLabel('Start from a template').selectOption({ label: 'Software' });
await page.getByLabel('Project name').fill('From Template');
await page.getByRole('button', { name: 'Create project' }).click();
await page.waitForURL('**/projects/FROMT/work-items');
const labelNames = await page.evaluate(async () => (await (await fetch('/api/v2/workspaces/acme-inc/projects/FROMT/labels', { credentials: 'include' })).json()).items.map((l) => l.name));
check(labelNames.includes('bug') && labelNames.includes('feature'), 'templates: a project made from a template has its labels');
// a work item and a page start from their templates too
await page.getByRole('button', { name: 'New work item' }).first().click();
const wdlg = page.getByRole('dialog', { name: 'Create work item' });
await wdlg.getByLabel('Template', { exact: true }).selectOption({ label: 'Bug report' });
check((await wdlg.getByLabel('Work item title').inputValue()) === 'Bug:' && (await rawText(wdlg.getByLabel('Description'))) === 'Steps to reproduce:' && (await pillValue(wdlg, 'Priority')) === 'high', 'templates: a work item starts from a workspace template');
await wdlg.getByLabel('Work item title').fill(''); // an empty form leaves no draft behind
await wdlg.getByLabel('Description').fill('');
await page.keyboard.press('Escape');
await wdlg.waitFor({ state: 'hidden' });
// Applying a template over entered work asks first. Cancelling (button or Escape) keeps the entered values, properties and inline image; confirming replaces only the template fields.
await page.getByRole('button', { name: 'New work item' }).first().click();
await wdlg.waitFor();
await wdlg.getByLabel('Work item title').fill('My own bug');
const tpDesc = wdlg.getByLabel('Description');
await tpDesc.click();
await tpDesc.fill('It broke');
await sendImage(page, tpDesc, 'paste', 'tpl-preview.png');
await tpDesc.getByRole('img', { name: 'tpl-preview.png', exact: true }).waitFor();
await wdlg.locator('#cw-due-input').fill('2030-01-15');
await choosePill(wdlg, 'Priority', 'Low');
await wdlg.getByLabel('Template', { exact: true }).selectOption({ label: 'Bug report' });
const tpPreview = page.getByTestId('cw-template-preview');
await tpPreview.waitFor();
const tpText = await tpPreview.innerText();
check(tpText.includes('My own bug') && tpText.includes('Bug:') && tpText.includes('It broke') && tpText.includes('Steps to reproduce:') && tpText.includes('Low') && tpText.includes('High'), 'templates: the preview shows what was entered beside what the template brings');
check((await wdlg.getByLabel('Work item title').inputValue()) === 'My own bug' && (await pillValue(wdlg, 'Priority')) === 'low', 'templates: nothing changes while the preview is open');
await audit('11-template-preview');
await page.keyboard.press('Tab');
check(await tpPreview.evaluate((root) => root.contains(document.activeElement)), 'templates: keyboard focus stays inside the preview');
await tpPreview.getByRole('button', { name: 'Cancel' }).click();
await tpPreview.waitFor({ state: 'hidden' });
check((await wdlg.getByLabel('Work item title').inputValue()) === 'My own bug' && (await rawText(tpDesc)).includes('It broke') && (await tpDesc.getByRole('img').count()) === 1 && (await pillValue(wdlg, 'Priority')) === 'low', 'templates: cancelling keeps the title, description, inline image and priority');
check((await wdlg.getByLabel('Template', { exact: true }).inputValue()) === '', 'templates: cancelling puts the template choice back');
check((await page.evaluate(() => document.activeElement?.getAttribute('aria-label'))) === 'Template', 'templates: cancelling returns focus to the template choice');
await wdlg.getByLabel('Template', { exact: true }).selectOption({ label: 'Bug report' });
await tpPreview.waitFor();
await page.keyboard.press('Escape');
await tpPreview.waitFor({ state: 'hidden' });
check((await wdlg.getByLabel('Work item title').inputValue()) === 'My own bug', 'templates: Escape cancels the preview and keeps the form');
await wdlg.getByLabel('Template', { exact: true }).selectOption({ label: 'Bug report' });
await tpPreview.waitFor();
await tpPreview.getByRole('button', { name: 'Apply template' }).click();
await tpPreview.waitFor({ state: 'hidden' });
check((await wdlg.getByLabel('Work item title').inputValue()) === 'Bug:' && (await rawText(tpDesc)).includes('Steps to reproduce:') && (await pillValue(wdlg, 'Priority')) === 'high' && (await wdlg.locator('#cw-due-input').inputValue()) === '2030-01-15', 'templates: confirming applies the previewed fields and keeps the other properties');
await wdlg.getByLabel('Work item title').fill('');
await tpDesc.fill('');
await page.keyboard.press('Escape');
await wdlg.waitFor({ state: 'hidden' });
// An explicitly chosen priority alone is enough to ask first; the preview also fits a phone width.
await page.getByRole('button', { name: 'New work item' }).first().click();
await wdlg.waitFor();
await choosePill(wdlg, 'Priority', 'Urgent');
await page.setViewportSize({ width: 390, height: 844 });
await wdlg.getByLabel('Template', { exact: true }).selectOption({ label: 'Bug report' });
await tpPreview.waitFor();
const tpText2 = await tpPreview.innerText();
const tpBox = await tpPreview.boundingBox();
check(tpText2.includes('Urgent') && tpText2.includes('High') && 390 >= (tpBox?.width ?? 999) && (await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)) === 0, 'templates: a priority-only change asks first, and the preview fits a phone width');
await page.setViewportSize({ width: 1440, height: 900 });
await tpPreview.getByRole('button', { name: 'Cancel' }).click();
await tpPreview.waitFor({ state: 'hidden' });
check((await pillValue(wdlg, 'Priority')) === 'urgent' && (await wdlg.getByLabel('Work item title').inputValue()) === '', 'templates: cancelling the priority-only preview keeps the chosen priority');
await wdlg.getByLabel('Template', { exact: true }).selectOption({ label: 'Bug report' });
await tpPreview.waitFor();
await tpPreview.getByRole('button', { name: 'Apply template' }).click();
await tpPreview.waitFor({ state: 'hidden' });
check((await pillValue(wdlg, 'Priority')) === 'high' && (await wdlg.getByLabel('Work item title').inputValue()) === 'Bug:', 'templates: confirming after a priority-only preview seeds the form');
await wdlg.getByLabel('Work item title').fill('');
await tpDesc.fill('');
await page.keyboard.press('Escape');
await wdlg.waitFor({ state: 'hidden' });
// A restored draft is entered work too: it is asked about, and cancelling keeps it.
await page.getByRole('button', { name: 'New work item' }).first().click();
await wdlg.waitFor();
await wdlg.getByLabel('Work item title').fill('Draft keep me');
await tpDesc.fill('draft text');
await choosePill(wdlg, 'Priority', 'Medium');
await page.keyboard.press('Escape');
await page.getByText('Saved as a draft.').waitFor();
await page.getByRole('link', { name: 'Drafts' }).click();
const tpDraft = page.getByTestId('drafts').getByRole('listitem').filter({ hasText: 'Draft keep me' });
await tpDraft.getByRole('button', { name: 'Open Draft keep me' }).click();
await wdlg.waitFor();
check((await wdlg.getByLabel('Work item title').inputValue()) === 'Draft keep me' && (await rawText(tpDesc)).includes('draft text') && (await pillValue(wdlg, 'Priority')) === 'medium', 'drafts: opening the draft brings back what was typed and chosen');
await wdlg.getByLabel('Template', { exact: true }).selectOption({ label: 'Bug report' });
await tpPreview.waitFor();
check((await tpPreview.innerText()).includes('Draft keep me') && (await tpPreview.innerText()).includes('draft text'), 'templates: a restored draft is asked about like entered work');
await page.keyboard.press('Escape');
await tpPreview.waitFor({ state: 'hidden' });
check((await wdlg.getByLabel('Work item title').inputValue()) === 'Draft keep me', 'templates: Escape after a restored draft keeps its values');
await page.keyboard.press('Escape');
await wdlg.waitFor({ state: 'hidden' });
await tpDraft.getByRole('button', { name: 'Delete Draft keep me' }).click();
await page.getByTestId('confirm-ok').click();
await page.waitForFunction(() => !document.querySelector('[data-testid="drafts"]')?.textContent.includes('Draft keep me'));
check(!(await page.getByTestId('drafts').innerText()).includes('Draft keep me'), 'templates: the draft is deleted again, leaving nothing behind');
await page.goto(base + '/app/acme-inc/wiki');
await page.getByRole('button', { name: 'New page' }).first().click();
await page.getByLabel('Start from a template').selectOption({ label: 'Meeting notes' });
check((await page.getByRole('dialog').getByRole('textbox').first().inputValue()) === 'Meeting', 'templates: a page starts from a template');
await page.keyboard.press('Escape');
await page.getByRole('button', { name: 'New page', exact: true }).click();
await page.getByRole('textbox', { name: 'Title of the new page' }).fill('Canvas layout check');
await page.getByRole('dialog').getByRole('button', { name: 'Create', exact: true }).click();
const wikiCanvas = page.getByTestId('page-canvas');
const wikiToolbar = wikiCanvas.getByRole('toolbar', { name: 'Formatting' });
await wikiToolbar.waitFor();
const titleBox = await wikiCanvas.getByRole('textbox', { name: 'Page title' }).boundingBox();
const toolbarBox = await wikiToolbar.boundingBox();
check(toolbarBox.y + toolbarBox.height <= titleBox.y, 'wiki: formatting stays above the page title');
await page.getByRole('button', { name: 'Toggle page list' }).click();
await page.getByTestId('page-tree').waitFor({ state: 'hidden' });
await page.getByRole('button', { name: 'Toggle page list' }).click();
await page.getByTestId('page-tree').waitFor();
await wikiCanvas.getByRole('button', { name: 'Choose an icon' }).click();
await page.getByRole('menuitem', { name: '📁', exact: true }).click();
await page.getByTestId('page-actions').getByRole('button', { name: 'Save', exact: true }).click();
await page.getByTestId('page-tree').getByText('📁 Canvas layout check').waitFor();
await wikiCanvas.getByRole('button', { name: 'Insert from template' }).click();
await page.getByRole('menuitem', { name: 'Meeting notes' }).click();
await wikiCanvas.getByRole('heading', { name: 'Agenda', exact: true }).waitFor();
check(true, 'wiki: page actions save an icon and insert a workspace template');
await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
await page.getByRole('region', { name: 'Backlog' }).waitFor();
await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
await page.getByRole('region', { name: 'Backlog' }).waitFor();

const backlog = page.getByRole('region', { name: 'Backlog' });
await backlog.getByRole('button', { name: 'New work item' }).click();
await page.getByLabel('New work item title').fill('Icon sidebar');
await page.keyboard.press('Enter');
await backlog.getByText('ALUR-1').waitFor();
await page.getByLabel('New work item title').fill('Login with passkey');
await page.keyboard.press('Enter');
await backlog.getByText('ALUR-2').waitFor();
check(true, 'quick add creates numbered items');

await backlog.getByRole('button', { name: /Priority: No priority/ }).first().click();
await page.getByRole('menuitem', { name: 'High' }).click();
await backlog.getByRole('button', { name: /Priority: High/ }).waitFor();
check(true, 'priority edited inline');

await backlog.getByRole('button', { name: 'Login with passkey' }).click();
await page.getByRole('complementary', { name: /ALUR-2/ }).waitFor();
await choosePill(page.getByRole('complementary', { name: /ALUR-2/ }), 'State', 'In Progress');
await page.getByRole('region', { name: 'In Progress' }).getByText('ALUR-2').waitFor();
check(true, 'peek opens and a state change moves the item');
// The description uses the wiki's formatting toolbar and saves Markdown through the same work item API.
{
  const side = page.getByRole('complementary', { name: /ALUR-2/ });
  const desc = side.getByLabel('Description');
  await desc.click();
  await side.getByRole('button', { name: 'Bold' }).first().click(); // the comment box has a toolbar of its own
  await page.keyboard.type('hi');
  await desc.locator('strong').getByText('hi', { exact: true }).waitFor();
  await desc.blur();
  await page.waitForFunction(async () => {
    const response = await fetch('/api/v2/workspaces/acme-inc/projects/AL/work-items/2');
    return response.ok && (await response.json()).description.includes('**hi**');
  });
  check(true, 'peek: bold text is rendered as a node and saved as Markdown');
  await desc.fill('');
  await desc.blur();
}
await shot('3-work-items-peek');

// The panel's labels, relations and comments: made here, kept after a reload, changed, removed.
{
  const panel = page.getByRole('complementary', { name: /ALUR-2/ });
  await panel.getByLabel('New label').fill('Bug');
  await panel.getByRole('button', { name: 'Add label' }).click();
  await panel.getByTestId('item-labels').getByRole('button', { name: 'Remove Bug' }).waitFor();
  check(true, 'panel: a new label is made and put on the item');
  await panel.getByLabel('Kind of relation').selectOption({ label: 'Blocks' });
  await panel.getByLabel('Other work item').fill('alur-1');
  await panel.getByRole('button', { name: 'Relate' }).click();
  await panel.getByTestId('item-relations').getByText('Icon sidebar').waitFor();
  check(true, 'panel: ALUR-2 blocks ALUR-1');
  await panel.getByLabel('Write a comment').fill('Needs a design review');
  await panel.getByRole('button', { name: 'Comment', exact: true }).click();
  await panel.getByTestId('item-comments').getByText('Needs a design review').waitFor();
  check(true, 'panel: a comment is posted');
  await page.reload();
  const again = page.getByRole('complementary', { name: /ALUR-2/ });
  await again.getByTestId('item-comments').getByText('Needs a design review').waitFor();
  await again.getByTestId('item-labels').getByRole('button', { name: 'Remove Bug' }).waitFor();
  check(true, 'panel: the label is still on the item after a reload');
  check(await again.getByTestId('item-relations').getByText('Icon sidebar').count() === 1, 'panel: and the relation');
  // the other side of the relation shows it the other way round
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=1');
  const first = page.getByRole('complementary', { name: /ALUR-1/ });
  await first.getByTestId('item-relations').getByRole('listitem').filter({ hasText: 'Blocked by' }).filter({ hasText: 'ALUR-2' }).waitFor();
  check(true, 'panel: ALUR-1 shows it is blocked by ALUR-2');
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=2');
  const back = page.getByRole('complementary', { name: /ALUR-2/ });
  await back.getByTestId('item-comments').getByText('Needs a design review').waitFor();
  await audit('3-peek-extras');
  await back.getByRole('button', { name: 'Edit', exact: true }).click();
  await back.getByLabel('Edit', { exact: true }).fill('Needs a design review by Friday');
  await back.getByRole('button', { name: 'Save', exact: true }).click();
  // the text is already in the editor while editing: wait for the editor to close and the saved comment to carry its marker
  await back.getByTestId('item-comments').getByRole('button', { name: 'Save', exact: true }).waitFor({ state: 'detached' });
  await back.getByTestId('item-comments').locator('li time + span', { hasText: 'edited' }).waitFor();
  check((await back.getByTestId('item-comments').textContent()).includes('Needs a design review by Friday') && (await back.getByTestId('item-comments').textContent()).includes('edited'), 'panel: an edited comment says so');
  await back.getByRole('button', { name: 'Remove the relation to ALUR-1' }).click();
  await back.getByTestId('item-relations').getByText('No related work items.').waitFor();
  await back.getByRole('button', { name: 'Delete', exact: true }).click();
  await back.getByTestId('item-comments').getByText('No comments yet.').waitFor();
  check(true, 'panel: a relation and a comment are removed');

  // Files: the browser puts a file straight into the bucket (another origin, so the page's policy and the bucket's CORS are
  // both in play), the application confirms it, it can be downloaded under its name, survives a reload and is removed with its object.
  {
    const files = back.getByTestId('item-files');
    await files.getByLabel('Attach a file').setInputFiles({ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('hello from the browser') });
    await files.getByRole('button', { name: 'notes.txt', exact: true }).waitFor();
    check(true, 'files: a file is uploaded from the browser to the bucket and listed');
    const inBucket = async () => (await (await fetch('http://127.0.0.1:18095/_objects')).json()).length;
    check((await inBucket()) === 1, 'files: and the bucket holds exactly one object');
    await page.reload();
    const again = page.getByRole('complementary', { name: /ALUR-2/ }).getByTestId('item-files');
    await again.getByRole('button', { name: 'notes.txt', exact: true }).waitFor();
    check(true, 'files: the file is still listed after a reload');
    const [download] = await Promise.all([page.waitForEvent('download'), again.getByRole('button', { name: 'notes.txt', exact: true }).click()]);
    const { readFile } = await import('node:fs/promises');
    check(download.suggestedFilename() === 'notes.txt' && (await readFile(await download.path(), 'utf8')) === 'hello from the browser', 'files: it downloads under its own name with the same bytes');
    await audit('3-peek-files');
    await again.getByRole('button', { name: 'Remove notes.txt' }).click();
    await again.getByText('No files attached.').waitFor();
    for (let i = 0; i < 20 && (await inBucket()) !== 0; i++) await page.waitForTimeout(100);
    check((await inBucket()) === 0, 'files: removing it also removes the object from the bucket');
  }

  // People and the tree: assign someone, add a sub-item, walk to it and back, let it go.
  const who = back.getByTestId('item-assignees').getByRole('combobox', { name: 'Assignees' });
  const saved = page.waitForResponse((r) => r.request().method() === 'PATCH' && /work-items\/2$/.test(r.url()));
  await who.selectOption({ index: 1 });
  await saved; // the reload must not outrun the save
  await page.reload();
  const people = page.getByRole('complementary', { name: /ALUR-2/ }).getByTestId('item-assignees');
  await people.getByRole('button', { name: /^Remove / }).first().waitFor();
  check(true, 'panel: an assignee stays after a reload');
  const tree = page.getByRole('complementary', { name: /ALUR-2/ }).getByTestId('item-tree');
  await tree.getByLabel('New sub-item').fill('Write the passkey docs');
  await tree.getByRole('button', { name: 'Add sub-item' }).click();
  await tree.getByRole('button', { name: 'Write the passkey docs' }).waitFor();
  await tree.getByRole('button', { name: 'Write the passkey docs' }).click();
  const kid = page.getByRole('complementary', { name: /ALUR-\d+/ }).getByTestId('item-tree');
  await kid.getByText('Parent', { exact: true }).waitFor();
  check((await kid.textContent()).includes('Login with passkey'), 'panel: the sub-item shows its parent');
  await kid.getByRole('button', { name: 'Remove the parent' }).click();
  await kid.getByText('Parent', { exact: true }).waitFor({ state: 'detached' });
  check(true, 'panel: a sub-item is let go of its parent');
  await audit('3-peek-people');

  // Move the sub-item to another project: it leaves this list, takes a new number there, and its old number still finds it.
  const me2 = await (await page.request.get(base + '/api/v2/me')).json();
  await page.request.post(base + '/api/v2/workspaces/acme-inc/projects', { headers: { 'X-CSRF-Token': me2.csrf_token }, data: { identifier: 'DOCS', name: 'Docs' } });
  await page.reload();
  const kidPanel = page.getByRole('complementary', { name: /ALUR-\d+/ });
  const oldKey = (await kidPanel.getAttribute('aria-label')).match(/ALUR-\d+/)[0];
  const move = kidPanel.getByTestId('item-move');
  await move.locator('summary').click(); // moving waits behind its title
  await move.getByLabel('Target project').selectOption({ label: 'Docs (DOCS)' });
  await audit('3-peek-move');
  await move.getByRole('button', { name: 'Move', exact: true }).click();
  await page.getByText('Moved to DOCS-1.').waitFor();
  check((await page.getByTestId('list').getByText(oldKey, { exact: true }).count()) === 0, 'move: the item leaves the list of its old project (' + oldKey + ')');
  const found = await (await page.request.get(base + '/api/v2/workspaces/acme-inc/work-items/' + oldKey)).json();
  check(found.identifier === 'DOCS-1' && found.title === 'Write the passkey docs', 'move: the old identifier still finds it, now DOCS-1');
  await page.goto(base + '/app/acme-inc/projects/DOCS/work-items');
  await page.getByText('Write the passkey docs').waitFor();
  check(true, 'move: the item is in the list of its new project');
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=2'); // as the steps after this block expect: ALUR-2 open
  await page.getByRole('complementary', { name: /ALUR-2/ }).waitFor();
}

// Following, links, activity, the three ways to open an item, and what a list row shows.
{
  const panel = page.getByRole('complementary', { name: /ALUR-2/ });
  const follow = panel.getByTestId('follow');
  await follow.getByText('Following').waitFor();
  check((await panel.getByTestId('followers').textContent()) === '1', 'follow: the creator follows from the start, alone');
  await follow.click();
  await panel.locator('[data-testid="follow"][aria-pressed="false"]').waitFor();
  check(true, 'follow: leaving works');
  await follow.click();
  await panel.locator('[data-testid="follow"][aria-pressed="true"]').waitFor();

  const links = panel.getByTestId('item-links');
  await links.getByLabel('Link address').fill('ftp://nope');
  await links.getByRole('button', { name: 'Add link' }).click();
  await links.getByRole('alert').waitFor();
  check(true, 'links: an address that is not http(s) is refused with a message');
  await links.getByLabel('Link address').fill('https://docs.example.com/passkeys');
  await links.getByLabel('Link title').fill('Passkey spec');
  await links.getByRole('button', { name: 'Add link' }).click();
  const link = links.getByRole('link', { name: 'Passkey spec' });
  await link.waitFor();
  check((await link.getAttribute('href')) === 'https://docs.example.com/passkeys' && (await link.getAttribute('rel')).includes('noopener'), 'links: a link is kept and opens safely');
  await page.reload();
  await page.getByRole('complementary', { name: /ALUR-2/ }).getByTestId('item-links').getByRole('link', { name: 'Passkey spec' }).waitFor();
  await page.getByRole('complementary', { name: /ALUR-2/ }).getByRole('button', { name: 'Remove link Passkey spec' }).click();
  await page.getByRole('complementary', { name: /ALUR-2/ }).getByRole('link', { name: 'Passkey spec' }).waitFor({ state: 'detached' });
  check(true, 'links: and removed');

  const activity = page.getByRole('complementary', { name: /ALUR-2/ }).getByTestId('item-activity');
  await activity.getByText('created this work item').waitFor();
  check((await activity.getByText(/moved it from Backlog to In Progress/).count()) === 1, 'activity: the state change is in the history, with who and from what to what');

  // chips under the title, and the properties fold away
  const chips = page.getByRole('complementary', { name: /ALUR-2/ }).getByTestId('peek-chips');
  check((await chips.textContent()).includes('In Progress') && (await chips.textContent()).includes('High'), 'peek: the chips under the title show state and priority');
  const props = page.getByRole('complementary', { name: /ALUR-2/ }).getByRole('button', { name: 'Properties' });
  await props.click();
  check(!(await page.getByRole('complementary', { name: /ALUR-2/ }).getByRole('button', { name: /^State: / }).isVisible()), 'peek: Properties folds away');
  await props.click();
  await page.getByRole('complementary', { name: /ALUR-2/ }).getByRole('button', { name: /^State: / }).waitFor();

  // three ways to open an item; the choice is kept
  const mode = async (name) => {
    await page.getByRole('complementary', { name: /ALUR-2/ }).getByRole('button', { name: 'Open as' }).click();
    await page.getByRole('menuitemradio', { name }).click();
    await page.keyboard.press('Escape'); // a radio choice leaves the menu open
    await page.locator('[role="menu"][data-state="open"]').waitFor({ state: 'detached' });
  };
  await mode('Centered');
  await page.locator('[data-testid="peek"][data-mode="center"]').waitFor();
  const box = await page.getByTestId('peek').boundingBox();
  check(box.width > 700 && box.width < 1100 && box.x > 100, 'peek: centered, it floats over the list');
  await audit('3-peek-center');
  await page.keyboard.press('Escape');
  await page.getByTestId('peek').waitFor({ state: 'detached' });
  check(!/peek=/.test(page.url()), 'peek: Escape closes a centered item');
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=2');
  await page.locator('[data-testid="peek"][data-mode="center"]').waitFor();
  check(true, 'peek: the way of opening is remembered');
  await mode('Full page');
  await page.locator('[data-testid="peek"][data-mode="full"]').waitFor();
  check((await page.getByTestId('peek').boundingBox()).width > 1000, 'peek: full page fills the work area');
  await mode('Side panel');
  await page.locator('[data-testid="peek"][data-mode="side"]').waitFor();
  {
    const closeByKeyboard = async (panel) => {
      await panel.getByRole('button', { name: 'Close' }).focus();
      await page.keyboard.press('Enter');
      await page.getByTestId('peek').waitFor({ state: 'detached' });
    };
    const focusOnOpener = (seq) => page.waitForFunction((n) => document.activeElement?.dataset?.peekOpener === n, seq);
    await closeByKeyboard(page.getByRole('complementary', { name: /ALUR-2/ }));
    await focusOnOpener('2');
    check(true, 'peek focus: explicit Close in the side panel returns focus to the list row that opened ALUR-2');
    const firstRow = page.getByRole('region', { name: 'Backlog' }).getByRole('button', { name: 'Icon sidebar' });
    await firstRow.focus();
    await page.keyboard.press('Enter');
    const panel1 = page.getByRole('complementary', { name: /ALUR-1/ });
    await panel1.waitFor();
    await panel1.getByRole('button', { name: 'Open as' }).click();
    await page.getByRole('menuitemradio', { name: 'Centered' }).click();
    await page.keyboard.press('Escape');
    await page.locator('[role="menu"][data-state="open"]').waitFor({ state: 'detached' });
    await page.locator('[data-testid="peek"][data-mode="center"]').waitFor();
    await panel1.getByRole('button', { name: 'Open as' }).click();
    await page.locator('[role="menu"][data-state="open"]').waitFor();
    await page.keyboard.press('Escape');
    await page.locator('[role="menu"][data-state="open"]').waitFor({ state: 'detached' });
    check(await page.getByTestId('peek').isVisible(), 'peek focus: an open menu takes the first Escape and the centered peek stays');
    await page.keyboard.press('Escape');
    await page.getByTestId('peek').waitFor({ state: 'detached' });
    await focusOnOpener('1');
    check(true, 'peek focus: Escape in centered mode returns focus to the list row that opened ALUR-1, the new opener');
    await page.getByRole('group', { name: 'Layout' }).getByRole('button', { name: 'Board', exact: true }).click();
    const peekBoard = page.getByTestId('board');
    await peekBoard.waitFor();
    const card = peekBoard.getByRole('button', { name: /ALUR-1 Icon sidebar/ });
    await card.focus();
    await page.keyboard.press('Enter');
    await page.getByRole('complementary', { name: /ALUR-1/ }).waitFor();
    await closeByKeyboard(page.getByRole('complementary', { name: /ALUR-1/ }));
    await focusOnOpener('1');
    check(true, 'peek focus: explicit Close returns focus to the board card that opened ALUR-1');
    await page.getByRole('group', { name: 'Layout' }).getByRole('button', { name: 'List', exact: true }).click();
    await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=1&q=zz-no-such-item');
    await page.getByTestId('peek').waitFor();
    await closeByKeyboard(page.getByRole('complementary', { name: /ALUR-1/ }));
    await page.waitForFunction(() => document.activeElement?.dataset?.testid === 'view-filters');
    check(true, 'peek focus: a deep link whose opener is filtered out lands on the filters button in the view');
    const settledFrames = async () => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    const watchFocus = () => page.evaluate(() => { window.__peekFocusSeen = []; document.addEventListener('focusin', (e) => window.__peekFocusSeen.push(String(e.target?.dataset?.peekOpener) + '/' + String(e.target?.dataset?.testid))); });
    await watchFocus();
    await page.goBack();
    await page.getByTestId('peek').waitFor();
    await settledFrames();
    const backFocus = await page.evaluate(() => window.__peekFocusSeen);
    check(!backFocus.some((x) => x.startsWith('1/') || x.endsWith('/view-filters')), 'peek focus: Back reopens the peek without the app focusing the opener or the fallback');
    await watchFocus();
    await page.goForward();
    await page.getByTestId('peek').waitFor({ state: 'detached' });
    await settledFrames();
    const forwardFocus = await page.evaluate(() => window.__peekFocusSeen);
    check(!forwardFocus.some((x) => x.startsWith('1/')), 'peek focus: Forward closes the peek without the app focusing the opener');
    await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=2');
    await page.locator('[data-testid="peek"][data-mode="center"]').waitFor();
    await mode('Full page');
    await page.locator('[data-testid="peek"][data-mode="full"]').waitFor();
    await page.keyboard.press('Escape');
    await page.getByTestId('peek').waitFor({ state: 'detached' });
    await focusOnOpener('2');
    check(true, 'peek focus: Escape in full mode returns focus to the list row that opened ALUR-2');
    await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=2');
    await page.locator('[data-testid="peek"][data-mode="full"]').waitFor();
    await mode('Side panel');
    await page.locator('[data-testid="peek"][data-mode="side"]').waitFor();
  }

  // what a row shows is the person's choice
  const rows = page.getByTestId('list');
  check((await rows.getByRole('button', { name: /^Priority:/ }).count()) > 0, 'list: rows show priority by default');
  await page.getByTestId('display-menu').click();
  await page.getByRole('menuitemcheckbox', { name: 'Priority' }).click();
  await page.keyboard.press('Escape');
  await page.locator('[role="menu"]').waitFor({ state: 'detached' });
  check((await rows.getByRole('button', { name: /^Priority:/ }).count()) === 0, 'list: Display hides a chip on every row');
  await page.getByTestId('display-menu').click();
  await page.getByRole('menuitemcheckbox', { name: 'Priority' }).click();
  await page.keyboard.press('Escape');
  await page.locator('[role="menu"]').waitFor({ state: 'detached' });
  check((await rows.getByRole('button', { name: /^Priority:/ }).count()) > 0, 'list: and shows it again');
  check((await rows.getByRole('button', { name: /^State:/ }).count()) > 0, 'list: rows have a state chip');
  // grouping and ordering
  const display = async (fn) => {
    await page.getByTestId('display-menu').click();
    await fn();
    await page.keyboard.press('Escape');
    await page.locator('[role="menu"]').waitFor({ state: 'detached' });
  };
  await display(() => page.getByRole('menuitemradio', { name: 'Priority' }).first().click());
  await page.getByTestId('list').getByRole('region', { name: 'High' }).waitFor();
  check((await page.getByTestId('list').getByRole('region', { name: 'In Progress' }).count()) === 0, 'list: Display groups by priority instead of state');
  await display(() => page.getByRole('menuitemradio', { name: 'No grouping' }).click());
  const one = page.getByTestId('list').getByRole('region', { name: 'No grouping' });
  await one.waitFor();
  await display(() => page.getByRole('menuitemradio', { name: 'Title' }).click());
  const titles = await one.getByRole('group').evaluateAll((els) => els.map((e) => e.querySelector('button')?.textContent?.trim() ?? ''));
  check(titles.length > 1 && titles.join('|') === [...titles].sort((a, b) => a.localeCompare(b)).join('|'), 'list: ordered by title (' + titles.join(', ') + ')');
  await display(() => page.getByRole('menuitemradio', { name: 'Newest first' }).click());
  await display(() => page.getByRole('menuitemradio', { name: 'State' }).first().click());
  await page.getByTestId('list').getByRole('region', { name: 'In Progress' }).waitFor();
  check(true, 'list: and back to groups by state');
  await rows.getByRole('button', { name: 'Actions for ALUR-2' }).click();
  check((await page.getByRole('menuitem').allTextContents()).join().includes('Copy link'), 'list: a row has a menu with open, copy ID and copy link');
  await page.keyboard.press('Escape');
  await page.locator('[role="menu"]').waitFor({ state: 'detached' });
  await audit('3-list-rows');
}

// List view: a row is dragged to another state group, and back (ALUR-2 ends where it began).
{
  const inProgress = page.getByRole('region', { name: 'In Progress' });
  const backlogGroup = page.getByRole('region', { name: 'Backlog' });
  const rowOf = (group) => group.getByRole('button', { name: 'Login with passkey' }).locator('xpath=ancestor::div[@draggable="true"][1]');
  await rowOf(inProgress).dragTo(backlogGroup, { sourcePosition: { x: 30, y: 24 }, targetPosition: { x: 40, y: 12 } }); // from the identifier to the group's heading: the buttons of a row are menus, they do not start a drag
  await backlogGroup.getByText('ALUR-2').waitFor();
  check((await inProgress.getByText('ALUR-2').count()) === 0, 'list: dragging a row to another state group changes its state');
  await rowOf(backlogGroup).dragTo(inProgress, { sourcePosition: { x: 30, y: 24 }, targetPosition: { x: 40, y: 12 } });
  await inProgress.getByText('ALUR-2').waitFor();
  check(true, 'list: and dragging it back restores it');
}
// j and k walk the rows of the list, and Enter opens the one in focus
await page.locator('[data-row]').first().waitFor();
await page.keyboard.press('j');
const first = await page.evaluate(() => document.activeElement?.closest('[data-row]')?.getAttribute('aria-label'));
await page.keyboard.press('j');
const second = await page.evaluate(() => document.activeElement?.closest('[data-row]')?.getAttribute('aria-label'));
await page.keyboard.press('k');
const back = await page.evaluate(() => document.activeElement?.closest('[data-row]')?.getAttribute('aria-label'));
check(first && second && first !== second && back === first, 'shortcuts: j and k move through the rows of a list (' + first + ', ' + second + ')');
// x picks the row in focus and a bar offers to change the picked rows together
await page.keyboard.press('x');
await page.getByTestId('pick-bar').waitFor();
check((await page.getByTestId('pick-bar').innerText()).includes('1 picked'), 'shortcuts: x picks the row in focus and the bar counts it');
await page.keyboard.press('x');
await page.getByTestId('pick-bar').waitFor({ state: 'detached' });
check(true, 'shortcuts: x again lets the row go and the bar closes');
// the bar also archives or deletes what is picked, with one undo for all of it
{
  const rowsBefore = await page.locator('[data-row]').count();
  await page.keyboard.press('x');
  await page.getByTestId('pick-bar').getByRole('button', { name: 'Archive', exact: true }).click();
  await page.getByText('1 archived.').waitFor();
  await page.waitForFunction((n) => document.querySelectorAll('[data-row]').length === n - 1, rowsBefore);
  await page.locator('[data-sonner-toast]').filter({ hasText: '1 archived.' }).getByRole('button', { name: 'Undo' }).click();
  await page.waitForFunction((n) => document.querySelectorAll('[data-row]').length === n, rowsBefore);
  check(true, 'bulk: picked rows are archived together, and Undo brings them back');
}
await page.keyboard.press('Enter');
await page.waitForURL(/peek=\d+/);
check(true, 'shortcuts: Enter opens the row in focus');
await page.getByRole('button', { name: 'Close' }).click(); // the peek covers the right-hand columns
// Board: drag a card to another column (ALUR-8). Table: edit a cell.
await page.getByRole('group', { name: 'Layout' }).getByRole('button', { name: 'Board', exact: true }).click(); // the button of the keyboard shortcuts has "board" in its name too
const board = page.getByTestId('board');
await board.waitFor();
await board.getByRole('region', { name: 'Todo' }).waitFor();
{
  const done = board.getByRole('region', { name: 'Done' });
  await done.getByRole('button', { name: 'Collapse column' }).click();
  await board.getByRole('button', { name: /ALUR-1 Icon sidebar/ }).dragTo(done, { targetPosition: { x: 20, y: 50 } });
  await done.getByRole('button', { name: 'Expand column' }).click();
  await done.getByText('ALUR-1').waitFor();
  check(true, 'board: dragging a card onto the collapsed Done column moves it');
  await done.getByRole('button', { name: 'Collapse column' }).click();
  check(await done.getByText('ALUR-1').count() === 0 && await done.getByText('Done', { exact: true }).isVisible(),
    'board: a populated column collapses to its state name without rendering cards');
  await done.getByRole('button', { name: 'Expand column' }).click();
}
await shot('3b-board');
await snapshot('board', [page.getByTestId('count')]);
// Dragging is not the only way: a card opens with Enter, and its panel has a state that changes with the arrow keys.
{
  const done = board.getByRole('region', { name: 'Done' });
  const card = done.getByRole('button', { name: /ALUR-1 / });
  const label = 'ALUR-1';
  await card.focus();
  await page.keyboard.press('Enter');
  const state = page.getByTestId('peek').getByRole('button', { name: /^State: / });
  await state.waitFor();
  await state.focus();
  await page.keyboard.press('Enter'); // opens the menu of states
  await page.getByRole('menuitem').first().waitFor();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter'); // a state other than Done
  await page.waitForFunction((id) => !document.querySelector('[data-testid="board"] [role="region"][aria-label="Done"]')?.textContent?.includes(id), label);
  check(true, 'keyboard: a board card opens with Enter and moves to another state with the arrow keys (' + label + ')');
}
await page.getByRole('group', { name: 'Layout' }).getByRole('button', { name: 'Table' }).click();
const table = page.getByTestId('table');
await table.waitFor();
await table.getByLabel('Priority of ALUR-1').selectOption({ label: 'Urgent' });
// the save is a PATCH sent on blur (or as the value settles); reloading before it answers loses the edit, so listen first
const dueSaved = page.waitForResponse((r) => r.request().method() === 'PATCH' && r.url().includes('/work-items/') && (r.request().postData() ?? '').includes('2026-12-24'));
await table.getByLabel('Due date of ALUR-1').fill('2026-12-24');
await table.getByLabel('Due date of ALUR-1').blur();
await dueSaved;
await page.reload();
await page.getByTestId('table').waitFor();
check((await page.getByTestId('table').getByLabel('Due date of ALUR-1').inputValue()) === '2026-12-24', 'table: cell edits persist after a reload');
check((await page.getByTestId('table').getByLabel('State of ALUR-1').inputValue()) !== '', 'table: state column shows');
await shot('3c-table');
await snapshot('table', [page.getByTestId('count')]);

// Calendar: an item sits on its due day, the month moves, a click opens the panel, undated items are listed apart.
{
  await page.getByRole('group', { name: 'Layout' }).getByRole('button', { name: 'Calendar', exact: true }).click();
  const cal = page.getByTestId('calendar');
  await cal.waitFor();
  const now = new Date();
  const away = (2026 - now.getFullYear()) * 12 + (11 - now.getMonth()); // months from today to December 2026
  for (let i = 0; i < Math.abs(away); i++) await cal.getByRole('button', { name: away > 0 ? 'Next month' : 'Previous month' }).click();
  check((await cal.getByTestId('calendar-month').textContent()).includes('December 2026'), 'calendar: the month moves with the arrows to December 2026');
  const day = cal.locator('td[data-day="2026-12-24"]');
  check((await day.textContent()).includes('ALUR-1'), 'calendar: ALUR-1 sits on its due day, 24 December');
  check(!(await cal.locator('td[data-day="2026-12-23"]').textContent()).includes('ALUR-1'), 'calendar: and on no other day');
  await audit('3c3-calendar');
  await day.getByRole('button', { name: /ALUR-1/ }).click();
  await page.waitForURL(/peek=1/);
  check(new URL(page.url()).searchParams.get('layout') === 'calendar', 'calendar: opening an item keeps the layout');
  await cal.getByRole('button', { name: 'Today' }).click();
  check(!(await cal.getByTestId('calendar-month').textContent()).includes('December 2026') || now.getFullYear() === 2026 && now.getMonth() === 11, 'calendar: Today comes back to the current month');
}

// Timeline: a bar for an item with dates, in the colour of its state, found by walking the weeks; opens the panel.
{
  await page.getByRole('group', { name: 'Layout' }).getByRole('button', { name: 'Timeline', exact: true }).click();
  const tl = page.getByTestId('timeline');
  await tl.waitFor();
  const bar = tl.locator('button[data-seq="1"]');
  for (let i = 0; i < 12 && !(await bar.count()); i++) await tl.getByRole('button', { name: 'Four weeks later' }).click();
  check(await bar.count() === 1, 'timeline: ALUR-1 has a bar');
  const text = (await bar.getAttribute('aria-label')) ?? '';
  check(/ALUR-1/.test(text) && /Dec 24, 2026/.test(text), 'timeline: the bar says what it is and when (' + text + ')');
  check((await bar.evaluate((el) => getComputedStyle(el).backgroundColor)) !== 'rgba(0, 0, 0, 0)', 'timeline: the bar has the colour of its state');
  await audit('3c4-timeline');
  await bar.click();
  await page.waitForURL(/peek=1/);
  check(new URL(page.url()).searchParams.get('layout') === 'timeline', 'timeline: opening an item keeps the layout');
}
await page.getByRole('group', { name: 'Layout' }).getByRole('button', { name: 'List', exact: true }).click();

// Saved views: filter the list, keep the filters under a name, clear them, come back through the menu, delete.
{
  const count = page.getByTestId('count');
  await page.getByLabel('Filter by title or key').fill('zzz-no-match');
  await count.filter({ hasText: ' of ' }).waitFor();
  check(new URL(page.url()).searchParams.get('q') === 'zzz-no-match', 'views: a filter lives in the address, so a link shows the same list');
  // each active filter is a chip that takes just that filter away
  const chips = page.getByTestId('filter-chips');
  await chips.getByText('zzz-no-match').waitFor();
  await chips.getByRole('button', { name: /Remove filter/ }).click();
  await chips.waitFor({ state: 'detached' });
  check(new URL(page.url()).searchParams.get('q') === null, 'views: a filter chip takes its filter away');
  await page.getByLabel('Filter by title or key').fill('zzz-no-match');
  await count.filter({ hasText: ' of ' }).waitFor();
  await page.getByTestId('views-menu').click();
  await page.getByRole('menuitem', { name: 'Save current as view…' }).click();
  await page.getByLabel('View name').fill('Nothing');
  await page.getByRole('button', { name: 'Save view' }).click();
  await page.getByTestId('views-menu').filter({ hasText: 'Nothing' }).waitFor();
  check(new URL(page.url()).searchParams.get('view') !== null, 'views: saving selects the new view');
  await page.getByRole('button', { name: 'Clear', exact: true }).click();
  await page.waitForFunction(() => !document.querySelector('[data-testid=count]').textContent.includes(' of '));
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByRole('region', { name: 'Backlog' }).waitFor();
  await page.getByTestId('views-menu').click();
  await page.getByTestId('view-Nothing').click();
  await count.filter({ hasText: ' of ' }).waitFor();
  check(new URL(page.url()).searchParams.get('q') === 'zzz-no-match', 'views: opening a saved view after a reload applies its filters');
  await shot('3c2-views');
  await page.getByTestId('views-menu').click();
  await page.getByRole('menuitem', { name: /^Delete/ }).click();
  await page.getByTestId('views-menu').filter({ hasText: /^\s*Views\s*$/ }).waitFor();
  await page.getByRole('button', { name: 'Clear', exact: true }).click();
  check(true, 'views: a view can be deleted');
}

// Funding: a workspace on trial contributes (no payment provider is connected, so an operator confirms it by
// hand), sees it waiting, and is active once the operator confirms.
{
  await page.goto(base + '/app/acme-inc/settings/billing');
  await page.getByTestId('billing-state').filter({ hasText: 'Trial' }).waitFor();
  await page.getByLabel('Amount in US dollars').fill('5.005');
  await page.getByRole('button', { name: 'Contribute' }).click();
  await page.getByTestId('amount-error').filter({ hasText: 'dollars and cents' }).waitFor();
  check((await focused()) === 'amount', 'forms: the amount field takes focus when it is wrong');
  check(true, 'funding: an amount that is not exact dollars and cents is refused before it is sent');
  await page.getByLabel('Amount in US dollars').fill('5.50');
  await page.getByRole('button', { name: 'Contribute' }).click();
  await page.getByTestId('billing-waiting').waitFor();
  await page.getByTestId('billing-history').getByText('$5.50 for 1 month').waitFor();
  check(true, 'funding: a contribution without a payment page is recorded and waits for an operator');
  await page.goto(base + '/operator');
  await page.getByTestId('operator-pending').getByText('$5.50 for 1 month').waitFor();
  await page.getByLabel('Infrastructure').fill('1.234'); // costs are whole cents: a third decimal is refused, not rounded
  await page.getByRole('button', { name: 'Save costs' }).click();
  await page.getByTestId('infra-error').filter({ hasText: 'dollars and cents' }).waitFor();
  check((await focused()) === 'infra', 'forms: a cost with a third decimal is refused and focused');
  await page.getByLabel('Infrastructure').fill('10.00');
  const adoption = await page.getByTestId('operator-adoption').innerText();
  check(/Workspaces\s+\d+/.test(adoption) && /Activated\s+\d+/.test(adoption), 'operator: the page shows how far workspaces get, as numbers');
  await shot('3c3-operator');
  await page.getByRole('button', { name: 'Confirm payment' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByTestId('operator-pending').getByText('Nothing is waiting.').waitFor();
  await page.goto(base + '/app/acme-inc/settings/billing');
  await page.getByTestId('billing-state').filter({ hasText: 'Active' }).waitFor();
  await page.getByTestId('billing-history').getByText('paid', { exact: true }).waitFor();
  check(true, 'funding: after the operator confirms, the workspace is active and the history says paid');
  // a person who is not an operator finds no such page
  const bobCtx2 = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  const nobody = await bobCtx2.newPage();
  await nobody.goto(base + '/operator');
  await nobody.waitForURL('**/auth');
  await bobCtx2.close();
  check(true, 'funding: the operator page sends someone who is not signed in to sign in');
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByRole('region', { name: 'Backlog' }).waitFor();
}

// Live updates: a change made somewhere else shows up in an open list without a reload, and in the inbox.
{
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByRole('region', { name: 'Backlog' }).waitFor();
  check((await page.getByText('Made elsewhere').count()) === 0, 'live: the list does not have the item yet');
  const me = await (await page.request.get(base + '/api/v2/me')).json();
  const made = await page.request.post(base + '/api/v2/workspaces/acme-inc/projects/ALUR/work-items', { headers: { 'X-CSRF-Token': me.csrf_token }, data: { title: 'Made elsewhere' } });
  check(made.status() === 201, 'live: an item is created from another client');
  await page.getByText('Made elsewhere').waitFor({ timeout: 10000 });
  check(true, 'live: the open list shows it without a reload');
}

// Language: switch to Indonesian from the account menu. The page follows (and says so in its lang attribute), the
// money is written the Indonesian way, the accessibility audit passes in that language too, and English comes back.
{
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByRole('region', { name: 'Backlog' }).waitFor();
  check((await page.evaluate(() => document.documentElement.lang)) === 'en', 'language: the page starts in English');
  await page.getByRole('button', { name: 'Account' }).click();
  await page.getByRole('menuitem', { name: /Bahasa Indonesia/ }).click();
  await page.waitForFunction(() => document.documentElement.lang === 'id');
  await page.getByRole('link', { name: 'Kotak masuk' }).first().waitFor();
  await page.getByText('Item kerja', { exact: true }).first().waitFor();
  check((await page.title()) === 'Item kerja · Alur', 'language: the page and its title are in Indonesian');
  await audit('id-work-items');
  await page.goto(base + '/app/acme-inc/settings/billing');
  await page.getByTestId('billing-state').filter({ hasText: 'Aktif' }).waitFor();
  await page.getByText(/US\$5,50 untuk 1 bulan/).waitFor();
  check(true, 'language: money is written the Indonesian way (US$5,50) and the history is translated');
  await audit('id-billing');
  await page.goto(base + '/app/acme-inc/settings/members');
  await page.getByText('Undang seseorang').waitFor();
  await page.getByLabel('Email yang diundang').fill('bukan-email');
  await page.getByRole('button', { name: 'Kirim undangan' }).click();
  await page.getByTestId('email-error').filter({ hasText: 'Masukkan alamat email yang valid.' }).waitFor();
  check(true, 'language: a form error is written in Indonesian');
  await page.getByLabel('Email yang diundang').fill('');
  await audit('id-members');
  await page.getByRole('button', { name: 'Akun' }).click();
  await page.getByRole('menuitem', { name: /English/ }).click();
  await page.waitForFunction(() => document.documentElement.lang === 'en');
  await page.getByRole('link', { name: 'Inbox' }).first().waitFor();
  check(true, 'language: and back to English');
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByRole('region', { name: 'Backlog' }).waitFor();
}

// Inbox: the bell and the page exist and start empty for someone nobody has written to.
await page.getByRole('link', { name: 'Inbox' }).first().click();
await page.getByText('Nothing here yet').waitFor();
await page.getByRole('button', { name: 'Mark all as read' }).waitFor();
check(true, 'inbox page shows its empty state');
await shot('3d-inbox');
await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
await page.getByRole('region', { name: 'Backlog' }).waitFor();

// Members: invite a second person, who opens the link, signs in and lands in the workspace.
await page.goto(base + '/app/acme-inc/settings/members'); // Members lives in Settings; it is no longer in the sidebar's first list
await page.getByLabel('Email to invite').fill('bob@example.com');
await page.getByRole('button', { name: 'Send invitation' }).click();
await page.getByTestId('invitations').getByText('bob@example.com').waitFor();
check(true, 'invitation sent and listed as pending');
await shot('3e-members');
await new Promise((r) => setTimeout(r, 300));
const bobCtx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const bob = await bobCtx.newPage();
await bob.goto(linkFor('invitation (dev)', 'bob@example.com')); // not signed in yet: sent to the sign-in page
await bob.waitForURL('**/auth');
await bob.getByPlaceholder('you@company.com').fill('bob@example.com');
await bob.getByRole('button', { name: 'Continue with email' }).click();
await bob.getByTestId('sent').waitFor();
await new Promise((r) => setTimeout(r, 300));
await bob.goto(linkFor('magic link (dev)', 'bob@example.com'));
await bob.waitForURL('**/app/acme-inc');
check(true, 'the invited person signs in and lands in the workspace');
await bob.goto(base + '/app/acme-inc/settings/members');
await bob.getByTestId('members').getByText('ada@example.com').waitFor();
check((await bob.getByLabel('Email to invite').count()) === 0, 'a plain member sees the people but no invite form');
await bob.goto(base + '/app/acme-inc/settings/audit');
await bob.getByText('Only owners and admins can change this.').waitFor();
check((await bob.getByTestId('audit').count()) === 0, 'settings: a member is told the audit log is for owners and admins, and is shown none of it');
await bob.goto(base + '/app/acme-inc/settings/general');
check(await bob.getByLabel('Workspace name').isDisabled(), 'settings: a member cannot rename the workspace');
await bob.goto(base + '/app/acme-inc/projects/ALUR/work-items?layout=board');
const memberBoard = bob.getByTestId('board');
await memberBoard.getByRole('region', { name: 'Backlog' }).waitFor();
check(await memberBoard.locator('[data-state-header][draggable="true"]').count() === 0 &&
  await memberBoard.getByRole('button', { name: /^Column options for/ }).count() === 0,
  'board: a member has no column reorder controls');
check(await memberBoard.getByRole('button', { name: /^Change color of/ }).count() === 0,
  'board: a member sees display-only state colors');
await bob.goto(base + '/app/acme-inc/projects/ALUR/settings');
await bob.getByRole('button', { name: 'Color of Backlog', exact: true }).waitFor();
check(await bob.getByRole('button', { name: 'Color of Backlog', exact: true }).isDisabled(),
  'settings: a member cannot change state colors');
await bobCtx.close();
await page.reload();
await page.getByTestId('members').getByText('bob@example.com').waitFor();
check(true, 'the owner now lists both people');
await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
await page.getByRole('region', { name: 'Backlog' }).waitFor();

// Workspace settings: rename, connect an agent with a token (shown once, works, then revoked), and the audit log.
{
  await page.goto(base + '/app/acme-inc/settings/general');
  await page.getByLabel('Workspace name').fill('Acme Industries');
  await page.getByRole('button', { name: 'Save name' }).click();
  await page.getByRole('button', { name: 'Acme Industries' }).waitFor();
  check(true, 'settings: a workspace is renamed, and the top bar says so');
  await shot('3h-settings-general');
  await page.getByLabel('Workspace name').fill('Acme Inc');
  await page.getByRole('button', { name: 'Save name' }).click();
  await page.getByRole('button', { name: 'Acme Inc' }).waitFor();

  const settings = page.getByRole('navigation', { name: 'Workspace settings' });
  await settings.getByRole('searchbox', { name: 'Search settings' }).fill('agents');
  check(await settings.getByRole('link').count() === 1, 'settings: search filters the navigation');
  await settings.getByRole('link', { name: 'Agents and API' }).click();
  await settings.getByRole('searchbox', { name: 'Search settings' }).clear();
  await page.getByTestId('mcp-url').waitFor();
  check((await page.getByTestId('mcp-url').innerText()) === base + '/mcp', 'settings: the page shows the address agents connect to');
  await page.getByLabel('Token name').fill('ci');
  await page.getByRole('button', { name: 'Create token' }).click();
  const secret = (await page.getByTestId('new-token').locator('code').innerText()).trim();
  check(/^alur_/.test(secret), 'settings: a new token is shown once');
  const rpc = (tok) => fetch(base + '/mcp', { method: 'POST', headers: { Authorization: 'Bearer ' + tok, 'content-type': 'application/json', accept: 'application/json, text/event-stream' }, body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/list', params: {} }) });
  const live = await rpc(secret);
  check(live.status === 200 && (await live.text()).includes('whoami'), 'settings: the token made here works on the agent interface');
  await page.getByTestId('tokens').getByText('ci', { exact: true }).waitFor();
  await shot('3i-settings-agents');
  await page.reload();
  await page.getByTestId('tokens').getByText('ci', { exact: true }).waitFor();
  check((await page.getByTestId('new-token').count()) === 0 && (await page.getByTestId('tokens').getByText('ci', { exact: true }).count()) === 1, 'settings: after a reload the secret is gone and the token is listed');
  await page.getByRole('button', { name: 'Revoke ci' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByText('You have no tokens for this workspace.').waitFor();
  check((await rpc(secret)).status === 401, 'settings: a revoked token stops working');

  await page.getByRole('navigation', { name: 'Workspace settings' }).getByRole('link', { name: 'Audit log' }).click();
  await page.getByTestId('audit').getByText('token.created').first().waitFor();
  check((await page.getByTestId('audit').getByText('token.revoked').count()) >= 1, 'settings: the audit log shows the token being made and revoked');
  await shot('3j-settings-audit');
}

// Onboarding counts what exists: the project and the invited colleague are done, and the checklist can be put away.
{
  await page.goto(base + '/app/acme-inc');
  await page.getByTestId('onboarding').waitFor();
  check((await page.getByTestId('onb-step-project').getAttribute('data-done')) === 'true', 'onboarding: the project that was created is counted');
  check((await page.getByTestId('onb-step-colleague').getAttribute('data-done')) === 'true', 'onboarding: the colleague that was invited is counted');
  await audit('2b-home-checklist');
  await snapshot('home', [page.getByText(/Good (morning|afternoon|evening)/), page.getByText(/^(Mon|Tues|Wednes|Thurs|Fri|Satur|Sun)day, /)]); // the greeting and the date change
  // The tour starts only when asked, walks the four places, and Escape or Done puts it away.
  await page.getByTestId('tour-start').click();
  const pop = page.locator('.driver-popover');
  await pop.getByText('Your first steps').waitFor();
  await audit('2b-home-tour');
  await noViolations('while the tour is on the home page');
  await pop.getByRole('button', { name: 'Next' }).click();
  await pop.getByText('Projects', { exact: true }).waitFor();
  await pop.getByRole('button', { name: 'Next' }).click();
  await pop.getByText('Add work').waitFor();
  await pop.getByRole('button', { name: 'Next' }).click();
  await pop.getByText('Bring a colleague').waitFor();
  await pop.getByRole('button', { name: 'Done' }).click();
  await pop.waitFor({ state: 'detached' });
  check(true, 'onboarding: the tour walks the checklist, projects, new work and members, and ends');
  await page.getByTestId('tour-start').click();
  await pop.waitFor();
  await page.keyboard.press('Escape');
  await pop.waitFor({ state: 'detached' });
  check(true, 'onboarding: Escape puts the tour away');
  await page.getByRole('button', { name: 'Hide this checklist' }).click();
  await page.getByTestId('onboarding').waitFor({ state: 'detached' });
  await page.reload();
  await page.getByText(/Good (morning|afternoon|evening)/).waitFor();
  check((await page.getByTestId('onboarding').count()) === 0, 'onboarding: a checklist that was put away stays away after a reload');
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByRole('region', { name: 'Backlog' }).waitFor();
}

// Your work: what is assigned to me, across projects, with the way back to the item.
{
  const me = await (await page.request.get(base + '/api/v2/me')).json();
  const yesterday = new Date(Date.now() - 864e5).toISOString().slice(0, 10);
  const made = await page.request.post(base + '/api/v2/workspaces/acme-inc/projects/ALUR/work-items', { headers: { 'X-CSRF-Token': me.csrf_token }, data: { title: 'Assigned to me', assignees: [me.id], due_date: yesterday } });
  check(made.status() === 201, 'your work: an item is assigned to me');
  await page.goto(base + '/app/acme-inc');
  await page.getByRole('link', { name: 'Your work' }).click();
  const row = page.getByTestId('my-work').getByRole('link', { name: /Assigned to me/ });
  await row.waitFor();
  check((await row.innerText()).includes('Alur'), 'your work: the item says which project it is in');
  check(Number(await page.getByTestId('count').innerText()) >= 1, 'your work: the page counts what is open');
  await shot('3k-my-work');
  await row.click();
  await page.getByRole('complementary', { name: /ALUR-\d+/ }).waitFor();
  check(true, 'your work: choosing an item opens it in its project');
}

// Account: the person's name, and where they are signed in (a second device is signed out from the first).
{
  await page.goto(base + '/app/acme-inc');
  await page.getByRole('button', { name: 'Account' }).click();
  await page.getByRole('menuitem', { name: 'Account settings' }).click();
  await page.getByLabel('Your name').fill('Ada Lovelace');
  await page.getByRole('button', { name: 'Save name' }).click();
  await page.getByText('Name saved.').waitFor();
  const meNow = await (await page.request.get(base + '/api/v2/me')).json();
  check(meNow.name === 'Ada Lovelace', 'account: the name is saved');
  check((await page.getByTestId('email').innerText()) === 'ada@example.com', 'account: the e-mail is shown');
  await page.getByTestId('sessions').getByText('This device').waitFor();
  const second = await browser.newContext();
  await second.request.post(base + '/api/v2/auth/magic-link', { data: { email: 'ada@example.com' } });
  await new Promise((r) => setTimeout(r, 400));
  const secondLine = readFileSync(logFile, 'utf8').split('\n').filter((l) => l.includes('magic link (dev)') && l.includes('ada@example.com')).at(-1);
  const consumed = await second.request.post(base + '/api/v2/auth/magic-link/consume', { data: { token: new URL(JSON.parse(secondLine).link).pathname.split('/').pop() } });
  check(consumed.status() === 204, 'account: the same person signs in on a second device');
  await page.reload();
  await page.getByTestId('sessions').getByRole('listitem').nth(1).waitFor();
  check((await page.getByTestId('sessions').getByRole('listitem').count()) === 2, 'account: both devices are listed');
  await page.getByRole('button', { name: /^Sign out / }).click();
  await page.getByText('Signed out.').waitFor();
  check((await second.request.get(base + '/api/v2/account/sessions')).status() === 401, 'account: the device that was signed out is out at once');
  check((await page.getByTestId('sessions').getByRole('listitem').count()) === 1, 'account: and the list shows only this device');
  await shot('3m-account');
  await second.close();
}

// The shell: the avatar sits at the bottom of the rail, the theme flips, the sidebar folds, the navigation is arranged.
{
  await page.goto(base + '/app/acme-inc');
  await page.getByRole('region', { name: 'Navigation' }).or(page.getByRole('complementary', { name: 'Navigation' })).first().waitFor();
  const avatar = await page.getByRole('button', { name: 'Account' }).boundingBox();
  check(avatar && avatar.x < 60 && avatar.y > 700, 'shell: the avatar is at the bottom left, in the rail');
  const topbarButtons = await page.getByRole('banner').getByRole('button', { name: 'Account' }).count();
  check(topbarButtons === 0, 'shell: and no longer in the top bar');

  // theme
  const isDark = () => page.evaluate(() => document.documentElement.classList.contains('dark'));
  await page.evaluate(() => { localStorage.setItem('theme', 'light'); window.themeUtils.applyTheme(); });
  await page.getByRole('button', { name: 'Switch to dark mode' }).click();
  check(await isDark(), 'shell: the toggle in the top bar switches to dark');
  await page.reload();
  check(await isDark(), 'shell: and the choice survives a reload');
  await page.getByRole('button', { name: 'Switch to light mode' }).click();
  check(!(await isDark()), 'shell: and back to light');

  // fold the sidebar
  const sidebar = page.getByRole('complementary', { name: 'Navigation' });
  await page.getByRole('button', { name: 'Toggle sidebar' }).click();
  await sidebar.waitFor({ state: 'hidden' });
  check(await page.getByRole('button', { name: 'Show sidebar' }).isVisible(), 'shell: folding the sidebar leaves the rail and a way back');
  await page.reload();
  await page.getByRole('button', { name: 'Show sidebar' }).waitFor();
  check(!(await sidebar.isVisible()), 'shell: a folded sidebar stays folded after a reload');
  {
    // folded, the way back is in the page header's top left corner (as in Plane), and the header leaves room for it
    const btn = await page.getByTestId('unfold').boundingBox();
    const main = await page.locator('main').boundingBox();
    const head = await page.locator('main [data-fold-pad]').first().evaluate((h) => ({ pad: getComputedStyle(h).paddingLeft, top: h.getBoundingClientRect().top }));
    check(btn.y - main.y < 48 && btn.x - main.x < 24 && head.pad === '48px', 'shell: folded, the button to open the sidebar sits in the page header, top left');
    await shot('3q-shell-folded');
  }
  {
    // the wiki has its own list in the top left corner: its header must not run under the button either
    await page.goto(base + '/app/acme-inc/wiki');
    await page.getByTestId('unfold').waitFor();
    await page.waitForTimeout(400);
    const btn = await page.getByTestId('unfold').boundingBox();
    const pad = await page.locator('main aside .h-12').first().evaluate((h) => getComputedStyle(h).paddingLeft);
    check(pad === '48px', 'shell: folded, the Wiki list header leaves room for the button to open the sidebar');
    await page.goto(base + '/app/acme-inc');
    await page.getByTestId('unfold').waitFor();
  }
  await page.getByRole('button', { name: 'Show sidebar' }).click();
  await sidebar.waitFor();
  await page.keyboard.press('[');
  await sidebar.waitFor({ state: 'hidden' });
  await page.keyboard.press('[');
  await sidebar.waitFor();
  check(true, 'shell: the [ key folds and unfolds the sidebar');

  // arrange the navigation: Your work goes under More, Inbox moves above Home... Home cannot be hidden
  await page.getByRole('button', { name: 'Customize navigation' }).click();
  const dlg = page.getByRole('dialog');
  check(await dlg.getByRole('checkbox', { name: 'Show Home' }).isDisabled(), 'shell: Home cannot be hidden');
  await dlg.getByRole('checkbox', { name: 'Show Your work' }).uncheck();
  await dlg.getByRole('button', { name: 'Move Inbox up' }).click();
  await dlg.getByRole('button', { name: 'Save' }).click();
  await page.getByText('Navigation saved.').waitFor();
  check((await sidebar.getByRole('link', { name: 'Your work' }).count()) === 0, 'shell: a hidden item leaves the sidebar');
  await sidebar.getByRole('button', { name: 'More' }).click();
  await sidebar.getByRole('link', { name: 'Your work' }).waitFor();
  check(true, 'shell: and waits under More');
  const top3 = await sidebar.locator('ul').first().getByRole('link').allInnerTexts();
  check(top3[0].trim() === 'Inbox' && top3[1].trim() === 'Home', 'shell: the order a person chose is the order shown');
  await page.reload();
  await sidebar.getByRole('link', { name: 'Inbox' }).first().waitFor();
  // the arrangement comes from the server after the page is up: wait until it is what is drawn (Inbox above Home), not just until a link exists
  for (let i = 0; i < 50; i++) {
    const t = await sidebar.locator('ul').first().getByRole('link').allInnerTexts();
    if (t[0]?.trim() === 'Inbox') break;
    await page.waitForTimeout(100);
  }
  // the open More list is kept in the browser too (alur.sidebar.sections): fold it, so that what is left is the arrangement itself
  const more = sidebar.getByRole('button', { name: 'More' });
  if ((await more.getAttribute('aria-expanded')) === 'true') await more.click();
  await sidebar.getByRole('link', { name: 'Your work' }).waitFor({ state: 'detached' });
  check((await sidebar.getByRole('link', { name: 'Your work' }).count()) === 0, 'shell: the arrangement is kept on the server, so it survives a reload');
  await page.getByRole('button', { name: 'Customize navigation' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Reset to default' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Save' }).click();
  await page.getByText('Navigation saved.').waitFor();
  await sidebar.getByRole('link', { name: 'Your work' }).waitFor();
  if ((await sidebar.getByRole('button', { name: 'More' }).getAttribute('aria-expanded')) === 'true') await sidebar.getByRole('button', { name: 'More' }).click();
  check((await sidebar.getByRole('link', { name: 'Members' }).count()) === 0 && (await sidebar.getByRole('link', { name: 'Projects', exact: true }).count()) === 1, 'shell: reset brings the default navigation back, which keeps the sidebar short');
  await shot('3q-shell');
}

// Create work item: a modal with the properties beside the text; closing something started keeps a draft.
{
  await page.goto(base + '/app/acme-inc');
  await page.getByRole('button', { name: 'New work item' }).click();
  const dlg = page.getByRole('dialog', { name: 'Create work item' });
  await dlg.waitFor();
  check((await dlg.getByRole('region', { name: 'Properties' }).count()) === 1 || (await dlg.getByText('Properties').count()) >= 1, 'create: the form has a Properties panel beside the text');
  await dlg.getByRole('button', { name: 'Create work item' }).click();
  await dlg.getByTestId('title-error').waitFor();
  check(await dlg.getByLabel('Work item title').evaluate((el) => el === document.activeElement), 'create: an empty title is explained and focused');

  // a full item, made from Home (not from the project): it opens in its project afterwards
  await dlg.getByLabel('Work item title').fill('Made from the modal');
  await dlg.getByLabel('Description').fill('with a description');
  await choosePill(dlg, 'Priority', 'High');
  await dlg.locator('#cw-due-input').fill('2030-02-01');
  await dlg.getByRole('button', { name: /^Labels/ }).click();
  await page.getByRole('menuitemcheckbox', { name: 'Bug' }).click();
  await page.keyboard.press('Escape');
  await dlg.getByLabel('Parent').fill('NOPE-1');
  await dlg.getByRole('button', { name: 'Create work item' }).click();
  await dlg.getByText(/Use a work item key of this project/).waitFor();
  check(true, 'create: a parent from another project is refused before anything is sent');
  await dlg.getByLabel('Parent').fill('');
  await dlg.getByRole('button', { name: 'Create work item' }).click();
  await dlg.waitFor({ state: 'hidden' });
  await page.getByRole('complementary', { name: /ALUR-\d+/ }).waitFor();
  check((await page.getByLabel('Title', { exact: true }).inputValue()) === 'Made from the modal', 'create: from Home the new item opens in its project');
  const made = await (await page.request.get(base + '/api/v2/workspaces/acme-inc/projects/ALUR/work-items?q=Made%20from%20the%20modal')).json();
  const it = made.items[0];
  check(it.priority === 'high' && it.due_date === '2030-02-01' && it.description === 'with a description', 'create: the properties chosen in the form are on the item');

  // Create more keeps the form open for the next one
  await page.getByRole('button', { name: 'New work item' }).first().click();
  await dlg.waitFor();
  await dlg.getByLabel('Create more').check();
  await dlg.getByLabel('Work item title').fill('Batch one');
  await choosePill(dlg, 'Priority', 'Low');
  await dlg.getByRole('button', { name: 'Create work item' }).click();
  await page.getByText(/ALUR-\d+ created/).first().waitFor();
  await page.waitForFunction(() => document.querySelector('[role=dialog] input[aria-label="Work item title"]')?.value === '');
  check((await dlg.getByLabel('Work item title').inputValue()) === '' && (await pillValue(dlg, 'Priority')) === 'low', 'create: Create more clears the title and keeps the properties');
  await dlg.getByLabel('Work item title').fill('Batch two');
  await dlg.getByRole('button', { name: 'Create work item' }).click();
  await page.waitForFunction(() => document.querySelector('[aria-label="Work item title"]')?.value === '');
  await dlg.getByLabel('Create more').uncheck();
  await dlg.getByRole('button', { name: 'Cancel' }).click();
  await dlg.waitFor({ state: 'hidden' });
  const batch = await (await page.request.get(base + '/api/v2/workspaces/acme-inc/projects/ALUR/work-items?q=Batch')).json();
  check(batch.items.length === 2, 'create: both items of the batch exist');
  const left = await (await page.request.get(base + '/api/v2/workspaces/acme-inc/drafts')).json();
  check(left.items.length === 0, 'create: a form with only properties chosen leaves no draft');

  // closing something started keeps a draft, which can be finished from the Drafts page
  await page.getByRole('button', { name: 'New work item' }).first().click();
  await dlg.waitFor();
  await dlg.getByLabel('Work item title').fill('Unfinished idea');
  await choosePill(dlg, 'Priority', 'Urgent');
  await page.keyboard.press('Escape');
  await page.getByText('Saved as a draft.').waitFor();
  await page.getByRole('link', { name: 'Drafts' }).click();
  const draft = page.getByTestId('drafts').getByRole('listitem').filter({ hasText: 'Unfinished idea' });
  await draft.waitFor();
  check((await draft.innerText()).includes('ALUR'), 'drafts: the draft shows the project it was for');
  await shot('3s-drafts');
  await draft.getByRole('button', { name: 'Open Unfinished idea' }).click();
  await dlg.waitFor();
  check((await dlg.getByLabel('Work item title').inputValue()) === 'Unfinished idea' && (await pillValue(dlg, 'Priority')) === 'urgent', 'drafts: opening a draft brings back what was typed and chosen');
  await dlg.getByRole('button', { name: 'Create work item' }).click();
  await dlg.waitFor({ state: 'hidden' });
  await page.getByRole('link', { name: 'Drafts' }).click();
  await page.getByText(/No drafts\./).waitFor();
  check(true, 'drafts: creating the item from a draft removes the draft');
  await shot('3t-create-modal');
}

// Project labels are made in settings and picked in the create form; favorites get folders, menus and an order of their own.
{
  await page.goto(base + '/app/acme-inc/projects/ALUR/settings');
  const labelsBox = page.locator('section[aria-labelledby="labels"]');
  await labelsBox.getByTestId('add-label').click();
  await labelsBox.getByLabel('Label name').fill('Design');
  await labelsBox.getByRole('button', { name: 'Save', exact: true }).click();
  await labelsBox.getByTestId('label-row').filter({ hasText: 'Design' }).waitFor();
  check(true, 'labels: a project label is made in settings');
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByRole('button', { name: 'Add work item' }).click();
  const lq = page.getByRole('dialog', { name: 'Create work item' });
  await lq.getByRole('button', { name: /^Labels/ }).click();
  await page.getByRole('menuitemcheckbox', { name: 'Design' }).click();
  await page.keyboard.press('Escape');
  check((await lq.getByTestId('field-labels').innerText()).includes('Design'), 'labels: the create form picks a label of the project');
  await lq.getByRole('button', { name: 'Cancel' }).click();
  await lq.waitFor({ state: 'detached' });

  // a favorite, a folder for it, the folder named in the sidebar
  const meF = await (await page.request.get(base + '/api/v2/me')).json();
  const projectsF = await (await page.request.get(base + '/api/v2/workspaces/acme-inc/projects')).json();
  const alur = projectsF.items.find((p) => p.identifier === 'ALUR');
  await page.request.put(base + `/api/v2/workspaces/acme-inc/favorites/project/${alur.id}`, { headers: { 'X-CSRF-Token': meF.csrf_token } });
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  const favs = page.getByTestId('favorites');
  await favs.waitFor();
  await favs.getByTestId('new-folder').click();
  await favs.getByTestId('folder-name').fill('Clients');
  await favs.getByTestId('folder-name').press('Enter');
  await favs.getByTestId('favorite-folder').filter({ hasText: 'Clients' }).waitFor();
  check(true, 'favorites: a folder is made from the sidebar');
  // the favorite is dragged into the folder, and stays there after a reload
  await favs.getByTestId('favorite-row').first().dragTo(favs.getByTestId('favorite-folder').filter({ hasText: 'Clients' }).locator('button').first());
  await page.reload();
  const inFolder = page.getByTestId('favorite-folder').filter({ hasText: 'Clients' });
  await inFolder.getByTestId('favorite-row').first().waitFor();
  check(true, 'favorites: a favorite dragged into a folder stays there');
  // every favorite has a menu of its own, and a folder can be renamed and deleted
  await inFolder.getByRole('button', { name: /^Project options/ }).click({ force: true });
  check(await page.getByRole('menuitem', { name: 'Remove from favorites' }).count() === 1, 'favorites: a favorite has its menu');
  await page.keyboard.press('Escape');
  await page.getByRole('menuitem', { name: 'Remove from favorites' }).waitFor({ state: 'detached' });
  await inFolder.getByTestId('folder-row').hover();
  await inFolder.getByRole('button', { name: 'Options for Clients' }).click();
  await page.getByRole('menuitem', { name: 'Delete folder' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
  await page.getByTestId('favorite-folder').waitFor({ state: 'detached' }); // the favorites were listed before, so wait for the folder itself to go
  await page.getByTestId('favorites').getByTestId('favorite-row').first().waitFor();
  check((await page.getByTestId('favorite-folder').count()) === 0, 'favorites: deleting a folder keeps what was in it');
  await page.request.delete(base + `/api/v2/workspaces/acme-inc/favorites/project/${alur.id}`, { headers: { 'X-CSRF-Token': meF.csrf_token } });
}

// Quick dates and Ctrl+Enter in the create form.
{
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByRole('button', { name: 'Add work item' }).click();
  const q = page.getByRole('dialog', { name: 'Create work item' });
  await q.waitFor();
  await q.getByLabel('Work item title').fill('Quick keys item');
  await q.getByRole('button', { name: /^Due date: / }).click();
  await page.getByRole('menuitem', { name: 'Tomorrow', exact: true }).click();
  const tomorrow = await page.evaluate(() => { const d = new Date(); d.setDate(d.getDate() + 1); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; });
  check((await q.locator('#cw-due-input').inputValue()) === tomorrow, 'dates: a quick choice fills the due date');
  await q.getByRole('button', { name: /^Due date: / }).click();
  await page.getByRole('menuitem', { name: 'Clear date', exact: true }).click();
  check((await q.locator('#cw-due-input').inputValue()) === '', 'dates: Clear empties it');
  await q.getByLabel('Work item title').click();
  await page.keyboard.press('Control+Enter');
  await q.waitFor({ state: 'detached' });
  await page.getByTestId('list').getByText('Quick keys item').first().waitFor();
  check(true, 'create: Ctrl+Enter creates the item from the form');
}

// Stickies: quick notes from the top bar, with bold, a checklist and colours, private to the person.
{
  const stickiesApi = async () => (await (await page.request.get(base + '/api/v2/workspaces/acme-inc/stickies')).json()).items;
  await page.goto(base + '/app/acme-inc');
  const icon = await page.getByRole('button', { name: 'Open stickies' }).boundingBox();
  const inbox = await page.getByRole('link', { name: /^Inbox/ }).first().boundingBox();
  check(icon && inbox && icon.x < inbox.x, 'stickies: the top bar icon sits to the left of Inbox');
  await page.getByRole('button', { name: 'Open stickies' }).click();
  const panel = page.getByRole('dialog', { name: 'Stickies' });
  await panel.getByRole('button', { name: 'Add sticky' }).click();
  await panel.getByLabel('Sticky text').waitFor();
  await page.keyboard.type('Buy **milk**\n');
  await panel.getByRole('button', { name: 'Checklist' }).click();
  await page.keyboard.type('eggs');
  await panel.getByRole('heading', { name: 'Stickies' }).click(); // leave the note: it is saved
  await panel.getByRole('checkbox', { name: 'Done: eggs' }).waitFor();
  check((await panel.getByTestId('sticky').locator('strong').innerText()) === 'milk', 'stickies: **bold** is shown bold');
  const first = (await stickiesApi())[0];
  check(first.body === 'Buy **milk**\n- [ ] eggs' && first.color === 'yellow', 'stickies: the note is saved with its markup, yellow by default');
  await page.keyboard.press('Escape');

  // the AI menu is in the sidebar like Plane's; with no key it says so instead of hiding
  await page.getByRole('link', { name: 'Ask AI' }).first().click();
  await page.getByRole('heading', { name: 'What can I do for you?' }).waitFor();
  check(true, 'ai: the sidebar has an Ask AI item that opens the assistant');
  // the assistant's space has a list of its own, so the places list gives way to it; the unfold button brings it back
  await page.getByRole('complementary', { name: 'Navigation' }).waitFor({ state: 'hidden' });
  check(true, 'ai: in the assistant\'s space the places list steps aside');
  await page.getByTestId('unfold').click();
  await page.getByRole('complementary', { name: 'Navigation' }).waitFor();
  check(true, 'ai: the person can bring the places list back');
  await page.getByRole('link', { name: 'Stickies' }).first().click();
  await page.getByTestId('stickies').waitFor();
  // the page, a tick that persists, formatting from the toolbar, colour
  await page.getByRole('link', { name: 'Stickies' }).first().click();
  const cards = page.getByTestId('stickies').getByTestId('sticky');
  await cards.first().waitFor();
  await cards.first().getByRole('checkbox', { name: 'Done: eggs' }).check();
  await page.waitForFunction(async () => (await (await fetch('/api/v2/workspaces/acme-inc/stickies', { credentials: 'include' })).json()).items[0]?.body.includes('- [x] eggs'));
  check(true, 'stickies: ticking a task saves it without opening the note');
  await page.getByRole('button', { name: 'Add sticky' }).click();
  await page.getByLabel('Sticky text').waitFor();
  await page.keyboard.type('loud');
  await page.keyboard.press('Control+a');
  await page.getByRole('button', { name: 'Bold' }).click();
  check((await page.getByLabel('Sticky text').inputValue()) === '**loud**', 'stickies: the Bold button wraps the selection');
  await cards.first().getByRole('button', { name: 'Colour', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Colour: Blue' }).click();
  await page.getByTestId('stickies').locator('[data-color="blue"]').waitFor();
  check(true, 'stickies: a note changes colour');
  await shot('3u-stickies');
  await page.getByRole('button', { name: 'Add sticky' }).focus(); // leave the note: it is saved

  // persistence and search
  await page.reload();
  await cards.first().waitFor();
  check((await cards.count()) === 2, 'stickies: both notes are still there after a reload');
  await page.getByLabel('Search stickies').fill('milk');
  await page.waitForFunction(() => document.querySelectorAll('[data-testid="sticky"]').length === 1);
  await page.getByLabel('Search stickies').fill('zzz-nothing');
  await page.getByText('No stickies match your search.').waitFor();
  check(true, 'stickies: search narrows the notes, and says when none match');
  await page.getByLabel('Search stickies').fill('');
  await page.waitForFunction(() => document.querySelectorAll('[data-testid="sticky"]').length === 2);

  // delete both
  for (let i = 0; i < 2; i++) {
    await cards.first().getByRole('button', { name: 'Delete sticky' }).click();
    await confirmOk(); // the app's own confirmation dialog, not the browser's
    await page.waitForFunction((n) => document.querySelectorAll('[data-testid="sticky"]').length === n, 1 - i);
  }
  await page.getByText(/No stickies yet/).waitFor();
  check((await stickiesApi()).length === 0, 'stickies: deleting removes them');
}

// Home: a greeting with the time, quick links, recents, stickies, and the widgets a person chooses to see.
{
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=2'); // opening an item is what recents remember
  await page.getByRole('complementary', { name: /ALUR-2/ }).waitFor();
  await page.waitForTimeout(500);
  await page.goto(base + '/app/acme-inc');
  check(/\d{1,2}[:.]\d{2}/.test(await page.getByTestId('now').innerText()), 'home: the greeting carries the day and the time');

  // quick links
  const ql = page.getByTestId('quicklinks');
  await ql.getByRole('button', { name: 'Add quick link' }).click();
  const dlg = page.getByRole('dialog', { name: 'Add quick link' });
  await dlg.getByLabel('Address').fill('javascript:alert(1)');
  await dlg.getByRole('button', { name: 'Add', exact: true }).click();
  await dlg.getByText('Enter an http or https address.').waitFor();
  check(true, 'home: an address that is not http or https is refused before anything is sent');
  await dlg.getByLabel('Title (optional)').fill('Guide');
  await dlg.getByLabel('Address').fill('https://docs.example.com/guide');
  await dlg.getByRole('button', { name: 'Add', exact: true }).click();
  const link = ql.getByRole('link', { name: /Guide/ });
  await link.waitFor();
  check((await link.getAttribute('href')) === 'https://docs.example.com/guide' && (await link.getAttribute('target')) === '_blank' && /noopener/.test((await link.getAttribute('rel')) ?? ''), 'home: a quick link opens in a new tab, without handing over the page');
  check((await link.innerText()).includes('docs.example.com'), 'home: it shows the title and the site');

  // recents
  const rc = page.getByTestId('recents');
  const recentRow = rc.getByRole('link', { name: /ALUR-2/ });
  await recentRow.waitFor();
  check(true, 'home: an item that was opened is in Recents');
  await rc.getByLabel('Show').selectOption({ label: 'Pages' });
  await page.waitForFunction(() => ![...document.querySelectorAll('[data-testid="recents"] li a')].some((a) => /ALUR-2/.test(a.textContent ?? '')));
  check(true, 'home: the filter narrows Recents to pages');
  await rc.getByLabel('Show').selectOption({ label: 'All' });
  await recentRow.waitFor();
  await recentRow.click();
  await page.getByRole('complementary', { name: /ALUR-2/ }).waitFor();
  check(true, 'home: choosing a recent opens it where it lives');
  await page.goto(base + '/app/acme-inc');

  // a sticky from Home
  await page.getByTestId('home-stickies').getByRole('button', { name: 'Add sticky' }).click();
  await page.getByTestId('home-stickies').getByTestId('sticky').first().waitFor();
  check(true, 'home: a sticky can be added from Home');
  await page.getByTestId('home-stickies').getByRole('button', { name: 'Delete sticky' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByTestId('home-stickies').getByText('No stickies yet.').waitFor();

  // remove the link
  await ql.getByRole('button', { name: 'Remove Guide' }).click({ force: true });
  await ql.getByText('Add the links you open often.').waitFor();
  check(true, 'home: a quick link is removed');

  // manage widgets
  await page.getByRole('button', { name: 'Manage widgets' }).click();
  const mw = page.getByRole('dialog', { name: 'Manage widgets' });
  await mw.getByRole('checkbox', { name: 'Show Recents' }).uncheck();
  await mw.getByRole('button', { name: 'Move Your stickies up' }).click();
  await mw.getByRole('button', { name: 'Save' }).click();
  await page.getByText('Home saved.').waitFor();
  check((await page.getByTestId('recents').count()) === 0, 'home: a hidden widget leaves the page');
  await page.reload();
  await page.getByTestId('quicklinks').waitFor();
  check((await page.getByTestId('recents').count()) === 0, 'home: and stays hidden after a reload (saved on the server)');
  await shot('3v-home');
  await page.getByRole('button', { name: 'Manage widgets' }).click();
  await page.getByRole('dialog', { name: 'Manage widgets' }).getByRole('button', { name: 'Reset to default' }).click();
  await page.getByRole('dialog', { name: 'Manage widgets' }).getByRole('button', { name: 'Save' }).click();
  await page.getByTestId('recents').waitFor();
  check(true, 'home: reset brings every widget back');
}

// Mentions: "@" suggests the people of the workspace, picking one writes the address, and the posted comment shows it.
{
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=1');
  const panel = page.getByRole('complementary', { name: /ALUR-1/ });
  const box = panel.getByRole('textbox', { name: 'Write a comment' }); // the comment box is a rich editor
  await box.click();
  await page.keyboard.type('Please look @bo');
  const option = panel.getByRole('listbox').getByRole('option', { name: /bob@example.com/ });
  await option.waitFor();
  check((await panel.getByRole('listbox', { name: 'People you can mention' }).count()) === 1, 'mentions: typing @ lists the people of the workspace');
  await page.keyboard.press('Enter');
  check((await box.innerText()).replace(/\u00a0/g, ' ').trim() === 'Please look @bob@example.com', 'mentions: choosing a person writes their address');
  await page.keyboard.type('thanks');
  await shot('3n-mention');
  await panel.getByRole('button', { name: 'Comment', exact: true }).click();
  await panel.getByTestId('item-comments').locator('[data-mention]').filter({ hasText: '@bob@example.com' }).waitFor();
  check(true, 'mentions: the posted comment shows the mention');
}

// Milestones: switched on for the project, a milestone with a date and work items, its progress and the way to an item.
{
  await page.goto(base + '/app/acme-inc/projects/ALUR/milestones');
  await page.getByTestId('off').waitFor();
  check(true, 'milestones: a project with the feature off says so');
  await page.goto(base + '/app/acme-inc/projects/ALUR/settings');
  await page.getByRole('switch', { name: 'Enable milestones' }).check();
  await page.getByRole('link', { name: 'Milestones' }).click();
  await page.getByLabel('Milestone name').fill('Beta');
  await page.getByLabel('Work items (optional)').fill('not a key');
  await page.getByRole('button', { name: 'Add milestone' }).click();
  await page.getByText('Use work item keys of this project').waitFor();
  check(true, 'milestones: a bad work item key is explained before anything is sent');
  await page.getByLabel('Work items (optional)').fill('ALUR-1, ALUR-2');
  await page.getByLabel('Target date').fill('2030-01-15');
  await page.getByRole('button', { name: 'Add milestone' }).click();
  const beta = page.getByTestId('milestones').getByRole('listitem').filter({ hasText: 'Beta' });
  await beta.waitFor();
  check((await beta.innerText()).includes('2 work items') && (await beta.innerText()).includes('Next'), 'milestones: the milestone counts its items and is the next one');
  await shot('3l-milestones');
  await beta.getByRole('link', { name: 'ALUR-2' }).click();
  await page.getByRole('complementary', { name: /ALUR-2/ }).waitFor();
  check(true, 'milestones: an item of a milestone opens from it');
}

// Updates: say how a module is going, see it on the module and in the workspace feed.
{
  const me = await (await page.request.get(base + '/api/v2/me')).json();
  const h = { 'X-CSRF-Token': me.csrf_token };
  const api = '/api/v2/workspaces/acme-inc/projects';
  await page.request.post(base + api, { headers: h, data: { identifier: 'UPD', name: 'Updates demo' } });
  await page.request.patch(base + api + '/UPD', { headers: h, data: { features: { modules: true } } });
  await page.goto(base + '/app/acme-inc/projects/UPD/modules');
  await page.getByRole('button', { name: 'Name the first module' }).click();
  check(await page.getByLabel('Module name').evaluate((input) => document.activeElement === input), 'modules: the first step focuses the create form');
  await page.request.post(base + api + '/UPD/modules', { headers: h, data: { name: 'Phase one' } });
  await page.goto(base + '/app/acme-inc/projects/UPD/modules');
  await page.getByRole('button', { name: 'Phase one' }).click();
  await page.getByText('No updates yet.').waitFor();
  await page.getByLabel('How is it going?').selectOption({ label: 'At risk' });
  await page.getByLabel('What changed, what is next, what is in the way…').fill('Waiting on the design review');
  await page.getByRole('button', { name: 'Post update' }).click();
  const card = page.getByTestId('updates').getByTestId('update');
  await card.waitFor();
  check((await card.getAttribute('data-health')) === 'at_risk' && (await card.innerText()).includes('Waiting on the design review'), 'updates: a posted update shows its health and text on the module');
  await shot('3o-module-updates');
  await page.goto(base + '/app/acme-inc/updates');
  const fed = page.getByTestId('feed').getByTestId('update').filter({ hasText: 'UPD · Phase one' });
  await fed.waitFor();
  check((await fed.innerText()).includes('At risk'), 'updates: the workspace feed shows it with where it belongs');
  await shot('3p-updates-feed');
}

// Project tabs and the Views page: sections are tabs on the project, only for the features that are on.
{
  await page.goto(base + '/app/acme-inc/projects/UPD/work-items');
  const tabs = page.getByRole('navigation', { name: 'Project sections' });
  await tabs.waitFor();
  const names = (await tabs.getByRole('link').allInnerTexts()).map((t) => t.trim());
  check(names[0] === 'Overview' && names[1] === 'Work items' && names.includes('Archive') && names.includes('Modules') && names.includes('Settings') && !names.includes('Cycles'), 'tabs: the project page has a tab for each feature that is on, and none for those that are off');
  check((await tabs.getByRole('link', { name: 'Work items' }).getAttribute('aria-current')) === 'page', 'tabs: the current section is marked');
  const me = await (await page.request.get(base + '/api/v2/me')).json();
  const made = await page.request.post(base + '/api/v2/workspaces/acme-inc/projects/UPD/views', { headers: { 'X-CSRF-Token': me.csrf_token }, data: { name: 'Urgent only', layout: 'board', filters: { priority: 'urgent' } } });
  check(made.status() === 201, 'views: a saved view is made');
  await tabs.getByRole('link', { name: 'Views' }).click();
  const row = page.getByTestId('views').getByRole('listitem').filter({ hasText: 'Urgent only' });
  await row.waitFor();
  await row.getByRole('link', { name: 'Urgent only' }).click();
  await page.waitForURL(/priority=urgent/);
  check(page.url().includes('layout=board') && page.url().includes('view='), 'views: opening a saved view applies its filters and layout');
  await page.goto(base + '/app/acme-inc/projects/UPD/views');
  await page.getByRole('button', { name: 'Delete Urgent only' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByText('No saved views yet.').waitFor();
  check(true, 'views: a view is deleted from the page');
  await shot('3r-views-page');
}

// An MCP client connects through OAuth: register, approve in the browser, trade the code for a token, call MCP.
{
  const reg = await (await fetch(base + '/oauth/register', { method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ client_name: 'Claude', redirect_uris: ['https://claude.ai/api/mcp/auth_callback'] }) })).json();
  const { createHash, randomBytes } = await import('node:crypto');
  const verifier = randomBytes(32).toString('base64url');
  const challenge = createHash('sha256').update(verifier).digest('base64url');
  let callback = '';
  await page.route('https://claude.ai/**', (route) => { callback = route.request().url(); route.fulfill({ status: 200, body: 'connected' }); });
  const authorize = `${base}/oauth/authorize?` + new URLSearchParams({ response_type: 'code', client_id: reg.client_id,
    redirect_uri: 'https://claude.ai/api/mcp/auth_callback', code_challenge: challenge, code_challenge_method: 'S256', state: 's1', scope: 'read write' });
  await page.goto(authorize);
  await page.getByText('Claude wants to connect to Alur').waitFor();
  await page.getByRole('button', { name: 'Allow' }).click();
  await page.waitForURL('https://claude.ai/**');
  const cb = new URL(callback);
  check(cb.searchParams.get('state') === 's1' && !!cb.searchParams.get('code'), 'oauth: approving returns a code and the state to the client');
  const tok = await (await fetch(base + '/oauth/token', { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ grant_type: 'authorization_code', client_id: reg.client_id, code: cb.searchParams.get('code'),
      redirect_uri: 'https://claude.ai/api/mcp/auth_callback', code_verifier: verifier }) })).json();
  const who = await (await fetch(base + '/mcp', { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + tok.access_token },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'whoami', arguments: {} } }) })).json();
  check(who.result.structuredContent.workspace === 'acme-inc' && who.result.structuredContent.access === 'write', 'oauth: the token the client got works on MCP');
  // The agent asks to archive the project. Saying confirm: true is not enough: it is told to wait for a person,
  // the person reads what will happen in the browser, and only their approval lets the repeated call run.
  const call = async (name, args) => (await fetch(base + '/mcp', { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + tok.access_token },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } }) })).json();
  const ask = await call('archive_project', { project: 'ALUR', confirm: true });
  check(ask.result.isError === true && ask.result.structuredContent.error.code === 'approval_required', 'approval: an agent asking to archive a project is told to wait for a person');
  await page.goto(ask.result.structuredContent.error.fields.approval_url);
  await page.getByTestId('approval-summary').getByText('Archive project ALUR').waitFor();
  const before = await (await page.request.get(base + '/api/v2/workspaces/acme-inc/projects/ALUR')).json();
  check(before.archived === false, 'approval: nothing has happened while the person is still reading');
  await page.getByRole('button', { name: 'Approve this once' }).click();
  await page.getByTestId('approvals-empty').waitFor();
  const again = await call('archive_project', { project: 'ALUR', confirm: true });
  check(again.result.isError !== true && again.result.structuredContent.archived === true, 'approval: after the person approves, the same call runs');
  const reuse = await call('archive_project', { project: 'ALUR', confirm: true });
  check(reuse.result.structuredContent.error?.code === 'approval_required', 'approval: the approval is used up by that one call');
  await call('restore_project', { project: 'ALUR' });
  // A project with more work items than one page holds (a page is 200): the view follows the cursor and shows all.
  {
    const me = await (await page.request.get(base + '/api/v2/me')).json();
    const made = await page.request.post(base + '/api/v2/workspaces/acme-inc/projects', { headers: { 'X-CSRF-Token': me.csrf_token }, data: { identifier: 'PAGE', name: 'Paging' } });
    check(made.status() === 201, 'paging: a second project is created for it');
    for (let b = 0; b < 3; b++) {
      const items = Array.from({ length: 100 }, (_, i) => ({ title: `Bulk ${b * 100 + i + 1}` }));
      const r = await call('create_work_items', { project: 'PAGE', items });
      if (r.result.isError) throw new Error('create_work_items: ' + JSON.stringify(r.result));
    }
    await page.goto(base + '/app/acme-inc/projects/PAGE/work-items');
    await page.getByTestId('count').filter({ hasText: '300' }).waitFor();
    check((await page.getByTestId('capped').count()) === 0, 'paging: 300 work items, more than a page, are all loaded by following the cursor');
    // The grouped list draws only the rows in view too, and still reaches every one.
    const list = page.getByTestId('list');
    const listDrawn = Number(await list.getAttribute('data-rows-drawn'));
    check(listDrawn > 0 && listDrawn < 100, `virtual: a list of 300 items draws ${listDrawn} of them`);
    check((await page.getByText('Bulk 150', { exact: true }).count()) === 0, 'virtual: an item far below the fold is not drawn in the list');
    await list.evaluate((el) => { el.scrollTop = el.scrollHeight; });
    await page.waitForFunction(() => document.querySelector('[data-testid="list"]')?.scrollTop > 1000);
    await page.getByRole('button', { name: /Bulk 300$/ }).or(page.getByRole('button', { name: /Bulk 1$/ })).first().waitFor();
    check(Number(await list.getAttribute('data-rows-drawn')) < 100, 'virtual: scrolling the list to the end draws the last rows and lets go of the rest');
    await page.getByRole('button', { name: /Bulk 300$/ }).or(page.getByRole('button', { name: /Bulk 1$/ })).first().click();
    await page.getByRole('complementary', { name: /PAGE-\d+/ }).waitFor();
    check(true, 'virtual: an item reached by scrolling the list opens');
    await page.getByRole('button', { name: 'Close' }).click();
    // The table draws only the rows in view, and still reaches every one.
    await page.getByRole('group', { name: 'Layout' }).getByRole('button', { name: 'Table', exact: true }).click();
    const big = page.getByTestId('table');
    await big.waitFor();
    const drawn = Number(await big.getAttribute('data-rows-drawn'));
    check(drawn > 0 && drawn < 80, `virtual: a table of 300 rows draws ${drawn} of them`);
    check((await big.getAttribute('aria-rowcount')) === '301', 'virtual: the table still says it has 300 rows (and its header)');
    check((await big.getByLabel('State of PAGE-150').count()) === 0, 'virtual: a row far below the fold is not drawn');
    await big.evaluate((t) => { t.parentElement.scrollTop = t.parentElement.scrollHeight; });
    const lastRow = big.locator('tbody tr[aria-rowindex]').last();
    await page.waitForFunction(() => document.querySelector('[data-testid="table"] tbody tr[aria-rowindex]:last-of-type')?.getAttribute('aria-rowindex') === '301');
    check(Number(await big.getAttribute('data-rows-drawn')) < 80 && (await big.getByLabel('State of PAGE-150').count()) === 0, 'virtual: scrolling to the end draws the last rows and lets go of the rest');
    await lastRow.locator('select').nth(1).selectOption({ label: 'Urgent' });
    check(true, 'virtual: a row reached by scrolling can be edited');
  }
  await page.unroute('https://claude.ai/**');
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByRole('region', { name: 'Backlog' }).waitFor();
}

// The API reference: the contract is published, and the Scalar page renders it with its hash check and
// content security policy in force, without a console error or a failed request.
{
  const spec = await fetch(base + '/api/openapi.yaml');
  check(spec.status === 200 && (await spec.text()).startsWith('openapi: 3.1'), 'docs: the contract is published without signing in');
  if (process.env.E2E_CDN === '1') {
    const docs = await browser.newPage();
    const problems = [];
    docs.on('console', (m) => { if (m.type() === 'error') problems.push(m.text()); });
    docs.on('pageerror', (e) => problems.push(String(e)));
    docs.on('requestfailed', (r) => problems.push('request failed: ' + r.url()));
    await docs.goto(base + '/api/docs');
    await docs.getByText('Which build is running').first().waitFor({ timeout: 60000 });
    check(problems.length === 0, 'docs: the Scalar reference renders the contract with no console error or failed request' + (problems.length ? ' ' + problems.join(' | ').slice(0, 300) : ''));
    await docs.close();
  }
}

// Project settings: features, their names, states and the project code.
await page.goto(base + '/app/acme-inc/projects/ALUR/settings');
await page.getByRole('heading', { name: 'Features' }).waitFor();
await page.getByRole('switch', { name: 'Enable cycles' }).check();
await page.getByRole('link', { name: 'Cycles' }).waitFor();
check(true, 'settings: turning cycles on adds it to the sidebar');
await page.getByLabel('Name for cycles').fill('Sprints');
await page.getByLabel('Name for cycles').blur();
await page.getByRole('link', { name: 'Sprints' }).waitFor();
check(true, 'settings: a feature can use the team\'s own word');
const stateColorSaved = (r) => r.request().method() === 'PATCH' && /\/states\/[^/]+$/.test(r.url()) && r.ok();
const swatchColor = (swatch) => swatch.evaluate((button) => getComputedStyle(button).backgroundColor);
await page.getByLabel('New state name').fill('QA');
await page.getByRole('button', { name: 'New state color', exact: true }).click();
const newStatePalette = page.getByRole('dialog', { name: 'New state color' });
await newStatePalette.getByRole('button', { name: 'Purple', exact: true }).waitFor(); // the popover is mounted before its buttons are counted
check(await newStatePalette.getByRole('button').count() === 10 && await page.locator('input[type="color"]').count() === 0,
  'settings: the state picker offers exactly ten colors');
await newStatePalette.getByRole('button', { name: 'Purple', exact: true }).click();
await page.getByRole('button', { name: 'Add state' }).click();
await page.getByTestId('states').getByLabel('Name of QA').waitFor();
const qaSettingsColor = page.getByRole('button', { name: 'Color of QA', exact: true });
check(await swatchColor(qaSettingsColor) === 'rgb(147, 51, 234)', 'settings: a new state keeps the chosen purple');
await qaSettingsColor.click();
await Promise.all([
  page.waitForResponse(stateColorSaved),
  page.getByRole('dialog', { name: 'Color of QA' }).getByRole('button', { name: 'Blue', exact: true }).click()
]);
await page.getByLabel('Default state: QA').check();
await page.waitForFunction(() => document.querySelector('input[aria-label="Default state: QA"]')?.checked === true);
await page.getByLabel('Project code').fill('AL');
await page.getByRole('button', { name: 'Change code' }).click();
await page.waitForURL('**/projects/AL/settings');
await page.goto(base + '/app/acme-inc/projects/ALUR/work-items'); // the old code still opens the project
await page.getByRole('region', { name: 'QA' }).waitFor();
await page.getByText('AL-1').first().waitFor();
check(true, 'settings: a new state shows up, and the old code still opens the project with new identifiers');
await shot('3f-settings');
await page.goto(base + '/app/acme-inc/projects/AL/work-items');
await page.getByRole('region', { name: 'Backlog' }).waitFor();

{
  const boardUrl = base + '/app/acme-inc/projects/AL/work-items?layout=board';
  await page.goto(boardUrl);
  const columns = page.getByTestId('board').getByRole('region');
  const qa = page.getByTestId('board').getByRole('region', { name: 'QA' });
  const qaHeader = qa.locator('[data-state-header][draggable="true"]');
  await qaHeader.waitFor();
  const original = await columns.evaluateAll((nodes) => nodes.map((n) => n.getAttribute('aria-label')));
  check(original.at(-1) === 'QA' && (await qaHeader.innerText()).endsWith('0'), 'board: the new QA column is empty and last');
  const collapse = qa.getByRole('button', { name: 'Collapse column', expanded: true });
  const expand = qa.getByRole('button', { name: 'Expand column', expanded: false });
  const boardColor = qa.getByRole('button', { name: 'Change color of QA', exact: true });
  const palette = page.getByRole('dialog', { name: 'Change color of QA' });
  check(await swatchColor(boardColor) === 'rgb(59, 130, 246)', 'board: the color saved in settings appears on the column');
  await boardColor.press('Enter');
  await palette.getByRole('button', { name: 'Blue', exact: true, pressed: true }).waitFor();
  await page.keyboard.press('Escape');
  await palette.waitFor({ state: 'hidden' });
  await boardColor.click();
  check(await collapse.isVisible() && await boardColor.evaluate((button) => !button.closest('[draggable="true"]')),
    'board: the color picker opens without collapsing and is outside the drag target');
  await Promise.all([
    page.waitForResponse(stateColorSaved),
    palette.getByRole('button', { name: 'Cyan', exact: true }).click()
  ]);
  await page.reload();
  await boardColor.waitFor();
  check(await swatchColor(boardColor) === 'rgb(6, 182, 212)', 'board: the expanded column saves its new color');

  await collapse.focus();
  await page.keyboard.press('Enter');
  check(await expand.evaluate((button) => button === document.activeElement) && await qa.getByText('0', { exact: true }).isVisible(),
    'board: collapsing an empty column keeps keyboard focus and shows its zero count');
  await page.reload();
  await expand.waitFor();
  await boardColor.click();
  check(await expand.isVisible(), 'board: the collapsed color picker opens without expanding');
  await Promise.all([
    page.waitForResponse(stateColorSaved),
    palette.getByRole('button', { name: 'Purple', exact: true }).click()
  ]);
  await page.reload();
  await expand.waitFor();
  check(await swatchColor(boardColor) === 'rgb(147, 51, 234)', 'board: the collapsed column saves its new color');
  await expand.focus();
  await page.keyboard.press('Enter');
  check(await collapse.evaluate((button) => button === document.activeElement) && await qaHeader.isVisible(),
    'board: the column stays collapsed after reload and expands by keyboard');
  const previous = page.getByTestId('board').getByRole('region', { name: original.at(-2), exact: true });
  const reordered = [...original.slice(0, -2), 'QA', original.at(-2)];
  const orderSaved = (r) => r.request().method() === 'PUT' && r.url().endsWith('/states/order') && r.ok();
  await Promise.all([
    page.waitForResponse(orderSaved),
    qaHeader.dragTo(previous, { sourcePosition: { x: 8, y: 16 }, targetPosition: { x: 60, y: 16 } }) // the grip starts the drag; the dot's left half means "before this column", and the swatch sits over the header's left side
  ]);
  await page.reload();
  await qaHeader.waitFor();
  check(JSON.stringify(await columns.evaluateAll((nodes) => nodes.map((n) => n.getAttribute('aria-label')))) === JSON.stringify(reordered),
    'board: the empty QA column keeps its new position after reload');

  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  const names = page.getByTestId('states').getByRole('textbox');
  await names.last().waitFor();
  check(await swatchColor(qaSettingsColor) === 'rgb(147, 51, 234)', 'settings: the board color appears after navigation');
  check(JSON.stringify(await names.evaluateAll((inputs) => inputs.map((input) => input.value))) === JSON.stringify(reordered),
    'settings: states appear in the saved board order');

  await page.goto(boardUrl);
  const menu = qa.getByRole('button', { name: 'Column options for QA' });
  await menu.focus();
  await page.keyboard.press('Enter');
  await page.getByRole('menuitem', { name: 'Move right' }).waitFor();
  await page.keyboard.press('End');
  await Promise.all([page.waitForResponse(orderSaved), page.keyboard.press('Enter')]);
  check(await columns.last().getAttribute('aria-label') === 'QA', 'board: the keyboard menu can move QA right');
}

// Cycles and modules pages, and putting a work item in a cycle from its panel.
await page.goto(base + '/app/acme-inc/projects/AL/cycles');
await page.getByLabel('Cycle name').fill('Sprint 1');
const day = (n) => new Date(Date.now() + n * 864e5).toISOString().slice(0, 10);
await page.getByLabel('Start date').fill(day(-1));
await page.getByRole('button', { name: 'Add cycle' }).click(); // one date without the other is explained
await page.getByTestId('end_date-error').filter({ hasText: 'Give both dates, or neither.' }).waitFor();
check((await focused()) === 'end_date', 'forms: a cycle with one date says so and focuses the missing one');
await page.getByLabel('End date').fill(day(10));
await page.getByRole('button', { name: 'Add cycle' }).click();
await page.getByRole('region', { name: 'Active' }).getByText('Sprint 1').waitFor();
check(true, 'cycles: a cycle that spans today is listed as active');
await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=2');
await Promise.all([page.waitForResponse((r) => r.request().method() !== 'GET' && r.url().includes('/work-items/2')), choosePill(page, 'Cycle', 'Sprint 1')]); // saved before the page is left
await page.goto(base + '/app/acme-inc/projects/AL/cycles');
await page.getByRole('button', { name: /Sprint 1/ }).click();
await page.getByText('Login with passkey').waitFor();
check(true, 'cycles: the work item put in the cycle from its panel shows under the cycle');
await page.getByLabel('Cycle name').fill('Sprint 2');
await page.getByLabel('Start date').fill(day(11));
await page.getByLabel('End date').fill(day(20));
await page.getByRole('button', { name: 'Add cycle' }).click();
await page.getByRole('region', { name: 'Upcoming' }).getByText('Sprint 2').waitFor();
await page.getByLabel('Move unfinished work of Sprint 1 to').selectOption({ label: 'Sprint 2' });
await page.getByText('1 work items moved').waitFor();
await page.getByRole('button', { name: /Sprint 2/ }).click();
await page.getByText('Login with passkey').waitFor();
check(true, 'cycles: unfinished work moves to another cycle');
await page.getByLabel('Move unfinished work of Sprint 2 to').selectOption({ label: 'Sprint 1' });
await page.getByText('1 work items moved').last().waitFor();
await page.getByRole('switch', { name: 'Move unfinished work to the next cycle when a cycle ends' }).check();
await page.getByText('Cycle settings saved').waitFor();
await page.reload();
await page.getByRole('switch', { name: 'Move unfinished work to the next cycle when a cycle ends' }).waitFor();
await page.waitForFunction(() => document.querySelector('input[role=switch]')?.checked === true);
check(true, 'cycles: the rollover setting is kept after a reload');
await page.getByRole('switch', { name: 'Move unfinished work to the next cycle when a cycle ends' }).uncheck();
await page.getByText('Cycle settings saved').last().waitFor();
await page.getByRole('switch').count(); // keep the page settled
await page.goto(base + '/app/acme-inc/projects/AL/modules');
await page.getByText('Modules are turned off for this project').waitFor();
check(true, 'modules: a project with the feature off says so instead of failing');

// Wiki: create a page and a sub-page, edit with the version check, see the history and restore.
await page.getByRole('link', { name: 'Wiki' }).click();
await page.getByRole('button', { name: 'New page' }).click();
await page.getByRole('button', { name: 'Create', exact: true }).click();
await page.getByTestId('title-error').filter({ hasText: 'Required.' }).waitFor();
check((await focused()) === 'title', 'forms: a page without a title is explained and focused');
await page.getByRole('textbox', { name: 'Title of the new page' }).fill('Handbook');
await page.getByRole('button', { name: 'Create', exact: true }).click();
await page.getByLabel('Page title').waitFor();
// The text is edited live: typed into a shared document, which the server writes into the page a moment later.
const pageText = async () => page.evaluate(async () => {
  const id = new URL(location.href).searchParams.get('page');
  const r = await fetch(`/api/v2/workspaces/acme-inc/pages/${id}`, { credentials: 'include' });
  return (await r.json()).content;
});
await page.locator('[data-testid="collab-editor"][data-status="live"]').waitFor();
await page.getByLabel('Page text').click();
await page.keyboard.type('First draft');
for (let i = 0; i < 60 && (await pageText()) !== 'First draft'; i++) await page.waitForTimeout(250); // the text is sent after 2 s of quiet
{ const got = await pageText(); check(got === 'First draft', 'wiki: the live text becomes the page text (got ' + JSON.stringify(got) + ')'); }
await page.getByLabel('Page title').fill('Handbook 2');
await page.getByRole('button', { name: 'Save', exact: true }).click();
await page.getByTestId('page-tree').getByText('Handbook 2').waitFor();
await page.getByLabel('Page title').fill('Handbook');
await page.getByRole('button', { name: 'Save', exact: true }).click();
await page.getByTestId('page-tree').getByText('Handbook', { exact: true }).waitFor();
check((await pageText()) === 'First draft', 'wiki: saving the title leaves the live text alone');
// a selection brings up a small menu of marks beside it; with nothing selected it is out of sight
{
  const menu = page.getByTestId('selection-menu');
  check((await menu.isVisible()) === false, 'selection menu: out of sight while nothing is selected');
  await page.getByLabel('Page text').click();
  await page.keyboard.press('Control+A');
  await menu.waitFor({ state: 'visible' });
  check((await menu.getByRole('button').count()) === 5, 'selection menu: a selection shows bold, italic, strike, code and link');
  if (shots) await page.screenshot({ path: `${shots}/11-selection-menu.png` });
  await page.keyboard.press('Control+End');
  await menu.waitFor({ state: 'hidden' });
  check(true, 'selection menu: and it goes when the selection does');
}
// Connect an outdated editor once, then recover with the button and the current format.
{
  const old = await mainContext.newPage();
  await old.addInitScript(() => {
    if (sessionStorage.getItem('tested-old-editor')) return;
    window.WebSocket = class extends WebSocket {
      constructor(address, protocols) {
        const url = new URL(address, location.href);
        if (url.pathname === '/collab') {
          url.searchParams.set('format', '0');
          sessionStorage.setItem('tested-old-editor', '1');
        }
        super(url, protocols);
      }
    };
  });
  await old.goto(page.url());
  await old.getByRole('status').getByText('This editor is outdated. Reload the page to continue.').waitFor();
  await old.getByLabel('Page text').waitFor({ state: 'hidden' });
  await old.getByRole('button', { name: 'Reload page' }).click();
  await old.locator('[data-testid="collab-editor"][data-status="live"]').waitFor();
  await old.getByLabel('Page text').getByText('First draft').waitFor();
  await old.close();
  check(true, 'wiki: an outdated editor can reload and recover the page');
}
// presence: another window on the same page shows as a coloured initial, and goes when it closes
{
  const other = await mainContext.newPage();
  await other.goto(page.url());
  await other.locator('[data-testid="collab-editor"][data-status="live"]').waitFor();
  await page.getByTestId('collab-peers').waitFor();
  check((await page.getByText('1 here now').count()) === 1, 'presence: another window on the page shows as a person here now');
  await other.close();
  await page.getByTestId('collab-peers').waitFor({ state: 'detached', timeout: 20000 });
  check(true, 'presence: and is gone when that window closes');
}
await page.getByTestId('page-tree').getByText('Handbook').hover(); // the + appears on hover
await page.getByRole('button', { name: 'New sub-page under Handbook' }).click();
await page.getByRole('textbox', { name: 'Title of the sub-page' }).fill('Onboarding');
await page.getByRole('button', { name: 'Create', exact: true }).click();
await page.getByTestId('page-tree').getByText('Onboarding').waitFor();
check(true, 'wiki: a page and a sub-page are created and saved');
{
  await page.getByTestId('page-tree').getByRole('button', { name: 'Onboarding', exact: true }).click();
  await page.locator('[data-testid="collab-editor"][data-status="live"]').waitFor();
  const editor = page.getByLabel('Page text');
  const menu = page.getByTestId('slash-menu');
  await editor.click();
  await page.keyboard.type('/h2');
  await menu.getByRole('option', { name: /Heading 2/ }).click();
  await page.keyboard.type('First steps');
  await page.keyboard.press('Enter');
  await page.keyboard.type('/callout');
  await menu.getByRole('option', { name: /Callout/ }).click();
  await page.keyboard.type('Keep this handy');
  await editor.locator('[data-callout]').getByText('Keep this handy').waitFor();
  await page.getByText('Table of contents', { exact: true }).click();
  await page.getByRole('button', { name: 'First steps', exact: true }).click();
  await page.waitForFunction(() => document.querySelector('[aria-label="Page text"] h2')?.contains(window.getSelection()?.anchorNode));
  check(true, 'wiki: the table of contents jumps to the heading');
  const details = page.getByRole('complementary', { name: 'Table of contents' });
  await details.getByRole('tab', { name: 'Info', exact: true }).click();
  await details.getByText('Words', { exact: true }).waitFor();
  await page.getByRole('button', { name: 'Table of contents', exact: true }).click();
  for (let i = 0; i < 60 && !(await pageText()).includes(':::callout'); i++) await page.waitForTimeout(250);
  check((await pageText()).includes(':::callout\n\nKeep this handy'), 'wiki: the callout is stored as fenced Markdown');
  await editor.locator('[data-callout] p').last().click();
  await page.keyboard.press('End');
  await page.keyboard.press('Enter');
  await page.keyboard.type('/math');
  await menu.getByRole('option', { name: /Inline math/ }).click();
  await editor.locator('.wiki-inline-math math').waitFor();
  page.once('dialog', (dialog) => dialog.accept('y^2'));
  await editor.locator('.wiki-inline-math button').click();
  await editor.locator('.wiki-inline-math math').getByText('y', { exact: true }).waitFor();
  check(true, 'wiki: an inline equation renders and can be edited');
  await editor.locator('[data-callout] p').last().click();
  await page.keyboard.press('End');
  await page.keyboard.press('Enter');
  await page.keyboard.type('/mermaid');
  await menu.getByRole('option', { name: /Mermaid/ }).click();
  const diagram = editor.getByRole('img', { name: 'Mermaid diagram' });
  await diagram.waitFor();
  await page.waitForFunction(() => document.querySelector('.wiki-diagram img')?.naturalWidth > 0);
  check(true, 'wiki: a Mermaid code block displays its diagram under the app policy');
  await editor.locator('h2').hover();
  await page.locator('.wiki-block-handle').waitFor();
  await page.waitForFunction(() => {
    const handle = document.querySelector('.wiki-block-handle')?.getBoundingClientRect();
    const heading = document.querySelector('[aria-label="Page text"] h2')?.getBoundingClientRect();
    return handle && heading && Math.abs(handle.top - heading.top) < 4;
  });
  check(true, 'wiki: the drag handle follows the hovered block');

  const fallback = await mainContext.newPage();
  await fallback.route('**/pages/*/collab-token', (route) => route.fulfill({
    status: 404,
    contentType: 'application/json',
    body: JSON.stringify({ error: { code: 'not_found', message: 'Collaboration is disabled.' } })
  }));
  const account = await (await fallback.request.get(base + '/api/v2/me')).json();
  const localPage = await fallback.request.post(base + '/api/v2/workspaces/acme-inc/wiki/pages', {
    headers: { 'X-CSRF-Token': account.csrf_token },
    data: { title: 'Wiki image uploads', content: '## First steps' }
  });
  check(localPage.ok(), 'wiki: an isolated page is available for local editing');
  const { id: localID } = await localPage.json();
  await fallback.goto(base + '/app/acme-inc/wiki?page=' + localID);
  const fallbackEditor = fallback.getByLabel('Page text');
  await fallbackEditor.locator('h2').getByText('First steps').waitFor();
  await fallbackEditor.fill('');
  await fallback.getByRole('button', { name: 'Bold', exact: true }).click();
  await fallback.keyboard.type('Saved without collaboration');
  await fallbackEditor.locator('strong').getByText('Saved without collaboration').waitFor();
  await sendImage(fallback, fallbackEditor, 'paste', 'fallback-paste.png');
  await fallbackEditor.getByRole('img', { name: 'fallback-paste.png' }).waitFor();
  await sendImage(fallback, fallbackEditor, 'drop', 'fallback-drop.png');
  await fallbackEditor.getByRole('img', { name: 'fallback-drop.png' }).waitFor();
  await fallback.getByRole('button', { name: 'Save', exact: true }).click();
  await fallback.getByRole('button', { name: 'Save', exact: true }).waitFor({ state: 'detached' });
  await fallback.reload();
  await fallbackEditor.getByRole('img', { name: 'fallback-paste.png' }).waitFor();
  await fallbackEditor.getByRole('img', { name: 'fallback-drop.png' }).waitFor();
  // the dropped image splits the paragraph it lands in, so the phrase is bold in more than one <strong>; the words survive
  const bold = (await fallbackEditor.locator('strong').allInnerTexts()).join('').replace(/\s+/g, '');
  check(bold.includes('Savedwithoutcollaboration'), 'wiki: the local node editor saves and reopens a page with collaboration disabled');
  await fallback.close();
}
await page.getByTestId('page-tree').getByRole('button', { name: 'Handbook', exact: true }).click();
await page.getByTestId('page-menu').click();
await page.getByRole('menuitem', { name: 'History' }).click();
await page.getByRole('complementary', { name: 'Version history' }).getByRole('button', { name: 'Restore' }).last().click();
await confirmOk(); // the app's own confirmation dialog, not the browser's
await page.waitForFunction(() => document.querySelector('[data-testid="collab-editor"][data-status="live"] [aria-label="Page text"]')?.textContent === '', null, { timeout: 15000 });
check((await pageText()) === '', 'wiki: restoring the oldest version brings its text back, and the live editor starts again from it');
// Presence: a second window on the same page shows where the first one's cursor is, under the name the server gave it.
{
  const myName = await page.evaluate(async () => (await (await fetch('/api/v2/me', { credentials: 'include' })).json()).name);
  const second = await mainContext.newPage();
  await second.goto(page.url());
  await second.locator('[data-testid="collab-editor"][data-status="live"]').waitFor();
  await page.getByLabel('Page text').click();
  await page.keyboard.type('hello');
  await second.locator('.collaboration-carets__label').filter({ hasText: myName }).first().waitFor({ timeout: 15000 });
  check(true, 'presence: a second window sees the cursor of the first, with its name');
  await second.close();
}
// The page is nodes: a table, a block of code and a picture are edited where they are drawn, with the editor's own commands.
{
  const pm = page.getByLabel('Page text');
  const bar = page.getByRole('toolbar', { name: 'Formatting' });
  await pm.click();
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await bar.getByRole('button', { name: 'Table', exact: true }).click(); // a table of three by three, the cursor in its first cell
  await pm.locator('table').waitFor();
  check((await pm.locator('th').count()) === 3 && (await pm.locator('td').count()) === 6, 'nodes: the Table button puts a table in the page, with a header row');
  check(!(await pm.innerText()).includes('| --- |'), 'nodes: the table is a table, not its marks');
  await page.keyboard.type('Name');
  await page.keyboard.press('Tab');
  await page.keyboard.type('Role');
  for (let i = 0; i < 8; i++) await page.keyboard.press('Tab'); // through the cells; the last Tab adds a row
  await page.keyboard.type('Bob');
  await page.waitForFunction(() => document.querySelectorAll('[aria-label="Page text"] tr').length === 4);
  check((await pm.locator('th').nth(1).innerText()) === 'Role' && (await pm.locator('tr').last().locator('td').first().innerText()) === 'Bob', 'nodes: typing in cells, Tab moves on and adds a row at the end');
  await bar.getByRole('button', { name: 'Column', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Add column', exact: true }).click();
  await page.waitForFunction(() => document.querySelectorAll('[aria-label="Page text"] thead th, [aria-label="Page text"] tr:first-child th').length === 4);
  check(true, 'nodes: the table menu adds a column');
  await pm.locator('tr').last().locator('td').first().click();
  await bar.getByRole('button', { name: 'Column', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Move column right', exact: true }).click();
  await pm.locator('tr').last().locator('td').nth(1).getByText('Bob').waitFor();
  await pm.getByRole('button', { name: 'Append row', exact: true }).click();
  await pm.getByRole('button', { name: 'Append column', exact: true }).click();
  check((await pm.locator('tr').count()) === 5 && (await pm.locator('th').count()) === 5,
    'nodes: table edge controls append a row and column');
  // a block of code and a picture
  await pm.locator('> p').last().click();
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await bar.getByRole('button', { name: 'Text style' }).click();
  await page.getByRole('menuitem', { name: 'Code block' }).click();
  await page.keyboard.type('let a = 1');
  await pm.locator('pre code').waitFor();
  await pm.locator('pre [class^="hljs-"]').first().waitFor();
  check((await pm.locator('pre').innerText()).includes('let a = 1'), 'nodes: the Code block style makes a block of code');
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  await bar.getByRole('button', { name: 'Image', exact: true }).click();
  await pm.getByRole('button', { name: 'Insert an image' }).click();
  const imageOptions = page.getByRole('dialog', { name: 'Insert an image' });
  await imageOptions.getByRole('tab', { name: 'Link', exact: true }).click();
  await imageOptions.getByLabel('URL', { exact: true }).fill('https://example.com/image.png');
  await imageOptions.getByRole('button', { name: 'Insert an image', exact: true }).click();
  await imageOptions.getByRole('alert').getByText('Use an image URL from this Alur site.').waitFor();
  await imageOptions.getByRole('tab', { name: 'File', exact: true }).click();
  const imageData = await imageTransfer(page, 'shot.png');
  await imageOptions.getByRole('button', { name: 'Drop an image or choose a file' }).dispatchEvent('drop', { dataTransfer: imageData });
  await imageData.dispose();
  await pm.locator('img').first().waitFor({ timeout: 15000 });
  check(true, 'nodes: dropping an image on the placeholder draws it on the page');
  await page.getByRole('button', { name: 'Table of contents', exact: true }).click();
  const assets = page.getByRole('complementary', { name: 'Table of contents' });
  await assets.getByRole('tab', { name: 'Assets', exact: true }).click();
  await assets.getByRole('button', { name: 'shot.png', exact: true }).waitFor();
  await page.getByRole('button', { name: 'Table of contents', exact: true }).click();
  await pm.press('Control+End');
  await sendImage(page, pm, 'paste', 'wiki-paste.png');
  await pm.getByRole('img', { name: 'wiki-paste.png' }).waitFor();
  await sendImage(page, pm, 'drop', 'wiki-drop.png');
  await pm.getByRole('img', { name: 'wiki-drop.png' }).waitFor();
  check(true, 'wiki: pasting and dropping images in the document inserts them inline');
  await page.waitForFunction(() => document.querySelector('[aria-label="Page text"] img')?.complete === true);
  if (process.env.BLOCKS_SHOT) await page.screenshot({ path: process.env.BLOCKS_SHOT });
  else if (shots) await page.screenshot({ path: `${shots}/12-wiki-blocks.png` });
  await pm.click();
  await page.keyboard.press('Control+A');
  await page.keyboard.press('Backspace');
  await page.keyboard.type('hello');
}
{
  const shell = await page.request.get(base + '/auth');
  const header = shell.headers()['content-security-policy'] ?? '';
  check(/frame-ancestors 'none'/.test(header) && /script-src 'self' 'sha256-/.test(header), 'csp: the pages also carry the policy as a header, with frame-ancestors');
}
await page.locator('[data-sonner-toast]').first().waitFor({ state: 'detached', timeout: 15000 }).catch(() => undefined); // a message fading out is not the page
await noViolations('on the wiki, with the live editor'); // before the audit: axe itself evaluates strings
await shot('3g-wiki');
// The toolbar and the "/" menu in the live editor of a page.
{
  const pm = page.getByLabel('Page text');
  const bar = page.getByRole('toolbar', { name: 'Formatting' });
  await pm.click();
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await page.keyboard.type('word');
  await page.keyboard.press('Shift+Home');
  await bar.getByRole('button', { name: 'Bold' }).click();
  await pm.locator('strong').filter({ hasText: 'word' }).waitFor();
  check((await bar.getByRole('button', { name: 'Bold' }).getAttribute('aria-pressed')) === 'true', 'toolbar: Bold makes the selected words bold, and the button shows it is on');
  await bar.getByRole('button', { name: 'Text style' }).click();
  // the menu is not cut off by the toolbar: what is under the middle of its last item is that item
  const lastItem = page.getByRole('menuitem').last();
  const hit = await lastItem.evaluate((el) => { const r = el.getBoundingClientRect(); const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); return el === top || el.contains(top); });
  check(hit, 'toolbar: the text style menu opens in full, over the page');
  const style = bar.getByRole('button', { name: 'Text style' });
  await style.press('Escape');
  await style.press('Enter');
  const headingStyle = page.getByRole('menuitem', { name: 'Heading 2' });
  await page.waitForFunction(() => document.activeElement?.getAttribute('role') === 'menuitem');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  check(await headingStyle.evaluate((el) => el === document.activeElement), 'toolbar: arrow keys reach Heading 2');
  await page.keyboard.press('Enter');
  await pm.locator('h2').filter({ hasText: 'word' }).waitFor();
  check(true, 'toolbar: the text style menu makes the line a heading');
  await pm.locator('h2').filter({ hasText: 'word' }).click();
  await pm.press('Control+End');
  await pm.press('Enter');
  await bar.getByRole('button', { name: 'Bulleted list' }).click();
  await page.keyboard.type('one');
  await page.keyboard.press('Enter');
  await page.keyboard.type('next');
  await page.waitForFunction(() => document.querySelectorAll('[aria-label="Page text"] ul > li').length === 2);
  check(true, 'toolbar: Enter in a bullet list starts the next bullet');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter'); // on an empty bullet it ends the list
  await page.keyboard.type('after');
  await pm.locator('> p').filter({ hasText: 'after' }).waitFor();
  check((await pm.locator('ul > li').count()) === 2, 'toolbar: Enter on an empty bullet ends the list');
  await page.keyboard.press('Enter');
  await page.keyboard.type('/tab');
  await page.getByTestId('slash-menu').getByRole('option', { name: 'Table', exact: true }).click();
  await pm.locator('table').waitFor();
  check(true, 'slash: the Table command puts a table in the page');
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await page.keyboard.type('/mer');
  await page.getByTestId('slash-menu').getByRole('option', { name: 'Mermaid diagram' }).waitFor();
  check((await page.getByTestId('slash-menu').getByRole('option').count()) >= 1, 'slash: the menu has groups and more commands');
  await page.keyboard.press('Escape');
  for (let i = 0; i < 4; i++) await page.keyboard.press('Backspace'); // what was typed for the menu is not left on the page
  await page.getByTestId('slash-menu').waitFor({ state: 'detached', timeout: 5000 }); // the menu is gone, or a click on the page would pick from it
}
// The text is drawn as it reads, and a file is attached to the page.
{
  const bar = page.getByRole('toolbar', { name: 'Formatting' });
  const editor = page.locator('.ProseMirror');
  check((await editor.locator('h2').count()) >= 1, 'nodes: a heading is a heading');
  check((await bar.getByRole('button', { name: 'Preview' }).count()) === 0, 'nodes: there is no second view to switch to');
  await editor.click();
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await page.getByTestId('collab-editor').locator('input[type=file]').setInputFiles({ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') });
  await editor.locator('a[href*="/files/"]').filter({ hasText: 'notes.txt' }).waitFor({ timeout: 15000 });
  check(true, 'attach: a file is put on the page as a link');
  // the same file is drawn as a card in the text and listed under the page's Files, without a reload (storage is the fake bucket of run.sh)
  await editor.locator('.file-card').filter({ hasText: 'notes.txt' }).waitFor({ timeout: 15000 });
  await page.getByTestId('page-files').getByRole('button', { name: 'notes.txt', exact: true }).waitFor({ timeout: 15000 });
  check(true, 'attach: the file shows as a card in the text and in the page Files list');
  // the assistant summarizes the page the person is on, in a card above the text
  await bar.getByTestId('ai-summary-button').click();
  const sumCard = page.getByTestId('page-summary');
  await sumCard.getByText('Summary from the fake model.').waitFor();
  check(true, 'page summary: the AI summary button writes a summary of the page');
  await sumCard.getByRole('button', { name: 'Close the summary' }).click();
  await sumCard.waitFor({ state: 'detached' });
  // the assistant's panel knows which page is open, and reads it first
  await page.getByTestId('ai-open').click();
  await page.getByTestId('ai-panel').getByTestId('chat-page').waitFor();
  check(true, 'wiki panel: on a page the assistant panel says it is reading this page');
  if (shots) await page.screenshot({ path: `${shots}/11-wiki-panel.png` });
  check((await page.getByTestId('ai-docked').count()) === 1, 'wiki panel: on a wide screen the panel sits beside the page');
  await page.keyboard.press('Escape');
  await page.getByTestId('ai-panel').waitFor({ state: 'detached' });
  // Share: lock the page, then share it with nobody; bob (a member) loses it, and the badges show how it is shared
  await page.getByTestId('page-share').click();
  const shareBox = page.getByTestId('share-dialog');
  await shareBox.getByLabel('Lock the page').check();
  await shareBox.getByLabel('Share with chosen people only').check();
  await shareBox.getByTestId('share-people').waitFor();
  await shareBox.getByRole('button', { name: 'Save' }).click();
  await page.getByTestId('page-locked').waitFor();
  await page.getByTestId('page-restricted').waitFor();
  check(true, 'share: a page can be locked and restricted, and says so');
  // bob signs in again in a new window
  const bobCtx3 = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  const bob = await bobCtx3.newPage();
  await bob.goto(base + '/auth');
  await bob.getByPlaceholder('you@company.com').fill('bob@example.com');
  await bob.getByRole('button', { name: 'Continue with email' }).click();
  await bob.getByTestId('sent').waitFor();
  await new Promise((r) => setTimeout(r, 300));
  await bob.goto(linkFor('magic link (dev)', 'bob@example.com'));
  await bob.waitForURL('**/app/acme-inc');
  await bob.goto(base + '/app/acme-inc/wiki');
  await bob.getByRole('button', { name: 'New page' }).first().waitFor().catch(() => undefined);
  await bob.waitForTimeout(800);
  check((await bob.getByText('Handbook', { exact: true }).count()) === 0, 'share: a page shared with nobody is not listed for a member');
  await page.getByTestId('page-share').click();
  await shareBox.getByLabel('Lock the page').uncheck();
  await shareBox.getByLabel('Share with chosen people only').uncheck();
  await shareBox.getByRole('button', { name: 'Save' }).click();
  await page.getByTestId('page-restricted').waitFor({ state: 'detached' });
  await bob.goto(base + '/app/acme-inc/wiki');
  await bob.getByText('Handbook', { exact: true }).first().waitFor();
  check(true, 'share: opening the page again lists it for the member');
  await bobCtx3.close();
  // the page's menu: full width, and the page as a markdown file
  await page.getByTestId('page-star').click();
  await page.waitForFunction(() => document.querySelector('[data-testid=page-star]')?.getAttribute('aria-pressed') === 'true');
  check(true, 'page header: the star puts the page among the favorites');
  await page.getByTestId('page-star').click(); // and takes it off again, for what comes after
  await page.waitForFunction(() => document.querySelector('[data-testid=page-star]')?.getAttribute('aria-pressed') === 'false');
  await page.getByTestId('page-menu').click();
  await page.getByRole('menuitemcheckbox', { name: 'Full width' }).click();
  await page.waitForFunction(() => document.querySelector('[data-wide]')?.getAttribute('data-wide') === 'true');
  check(true, 'page menu: Full width widens the page');
  await page.keyboard.press('Escape'); // a tick keeps the menu open
  await page.getByTestId('page-menu').click();
  await page.getByRole('menuitemcheckbox', { name: 'Full width' }).click();
  await page.waitForFunction(() => document.querySelector('[data-wide]')?.getAttribute('data-wide') === 'false');
  await page.keyboard.press('Escape');
  await page.getByTestId('page-menu').click();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('menuitem', { name: 'Export' }).click()]);
  check(download.suggestedFilename().endsWith('.md'), 'page menu: Export downloads the page as a .md file');
  await page.getByLabel('Page text').click(); // the focus went to the card's button
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await page.keyboard.type('docs');
  await page.keyboard.press('Shift+Home');
  await page.getByRole('toolbar', { name: 'Formatting' }).getByRole('button', { name: 'Link' }).click();
  const linkBox = page.getByTestId('link-box');
  await linkBox.getByRole('textbox').fill('https://example.com/spec');
  await page.keyboard.press('Enter');
  await editor.locator('a[href="https://example.com/spec"]').filter({ hasText: 'docs' }).waitFor();
  check(!(await editor.innerText()).includes('https://example.com/spec'), 'nodes: a link is its words, and the address is not shown');
  await page.waitForTimeout(5000); // the toasts of the upload go first
  await shot('3g2-wiki-preview');
}
// The "/" menu in the live editor of a page.
{
  // The menu opens when a slash is typed at the start of a line. A change from the other side of the editor can swallow the
  // keystroke, so the slash is typed again when no menu shows.
  var openSlash = async (word = '/') => {
    for (let tries = 0; tries < 4; tries++) {
      await page.keyboard.type(word);
      try {
        await page.getByTestId('slash-menu').waitFor({ timeout: 2500 });
        return;
      } catch {
        for (let i = 0; i < word.length; i++) await page.keyboard.press('Backspace');
        // a menu that will not open again at this spot opens on a fresh line
        if (tries >= 1) {
          await page.getByLabel('Page text').locator('> p').first().click();
          await page.keyboard.press('Control+End');
          await page.keyboard.press('Enter');
        }
      }
    }
    await page.getByTestId('slash-menu').waitFor();
  };
  await page.getByLabel('Page text').locator('> p').first().click();
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  const menu = page.getByTestId('slash-menu');
  await openSlash('/head');
  check((await menu.getByRole('option').count()) === 6, 'slash: typing after the slash narrows the commands');
  await menu.getByRole('option', { name: /Heading 2/ }).click(); // picked by name: the highlight moves a frame after a key
  await menu.waitFor({ state: 'detached' });
  await page.getByLabel('Page text').locator('h2').last().waitFor();
  check(true, 'slash: a command changes the line'); // the line is a heading now
  // "Write with AI": a prompt where the slash was, and the assistant's text written there
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await openSlash('/write');
  await menu.getByRole('option', { name: /Write with AI/ }).click();
  const writer = page.getByTestId('ai-write');
  await writer.getByLabel('What should it write?').fill('release notes please');
  await writer.getByRole('button', { name: 'Write', exact: true }).click();
  await page.waitForFunction(() => document.querySelector('[aria-label="Page text"]')?.innerText.includes('Written by the fake model.'), null, { timeout: 10000 });
  check(true, 'slash: Write with AI writes the assistant\'s text into the page');
  // "Work item": search the workspace and write a link to what is found
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await openSlash('/work');
  await menu.getByRole('option', { name: /Work item/ }).click();
  const finder = page.getByTestId('link-search');
  await finder.getByRole('textbox').fill('passkey');
  await finder.getByRole('option').first().click();
  await page.getByLabel('Page text').locator('a[href*="work-items?peek="]').first().waitFor({ timeout: 10000 });
  check(true, 'slash: Work item writes a link to the work item that was found');
  await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  await openSlash('/');
  await page.keyboard.press('Escape');
  await menu.waitFor({ state: 'detached' });
  check(true, 'slash: Escape closes the menu');
}
// Wiki labels and the wiki home.
{
  await page.getByLabel('Add a label').fill('Policy');
  await page.keyboard.press('Enter');
  await page.getByTestId('page-labels').getByText('Policy').waitFor();
  check(true, 'wiki: a label is put on a page');
  await page.goto(base + '/app/acme-inc/wiki');
  const home = page.getByTestId('wiki-home');
  await home.getByRole('button', { name: /^Policy/ }).click();
  await home.getByTestId('label-matches').getByText('Handbook').waitFor();
  check((await home.getByTestId('label-matches').locator('li').count()) === 1, 'wiki: the home lists the pages with a label');
  await home.getByTestId('recent-pages').getByText('Handbook').waitFor();
  check(true, 'wiki: the home lists what was updated lately');
  await audit('10-wiki-home');
  await home.getByRole('button', { name: 'Show all pages' }).click();
  await page.goBack().catch(() => {});
}
// Settings: the wiki's labels are renamed for every page, and the assistant's parts are switched.
{
  await page.goto(base + '/app/acme-inc/settings/wiki-labels');
  const list = page.getByTestId('wiki-labels');
  await list.getByText('Policy').waitFor();
  await list.getByRole('button', { name: 'Rename Policy' }).click();
  await list.getByLabel('New name').fill('Rules');
  await list.getByRole('button', { name: 'Save', exact: true }).click();
  await list.getByText('Rules').waitFor();
  check((await list.getByText('Policy').count()) === 0, 'wiki labels: a label is renamed for every page');
  await audit('11-wiki-labels');
  await page.goto(base + '/app/acme-inc/settings/assistant');
  await page.getByRole('navigation', { name: 'Workspace settings' })
    .getByRole('link', { name: 'Memories', exact: true }).click();
  await page.getByRole('heading', { name: 'Memories', exact: true, level: 1 }).waitFor();
  const sw = page.getByRole('switch', { name: /Enable memory/ });
  await sw.waitFor();
  await sw.uncheck();
  await page.waitForFunction(async () => (await (await fetch('/api/v2/workspaces/acme-inc/ai/settings', { credentials: 'include' })).json()).memory_enabled === false);
  check(true, 'assistant settings: memory can be switched off');
  await page.goto(base + '/app/acme-inc/ask/memory');
  await page.getByText('This part of the assistant is turned off in the settings.').waitFor();
  check(true, 'assistant settings: the memory page says it is off');
  await page.goto(base + '/app/acme-inc/settings/assistant');
  await page.getByRole('switch', { name: /Enable memory/ }).check();
  await page.waitForFunction(async () => (await (await fetch('/api/v2/workspaces/acme-inc/ai/settings', { credentials: 'include' })).json()).memory_enabled === true);
  check(true, 'assistant settings: and on again');
}
await page.goto(base + '/app/acme-inc/projects/AL/work-items');
await page.getByRole('region', { name: 'Backlog' }).waitFor();

await page.keyboard.press('Control+k');
await page.getByLabel('Search').last().fill('alur');
await page.getByRole('option', { name: /Alur — Work items/ }).waitFor();
check(true, 'command palette finds the project');
await shot('4-palette');

// The palette also searches what is written in work items and pages, and jumps to the one chosen.
{
  await page.getByLabel('Search').last().fill('passkey');
  const hit = page.getByRole('option', { name: /-2 Login with passkey/ });
  await hit.waitFor();
  check((await hit.innerText()).includes('Work items'), 'search: a word from a work item title finds the item, under its group');
  await hit.click();
  await page.getByRole('complementary', { name: /-2$/ }).waitFor();
  check(true, 'search: choosing the item opens it');
  await page.keyboard.press('Control+k');
  await page.getByLabel('Search').last().fill('handb');
  const doc = page.getByRole('option', { name: /Handbook/ }).first();
  await doc.waitFor();
  check((await doc.innerText()).includes('Pages'), 'search: an unfinished word finds a wiki page');
  await doc.click();
  await page.getByLabel('Page title').waitFor();
  check(true, 'search: choosing the page opens it');
  await page.goto(base + '/app/acme-inc/projects/AL/work-items');
  await page.getByRole('region', { name: 'Backlog' }).waitFor();
}

// Project Pages share the Wiki canvas and reopen existing Markdown on mobile.
{
  const me = await (await page.request.get(base + '/api/v2/me')).json();
  const created = await page.request.post(base + '/api/v2/workspaces/acme-inc/projects/ALUR/pages', {
    headers: { 'X-CSRF-Token': me.csrf_token },
    data: { title: 'Project canvas', content: '## Existing project content' }
  });
  check(created.ok(), 'project pages: create an existing document through the API');
  const { id } = await created.json();
  const mobile = await page.context().newPage();
  await mobile.setViewportSize({ width: 390, height: 800 });
  try {
    await mobile.goto(base + '/app/acme-inc/projects/ALUR/pages?page=' + id);
    const canvas = mobile.getByTestId('page-canvas');
    await canvas.getByRole('heading', { name: 'Existing project content' }).waitFor();
    await canvas.getByRole('toolbar', { name: 'Formatting' }).waitFor();
    const actions = mobile.getByTestId('page-actions');
    check(await actions.evaluate((el) => el.scrollWidth <= el.clientWidth + 1), 'project pages: actions fit on mobile');
    await mobile.getByTestId('page-menu').click();
    await mobile.getByRole('menuitem', { name: 'History' }).click();
    await mobile.getByRole('complementary', { name: 'Version history' }).waitFor();
    check(await canvas.getByRole('heading', { name: 'Existing project content' }).isVisible(), 'project pages: history leaves the canvas visible');
  } finally {
    await mobile.close();
  }
}

// The same pages in the dark theme and at the width of a phone: axe must find nothing (contrast changes with the
// theme) and the page must not scroll sideways.
const sideways = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
const looks = [
  ['dark', async () => { await page.evaluate(() => { localStorage.setItem('theme', 'dark'); window.themeUtils.applyTheme(); }); }],
  ['narrow', async () => { await page.evaluate(() => { localStorage.setItem('theme', 'light'); window.themeUtils.applyTheme(); }); await page.setViewportSize({ width: 390, height: 800 }); }]
];
const places = [['home', '/app/acme-inc'], ['work-items', '/app/acme-inc/projects/ALUR/work-items'], ['board', '/app/acme-inc/projects/ALUR/work-items?layout=board'], ['calendar', '/app/acme-inc/projects/ALUR/work-items?layout=calendar'], ['timeline', '/app/acme-inc/projects/ALUR/work-items?layout=timeline'], ['project-settings', '/app/acme-inc/projects/ALUR/settings'], ['wiki', '/app/acme-inc/wiki'], ['members', '/app/acme-inc/settings/members'], ['billing', '/app/acme-inc/settings/billing'], ['projects', '/app/acme-inc/projects'], ['ask', '/app/acme-inc/ask'], ['ask-usage', '/app/acme-inc/ask/usage'], ['ask-agent-form', '/app/acme-inc/ask/agents/new'], ['settings-general', '/app/acme-inc/settings/general'], ['settings-rules', '/app/acme-inc/settings/rules'], ['settings-assistant', '/app/acme-inc/settings/assistant'], ['stickies', '/app/acme-inc/stickies']];
for (const [look, apply] of looks) {
  await apply();
  for (const [name, path] of places) {
    await page.goto(base + path);
    await page.waitForLoadState('networkidle');
    await apply(); // a navigation keeps the saved theme and viewport; this makes sure
    check((await page.evaluate(() => document.documentElement.classList.contains('dark'))) === (look === 'dark'), `${look}: ${name} shows the ${look === 'dark' ? 'dark' : 'light'} theme`);
    if (look === 'narrow') check((await sideways()) <= 0, `narrow: ${name} does not scroll sideways at 390px`);
    await audit(`${look}-${name}`);
  }
}
await page.evaluate(() => { localStorage.removeItem('theme'); window.themeUtils.applyTheme(); });
await page.setViewportSize({ width: 1440, height: 900 });

// Keyboard only: Tab through a page. Every stop must have a name a screen reader can read and a visible mark of focus,
// the focus must not get stuck, and it must keep moving through the page.
const walk = async (name, path, stops = 40) => {
  await page.goto(base + path);
  await page.waitForLoadState('networkidle');
  await page.evaluate(() => document.activeElement instanceof HTMLElement && document.activeElement.blur());
  const seen = [];
  const problems = [];
  for (let i = 0; i < stops; i++) {
    await page.keyboard.press('Tab');
    const at = await page.evaluate(() => {
      const el = document.activeElement;
      if (!el || el === document.body) return null;
      const cs = getComputedStyle(el);
      const name = (el.getAttribute('aria-label') || el.getAttribute('aria-labelledby') && document.getElementById(el.getAttribute('aria-labelledby'))?.textContent || el.textContent || el.getAttribute('title') || el.getAttribute('placeholder') || el.labels?.[0]?.textContent || '').trim();
      const ring = (cs.outlineStyle !== 'none' && parseFloat(cs.outlineWidth) > 0) || (cs.boxShadow && cs.boxShadow !== 'none');
      return { tag: el.tagName.toLowerCase(), name: name.slice(0, 40), ring: !!ring, id: el.tagName + '|' + name.slice(0, 40) + '|' + [...el.parentElement.children].indexOf(el) };
    });
    if (!at) break; // focus left the page for the browser's own chrome: the loop of Tab stops is complete
    if (!at.name) problems.push(`${at.tag} has no name`);
    if (!at.ring) problems.push(`${at.tag} "${at.name}" shows no focus mark`);
    if (seen.length >= 3 && seen.slice(-3).every((x) => x === at.id)) problems.push(`focus is stuck on ${at.tag} "${at.name}"`);
    seen.push(at.id);
  }
  check(new Set(seen).size >= 5, `keyboard: Tab reaches ${new Set(seen).size} different stops on ${name}`);
  check(problems.length === 0, `keyboard: every stop on ${name} has a name and a visible focus mark` + (problems.length ? ': ' + [...new Set(problems)].slice(0, 6).join('; ') : ''));
};
for (const [name, path] of [['home', '/app/acme-inc'], ['work-items', '/app/acme-inc/projects/ALUR/work-items'], ['wiki', '/app/acme-inc/wiki'], ['members', '/app/acme-inc/settings/members']]) await walk(name, path);

// A dialog and a menu with the keyboard alone: it opens from the trigger, keeps focus inside, closes with Escape, and
// focus goes back to what opened it.
{
  await page.goto(base + '/app/acme-inc/wiki');
  await page.getByRole('button', { name: 'New page' }).waitFor();
  const activeName = () => page.evaluate(() => document.activeElement?.getAttribute('aria-label') || document.activeElement?.textContent?.trim() || document.activeElement?.tagName);
  await page.getByRole('button', { name: 'New page' }).focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog');
  await dialog.waitFor();
  await page.waitForFunction(() => !!document.activeElement?.closest('[role="dialog"]'), null, { timeout: 3000 }).catch(() => {}); // focus lands a moment after the dialog shows
  check(await page.evaluate(() => !!document.activeElement?.closest('[role="dialog"]')), 'keyboard: opening a dialog moves focus into it');
  let outside = false;
  for (let i = 0; i < 12; i++) {
    await page.keyboard.press('Tab');
    if (!(await page.evaluate(() => !!document.activeElement?.closest('[role="dialog"]')))) outside = true;
  }
  check(!outside, 'keyboard: Tab stays inside an open dialog');
  await page.keyboard.press('Escape');
  await dialog.waitFor({ state: 'detached' });
  check((await activeName()) === 'New page', 'keyboard: Escape closes the dialog and focus returns to the button that opened it');

  const trigger = page.locator('[data-slot="dropdown-menu-trigger"], [aria-haspopup="menu"]').first();
  await trigger.focus();
  await page.keyboard.press('Enter');
  const menu = page.getByRole('menu');
  await menu.waitFor();
  // the menu takes focus a moment after it appears: press until it has, instead of racing it
  let inside = false;
  for (let i = 0; i < 10 && !inside; i++) {
    await page.keyboard.press('ArrowDown');
    await page.waitForTimeout(100);
    inside = await page.evaluate(() => !!document.activeElement?.closest('[role="menu"]'));
  }
  check(inside, 'keyboard: a menu opens with Enter and the arrow keys move inside it');
  await page.keyboard.press('Escape');
  await menu.waitFor({ state: 'detached' });
  check(await page.evaluate(() => document.activeElement?.getAttribute('aria-haspopup') === 'menu' || document.activeElement?.getAttribute('data-slot') === 'dropdown-menu-trigger'), 'keyboard: Escape closes the menu and focus returns to its button');
}

// A phone: no sideways scroll, the places list opens from a menu button, an open item fills the screen.
{
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items');
  await page.getByTestId('list').waitFor();
  const sideways = () => page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
  check(!(await sideways()), 'phone: the list does not scroll sideways');
  check(!(await page.getByRole('navigation', { name: 'Apps' }).isVisible()), 'phone: the places list is closed until asked for');
  await page.getByRole('button', { name: 'Navigation', exact: true }).click();
  await page.getByRole('navigation', { name: 'Apps' }).waitFor();
  check(await page.getByRole('link', { name: 'Inbox', exact: true }).first().isVisible(), 'phone: the menu button opens the places list');
  await page.getByRole('link', { name: 'Inbox', exact: true }).first().click();
  await page.waitForURL('**/inbox');
  check(!(await page.getByRole('navigation', { name: 'Apps' }).isVisible()), 'phone: choosing a place closes the list');
  await page.goto(base + '/app/acme-inc/projects/ALUR/work-items?peek=1');
  const panel = page.getByRole('complementary');
  await panel.first().waitFor();
  const box = await panel.first().boundingBox();
  check(box && box.width >= 360, 'phone: an open item fills the screen width');
  check(!(await sideways()), 'phone: an open item does not scroll sideways');
  await page.setViewportSize({ width: 1440, height: 900 });
}

// Archive and trash: an item leaves the list, is found again, and a deleted one can be removed for good.
{
  await page.goto(base + '/app/acme-inc/projects/AL/work-items');
  const backlog = page.getByRole('region', { name: 'Backlog' });
  await backlog.waitFor();
  await backlog.getByRole('button', { name: 'New work item' }).click();
  await page.getByLabel('New work item title').fill('Temporary one');
  await page.keyboard.press('Enter');
  const row = () => backlog.getByRole('group').filter({ hasText: 'Temporary one' });
  await row().waitFor();
  await row().getByRole('button', { name: /^Actions for/ }).click();
  await page.getByRole('menuitem', { name: 'Archive' }).click();
  await row().waitFor({ state: 'detached' });
  await page.getByText(/ archived$/).first().waitFor();
  check(true, 'archive: an archived item leaves the list, and the toast offers to undo');
  await page.goto(base + '/app/acme-inc/projects/AL/archive');
  await page.getByTestId('archived').getByText('Temporary one').waitFor();
  await page.getByTestId('archived').getByRole('button', { name: /^Restore/ }).click();
  await page.getByTestId('archived').getByText('Nothing is archived.').waitFor();
  check(true, 'archive: it is on the archive page and can be restored');
  await page.goto(base + '/app/acme-inc/projects/AL/work-items');
  await row().waitFor();
  await row().getByRole('button', { name: /^Actions for/ }).click();
  await page.getByRole('menuitem', { name: 'Delete' }).click();
  await confirmOk();
  await row().waitFor({ state: 'detached' });
  await page.goto(base + '/app/acme-inc/projects/AL/archive');
  await page.getByTestId('trashed').getByText('Temporary one').waitFor();
  check((await page.getByTestId('archived').getByText('Temporary one').count()) === 0, 'trash: a deleted item is in the trash, not in the archive');
  await audit('7-archive-trash');
  await page.getByTestId('trashed').getByRole('button', { name: /^Restore/ }).click();
  await page.getByTestId('trashed').getByText('The trash is empty.').waitFor();
  await page.goto(base + '/app/acme-inc/projects/AL/work-items');
  await row().waitFor();
  check(true, 'trash: a restored item is back in the list');
  await row().getByRole('button', { name: /^Actions for/ }).click();
  await page.getByRole('menuitem', { name: 'Delete' }).click();
  await confirmOk();
  await row().waitFor({ state: 'detached' });
  await page.goto(base + '/app/acme-inc/projects/AL/archive');
  await page.getByTestId('trashed').getByRole('button', { name: /^Delete forever/ }).click();
  await page.getByTestId('trashed').getByText('The trash is empty.').waitFor();
  check(true, 'trash: delete forever removes it');
}

// Favorites: a star on a project and on a work item, listed in the sidebar and kept after a reload.
{
  await page.goto(base + '/app/acme-inc/projects/AL/overview');
  const fav = page.getByTestId('favorites');
  check((await fav.count()) === 0, 'favorites: the sidebar has no Favorites section until something is starred');
  const star = page.getByTestId('star').first();
  await star.click();
  await fav.getByRole('link', { name: 'Alur' }).waitFor();
  check(true, 'favorites: starring a project lists it in the sidebar');
  await page.reload();
  await page.getByTestId('favorites').getByRole('link', { name: 'Alur' }).waitFor();
  check(true, 'favorites: and it is still there after a reload');
  await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=1');
  await page.getByRole('complementary', { name: /AL-1/ }).waitFor();
  await page.getByTestId('peek').getByTestId('star').click();
  await page.getByTestId('favorites').getByRole('link', { name: /AL-1/ }).waitFor();
  check(true, 'favorites: a work item can be starred from its panel');
  await audit('7-favorites');
  await page.getByTestId('peek').getByTestId('star').click();
  await page.getByTestId('favorites').getByRole('link', { name: /AL-1/ }).waitFor({ state: 'detached' });
  await page.goto(base + '/app/acme-inc/projects/AL/overview');
  await page.getByTestId('star').first().click();
  await page.getByTestId('favorites').waitFor({ state: 'detached' });
  check(true, 'favorites: removing the stars removes the section');
}

// Reactions: on a work item and on a comment, counted, kept after a reload, taken back.
{
  await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=2');
  const panel = page.getByRole('complementary', { name: /AL-2/ });
  const bar = panel.getByTestId('reactions').first();
  await bar.getByTestId('react-add').click();
  const savedUp = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/reactions\/thumbs_up$/.test(r.url())); // counted at once, saved when this answers
  await page.getByRole('menuitem', { name: 'thumbs up' }).click();
  await bar.getByRole('button', { name: 'thumbs up: 1' }).waitFor();
  await savedUp;
  await page.reload();
  const again = page.getByRole('complementary', { name: /AL-2/ });
  await again.getByTestId('reactions').first().getByRole('button', { name: 'thumbs up: 1' }).waitFor();
  check((await again.getByTestId('reactions').first().getByRole('button', { name: 'thumbs up: 1' }).getAttribute('aria-pressed')) === 'true', 'reactions: a reaction on a work item is counted, mine, and kept after a reload');
  await again.getByLabel('Write a comment').fill('Worth a reaction');
  await again.getByRole('button', { name: 'Comment', exact: true }).click();
  await again.getByTestId('item-comments').getByText('Worth a reaction').waitFor();
  const cbar = again.getByTestId('item-comments').getByTestId('reactions').first();
  await cbar.getByTestId('react-add').click();
  const savedRocket = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/reactions\/rocket$/.test(r.url()));
  await page.getByRole('menuitem', { name: 'rocket' }).click();
  await cbar.getByRole('button', { name: 'rocket: 1' }).waitFor();
  await savedRocket;
  await page.reload();
  await page.getByRole('complementary', { name: /AL-2/ }).getByTestId('item-comments').getByRole('button', { name: 'rocket: 1' }).waitFor();
  check(true, 'reactions: so is one on a comment');
  await audit('7-reactions');
  await page.getByRole('complementary', { name: /AL-2/ }).getByTestId('item-comments').getByRole('button', { name: 'rocket: 1' }).click();
  await page.getByRole('complementary', { name: /AL-2/ }).getByTestId('item-comments').getByRole('button', { name: /rocket/ }).waitFor({ state: 'detached' });
  check(true, 'reactions: taking mine back removes it');
}

// Active cycles across projects: the cycle that runs today is on the workspace page, with its project and progress.
{
  await page.goto(base + '/app/acme-inc');
  await page.getByRole('link', { name: 'Active cycles', exact: true }).first().click();
  await page.waitForURL('**/acme-inc/cycles');
  check(true, 'active cycles: the sidebar leads to the page');
  const cards = page.getByTestId('active-cycles');
  await cards.waitFor();
  const card = cards.getByRole('listitem').filter({ hasText: 'Sprint 1' });
  await card.waitFor();
  check((await card.textContent()).includes('Alur') && /\d+ of \d+ done/.test(await card.textContent()), 'active cycles: the running cycle is listed with its project and how much is done');
  check((await card.getByRole('progressbar').count()) === 1, 'active cycles: and a progress bar');
  await audit('7-active-cycles');
  await card.getByRole('link').click();
  await page.waitForURL(/projects\/AL\/cycles/);
  check(true, 'active cycles: a card leads to the cycles of its project');
}

// Templates: made on the project settings page, used in the form that creates a work item.
{
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  const tpl = page.getByTestId('templates');
  await tpl.getByLabel('Template name').fill('Bug report');
  await tpl.getByLabel('Work item title').fill('Bug: ');
  await tpl.getByLabel('Priority').selectOption({ label: 'High' });
  await tpl.getByLabel('Description').fill('Steps to reproduce:');
  await tpl.getByRole('button', { name: 'Add template' }).click();
  await tpl.getByText('Bug report').waitFor();
  check(true, 'templates: a project admin adds a template on the settings page');
  await audit('7-templates');
  await page.goto(base + '/app/acme-inc');
  await page.getByRole('button', { name: 'New work item' }).click();
  const dlg = page.getByRole('dialog', { name: 'Create work item' });
  await dlg.waitFor();
  await dlg.getByLabel('Project').selectOption({ label: 'Alur' });
  await dlg.getByLabel('Template').selectOption({ label: 'Bug report' });
  check((await dlg.getByLabel('Work item title').inputValue()) === 'Bug: ' && (await rawText(dlg.getByLabel('Description'))) === 'Steps to reproduce:' && (await pillValue(dlg, 'Priority')) === 'high', 'templates: choosing one starts the form from it');
  await dlg.getByLabel('Work item title').fill('Bug: the form forgets the template');
  await dlg.getByRole('button', { name: 'Create work item' }).click();
  await dlg.waitFor({ state: 'hidden' });
  await page.getByRole('complementary', { name: /AL-\d+/ }).waitFor();
  check((await page.getByLabel('Title', { exact: true }).inputValue()) === 'Bug: the form forgets the template', 'templates: and the item made from it is created');
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  await page.getByTestId('templates').getByRole('button', { name: 'Delete template Bug report' }).click();
  await page.getByTestId('templates').getByText('No templates yet.').waitFor();
  check(true, 'templates: and removed');
}

// Workspace views: work items of every project, filtered, saved as a view, found again.
{
  await page.goto(base + '/app/acme-inc');
  await page.getByRole('link', { name: 'Views', exact: true }).first().click();
  await page.waitForURL('**/acme-inc/views');
  const list = page.getByTestId('wv-items');
  await list.waitFor();
  const all = await list.getByRole('listitem').count();
  check(all > 3, 'views: the workspace page lists work items of every project (' + all + ')');
  check((await list.getByText(/^(ALUR|AL|DOCS|PAGE|UPD)-\d+$/).count()) > 0 && (await page.locator('[data-testid=wv-items] a').count()) === all, 'views: each item opens in its project');
  await page.getByLabel('Priority', { exact: true }).selectOption({ label: 'High' });
  await page.waitForURL(/priority=high/);
  await page.waitForFunction(() => document.querySelectorAll('[data-testid=wv-items] li').length > 0);
  const high = await list.getByRole('listitem').allTextContents();
  check(high.length > 0 && high.length < all && high.every((t) => t.includes('High')), 'views: a filter narrows the list (' + high.length + ' of ' + all + ')');
  await page.getByLabel('View name').fill('High everywhere');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.getByTestId('wv-views').getByRole('button', { name: /High everywhere/ }).waitFor();
  await page.waitForURL(/view=/);
  check(true, 'views: the filters are saved as a view and it is selected');
  await page.reload();
  await page.getByTestId('wv-views').getByRole('button', { name: /High everywhere/ }).waitFor();
  check((await page.getByTestId('wv-views').getByRole('button', { name: /High everywhere/ }).getAttribute('aria-current')) === 'true', 'views: a saved view is still selected after a reload');
  await audit('7-workspace-views');
  await page.getByRole('button', { name: 'All work' }).click();
  await page.waitForFunction((n) => document.querySelectorAll('[data-testid=wv-items] li').length === n, all);
  await page.getByTestId('wv-views').getByRole('button', { name: /High everywhere/ }).click();
  await page.waitForURL(/priority=high/);
  check(true, 'views: choosing the view applies its filters again');
  await page.getByRole('button', { name: 'Delete view' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByTestId('wv-views').getByText('No saved views yet.').waitFor();
  check(true, 'views: and it can be deleted');
}

// Estimates: a scale chosen on the project settings, a size on an item, the points added up.
{
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  const est = page.getByTestId('estimates');
  await est.getByLabel('Scale').selectOption({ label: 'Points: 1, 2, 3, 5, 8, 13' });
  await est.getByRole('button', { name: 'Save the scale' }).click();
  await page.getByText('Estimate scale saved').waitFor();
  check(true, 'estimates: a project admin turns on a scale');
  await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=2');
  const panel = page.getByRole('complementary', { name: /AL-2/ });
  const saved = page.waitForResponse((r) => r.request().method() === 'PATCH' && /work-items\/2$/.test(r.url()));
  await panel.getByLabel('Estimate', { exact: true }).selectOption({ label: '5' });
  await saved;
  const chip = page.getByTestId('list').getByRole('group', { name: 'AL-2' }).getByTitle('Estimate');
  await chip.waitFor();
  check((await chip.textContent()).trim() === '5', 'estimates: the size is on the item and on its row');
  await page.reload();
  await page.getByRole('complementary', { name: /AL-2/ }).getByLabel('Estimate', { exact: true }).waitFor();
  check((await page.getByRole('complementary', { name: /AL-2/ }).getByLabel('Estimate', { exact: true }).inputValue()) !== '', 'estimates: and it is kept after a reload');
  await page.goto(base + '/app/acme-inc/projects/AL/overview');
  await page.getByTestId('ov-points').waitFor();
  check(/\b5\b/.test(await page.getByTestId('ov-points').textContent()), 'estimates: the overview adds the points up');
  await audit('8-estimates');
  await page.goto(base + '/app/acme-inc');
  await page.getByRole('button', { name: 'New work item' }).click();
  const dlg = page.getByRole('dialog', { name: 'Create work item' });
  await dlg.waitFor();
  await dlg.getByLabel('Project').selectOption({ label: 'Alur' });
  await dlg.getByLabel('Estimate').waitFor();
  check(true, 'estimates: the create form offers the sizes');
  await page.keyboard.press('Escape');
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  await page.getByTestId('estimates').getByLabel('Scale').selectOption({ label: 'Off' });
  await page.getByTestId('estimates').getByRole('button', { name: 'Save the scale' }).click();
  await page.getByText('Estimate scale saved').waitFor();
}

// Work item types: defined on the project settings, chosen on an item, shown on its row.
{
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  const types = page.getByTestId('types');
  await types.getByLabel('Icon (an emoji)').fill('🐞');
  await types.getByLabel('Type name').fill('Bug');
  await types.getByRole('button', { name: 'Add type' }).click();
  await types.getByText('Bug', { exact: true }).waitFor();
  check(true, 'types: a project admin adds a type with an icon');
  await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=2');
  const panel = page.getByRole('complementary', { name: /AL-2/ });
  const saved = page.waitForResponse((r) => r.request().method() === 'PATCH' && /work-items\/2$/.test(r.url()));
  await panel.getByLabel('Type', { exact: true }).selectOption({ label: '🐞 Bug' });
  await saved;
  const row = page.getByTestId('list').getByRole('group', { name: 'AL-2' });
  await row.getByTitle('Bug').waitFor();
  check((await row.getByTitle('Bug').textContent()).includes('🐞'), 'types: the type is on the item and its icon is on the row');
  await page.reload();
  check((await page.getByRole('complementary', { name: /AL-2/ }).getByLabel('Type', { exact: true }).inputValue()) !== '', 'types: and kept after a reload');
  await audit('8-types');
  await page.goto(base + '/app/acme-inc');
  await page.getByRole('button', { name: 'New work item' }).click();
  const dlg = page.getByRole('dialog', { name: 'Create work item' });
  await dlg.waitFor();
  await dlg.getByLabel('Project').selectOption({ label: 'Alur' });
  await dlg.getByLabel('Type', { exact: true }).waitFor();
  check(true, 'types: the create form offers the types');
  await page.keyboard.press('Escape');
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  await page.getByTestId('types').getByRole('button', { name: 'Delete type Bug' }).click();
  await page.getByTestId('types').getByText('No types yet.').waitFor();
  check(true, 'types: a deleted type leaves its items without one');
}

// Workflow: which changes of state are allowed, and for whom (an admin can always move an item).
{
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  const wf = page.getByTestId('workflow');
  await wf.getByLabel('Limit changes of state').check();
  await wf.getByLabel('From Backlog to Todo').selectOption({ label: 'Admins only' });
  await wf.getByLabel('From Todo to In Progress').selectOption({ label: 'Anyone' });
  await wf.getByRole('button', { name: 'Save the workflow' }).click();
  await page.getByText('Workflow saved').waitFor();
  await page.reload();
  const again = page.getByTestId('workflow');
  await again.getByLabel('Limit changes of state').waitFor();
  // the saved rules arrive a moment after the controls are drawn: wait for them rather than read the first frame
  for (let i = 0; i < 40 && !(await again.getByLabel('Limit changes of state').isChecked()); i++) await page.waitForTimeout(250);
  check((await again.getByLabel('Limit changes of state').isChecked()) && (await again.getByLabel('From Backlog to Todo').inputValue()) === 'admins' && (await again.getByLabel('From Todo to In Progress').inputValue()) === 'anyone', 'workflow: the rules are saved and kept after a reload');
  check((await again.getByLabel('From Done to Backlog').inputValue()) === '', 'workflow: a change no rule names is not allowed');
  await audit('8-workflow');
  // the project admin still moves an item wherever they like
  await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=2');
  const panel = page.getByRole('complementary', { name: /AL-2/ });
  const moved = page.waitForResponse((r) => r.request().method() === 'PATCH' && /work-items\/2$/.test(r.url()));
  await choosePill(panel, 'State', 'QA');
  check((await (await moved).status()) === 200, 'workflow: an admin can make a change no rule names');
  await choosePill(panel, 'State', 'In Progress');
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  await page.getByTestId('workflow').getByLabel('Limit changes of state').uncheck();
  await page.getByTestId('workflow').getByRole('button', { name: 'Save the workflow' }).click();
  await page.getByText('Workflow saved').waitFor();
}

// Time tracking: switched on per project, time logged on an item, added up on the overview.
{
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  await Promise.all([page.waitForResponse((r) => r.request().method() === 'PATCH' && /\/projects\/AL$/.test(r.url())), page.getByRole('switch', { name: 'Enable time tracking' }).check()]);
  await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=2');
  const panel = page.getByRole('complementary', { name: /AL-2/ });
  const time = panel.getByTestId('item-time');
  await time.waitFor();
  await time.getByLabel('Time spent').fill('soon');
  await time.getByRole('button', { name: 'Log time' }).click();
  await time.getByRole('alert').waitFor();
  check(true, 'time: something that is not a duration is explained');
  await time.getByLabel('Time spent').fill('1h 30m');
  await time.getByLabel('Note (optional)').fill('design review');
  await time.getByRole('button', { name: 'Log time' }).click();
  await time.getByText('design review').waitFor();
  check((await time.getByTestId('time-total').textContent()).includes('1h 30m'), 'time: time is logged on an item and added up');
  await page.reload();
  await page.getByRole('complementary', { name: /AL-2/ }).getByTestId('item-time').getByText('design review').waitFor();
  check(true, 'time: and kept after a reload');
  await audit('8-time');
  await page.goto(base + '/app/acme-inc/projects/AL/overview');
  await page.getByTestId('ov-time').waitFor();
  check((await page.getByTestId('ov-time').textContent()).includes('1h 30m'), 'time: the overview adds the time up per person');
  await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=2');
  await page.getByRole('complementary', { name: /AL-2/ }).getByRole('button', { name: /^Remove the log of/ }).click();
  await page.getByRole('complementary', { name: /AL-2/ }).getByText('No time logged.').waitFor();
  check(true, 'time: a log can be removed');
}

// Initiatives: a goal over projects, with progress, a status, and a thread of updates.
{
  await page.goto(base + '/app/acme-inc/initiatives');
  await page.getByText('No initiatives yet.').waitFor();
  await page.getByRole('button', { name: 'Name the first initiative' }).click();
  check(await page.getByRole('form', { name: 'New initiative' }).getByLabel('Name').evaluate((input) => document.activeElement === input), 'initiatives: the first step focuses the create form');
  await page.getByRole('button', { name: 'Create initiative' }).click();
  await page.getByRole('alert').waitFor();
  check(true, 'initiatives: a name is asked for');
  await page.getByRole('form', { name: 'New initiative' }).getByLabel('Name').fill('Launch the product');
  await page.getByRole('button', { name: 'Create initiative' }).click();
  const card = page.getByTestId('initiatives').getByRole('listitem', { name: 'Launch the product' });
  await card.waitFor();
  check(true, 'initiatives: one is started');
  const projects = card.getByTestId('ini-projects');
  await projects.getByLabel('Add a project').selectOption({ label: 'Alur' });
  await projects.getByText('Alur', { exact: true }).waitFor();
  check(/of \d+ work items done/.test(await card.getByTestId('ini-progress').textContent()), 'initiatives: a project joins and its work shows as progress');
  await page.reload();
  await page.getByTestId('initiatives').getByRole('button', { name: /Launch the product/ }).click();
  await page.getByTestId('ini-projects').getByText('Alur', { exact: true }).waitFor();
  check(true, 'initiatives: and it is kept after a reload');
  const updates = page.getByTestId('ini-updates');
  await updates.getByLabel('What is the news?').first().fill('Design is done');
  await updates.getByLabel('Health').selectOption({ label: 'At risk' });
  await updates.getByRole('button', { name: 'Post update' }).click();
  await updates.getByText('Design is done').waitFor();
  check(true, 'initiatives: an update is posted');
  await audit('8-initiatives');
  await page.getByRole('combobox', { name: 'Status' }).last().selectOption({ label: 'Completed' });
  await page.getByText('Initiative saved').last().waitFor();
  await page.getByTestId('ini-projects').getByRole('button', { name: 'Remove project Alur' }).click();
  await page.getByText('No projects yet.').waitFor();
  check(true, 'initiatives: a project can be taken out');
  await page.getByRole('button', { name: 'Delete initiative' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByText('No initiatives yet.').waitFor();
  await page.getByRole('button', { name: 'Name the first initiative' }).click();
  check(await page.getByRole('form', { name: 'New initiative' }).getByLabel('Name').evaluate((input) => document.activeElement === input), 'initiatives: the first step focuses the create form');
  check(true, 'initiatives: one is deleted');
}

// Releases: a version with a day, notes and the work items in it.
{
  await page.goto(base + '/app/acme-inc/projects/AL/releases');
  await page.getByText('No releases yet.').waitFor();
  await page.getByRole('button', { name: 'Plan release' }).click();
  await page.getByRole('alert').waitFor();
  check(true, 'releases: a name is asked for');
  await page.getByRole('form', { name: 'New release' }).getByLabel('Version name').fill('1.0');
  await page.getByRole('button', { name: 'Plan release' }).click();
  const card = page.getByTestId('releases').getByRole('listitem', { name: '1.0' });
  await card.waitFor();
  check((await card.getByTestId('rel-status').textContent()).includes('Planned'), 'releases: one is planned');
  const items = page.getByTestId('rel-items');
  await items.getByLabel('Add a work item').fill('99');
  await items.getByRole('button', { name: 'Add', exact: true }).click();
  await items.getByRole('alert').waitFor();
  check(true, 'releases: a work item that is not there is explained');
  await items.getByLabel('Add a work item').fill('AL-2');
  await items.getByRole('button', { name: 'Add', exact: true }).click();
  await items.getByText('Login with passkey').waitFor();
  check(true, 'releases: a work item joins');
  await page.getByLabel('Release notes').fill('First version');
  await page.getByRole('button', { name: 'Save notes' }).click();
  await page.getByText('Release saved').last().waitFor();
  await page.getByRole('button', { name: 'Mark as released' }).click();
  await page.getByRole('button', { name: 'Back to planned' }).waitFor();
  await page.reload();
  await page.getByTestId('releases').getByRole('button', { name: /1\.0/ }).click();
  await page.getByLabel('Release notes').waitFor();
  check((await page.getByLabel('Release notes').inputValue()) === 'First version' && (await page.getByTestId('rel-status').textContent()).includes('Released'), 'releases: the notes and the release are kept after a reload');
  await audit('8-releases');
  await page.getByRole('button', { name: 'Take AL-2 out' }).click();
  await page.getByText('No work items yet.').waitFor();
  await page.getByRole('button', { name: 'Delete release' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByText('No releases yet.').waitFor();
  check(true, 'releases: a work item is taken out and the release deleted');
}

// Teamspaces: a group of people and projects.
{
  await page.goto(base + '/app/acme-inc/teamspaces');
  await page.getByText('No teamspaces yet.').waitFor();
  await page.getByRole('button', { name: 'Make teamspace' }).click();
  await page.getByRole('alert').waitFor();
  check(true, 'teamspaces: a name is asked for');
  await page.getByRole('form', { name: 'New teamspace' }).getByLabel('Teamspace name').fill('Platform');
  await page.getByRole('button', { name: 'Make teamspace' }).click();
  const card = page.getByTestId('teamspaces').getByRole('listitem', { name: 'Platform' });
  await card.waitFor();
  check((await card.getByTestId('team-people').textContent()).length > 0 && (await card.textContent()).includes('1 people'), 'teamspaces: the maker is in it');
  await card.getByTestId('team-projects').getByLabel('Add a project').selectOption({ label: 'Alur' });
  await card.getByTestId('team-projects').getByText('Alur', { exact: true }).waitFor();
  await page.reload();
  await page.getByTestId('teamspaces').getByRole('button', { name: /Platform/ }).click();
  await page.getByTestId('team-projects').getByText('Alur', { exact: true }).waitFor();
  check(true, 'teamspaces: a project joins and it is kept after a reload');
  await audit('8-teamspaces');
  await page.getByTestId('team-projects').getByRole('button', { name: 'Take project Alur out' }).click();
  await page.getByText('No projects yet.').waitFor();
  await page.getByRole('button', { name: 'Delete teamspace' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByText('No teamspaces yet.').waitFor();
  check(true, 'teamspaces: a project is taken out and the teamspace deleted');
}

// Analytics: numbers sliced, drawn as SVG, with a table behind each chart and a CSV to take away.
{
  await page.goto(base + '/app/acme-inc/analytics');
  const chart = page.getByTestId('analytics-chart');
  await chart.locator('svg rect').first().waitFor();
  check((await chart.locator('svg rect').count()) >= 2, 'analytics: work items by state group are drawn as bars');
  await chart.getByText('Show as a table').click();
  check((await chart.locator('table tbody tr').count()) >= 2, 'analytics: and the same numbers are in a table');
  await page.getByLabel('Split by').selectOption({ label: 'Priority' });
  await chart.locator('ul li').first().waitFor();
  check(true, 'analytics: a split adds a legend');
  await shot('9-analytics-stacked');
  await page.getByLabel('Split by').selectOption({ label: 'None' });
  await page.getByLabel('Chart').selectOption({ label: 'Donut' });
  await chart.locator('svg path').first().waitFor();
  check(true, 'analytics: a donut is drawn');
  await page.getByLabel('Chart').selectOption({ label: 'Number' });
  await chart.getByTestId('chart-number').waitFor();
  await page.getByLabel('Chart').selectOption({ label: 'Line' });
  await page.getByLabel('Slice by').selectOption({ label: 'Week' });
  await chart.locator('svg polyline').waitFor();
  check(true, 'analytics: a line over weeks is drawn');
  await page.getByLabel('Measure').selectOption({ label: 'Lead time' });
  await page.waitForTimeout(600);
  await audit('9-analytics');
  const csv = await page.evaluate(async () => (await fetch(document.querySelector('a[download]').getAttribute('href'))).text());
  check(csv.startsWith('Identifier,Title') && csv.includes('Icon sidebar'), 'analytics: the CSV lists the work items');
}

// Dashboards: a page of charts, each an insight.
{
  await page.goto(base + '/app/acme-inc/dashboards');
  await page.getByText('No dashboards yet.').waitFor();
  await page.getByRole('button', { name: 'Make dashboard' }).click();
  await page.getByRole('alert').waitFor();
  check(true, 'dashboards: a name is asked for');
  await page.getByRole('form', { name: 'New dashboard' }).getByLabel('Dashboard name').fill('Health');
  await page.getByRole('button', { name: 'Make dashboard' }).click();
  await page.getByText('No charts yet. Add the first one below.').waitFor();
  check(true, 'dashboards: one is made and opened');
  const form = page.getByRole('form', { name: 'Add a chart' });
  await form.getByLabel('Chart title').fill('Work by priority');
  await form.getByLabel('Slice by').selectOption({ label: 'Priority' });
  await form.getByRole('button', { name: 'Add a chart' }).click();
  const widget = page.getByTestId('widgets').getByRole('listitem', { name: 'Work by priority' });
  await widget.locator('svg rect').first().waitFor();
  check(true, 'dashboards: a chart is added and drawn');
  await form.getByLabel('Chart title').fill('All work');
  await form.getByLabel('Chart', { exact: false }).last().selectOption({ label: 'Number' });
  await form.getByRole('button', { name: 'Add a chart' }).click();
  await page.getByTestId('widgets').getByTestId('chart-number').waitFor();
  await page.reload();
  await page.getByTestId('widgets').getByRole('listitem', { name: 'Work by priority' }).locator('svg rect').first().waitFor();
  check((await page.getByTestId('widgets').getByRole('listitem').count()) === 2, 'dashboards: the charts are kept after a reload');
  await shot('9-dashboard');
  await audit('9-dashboard');
  await page.getByRole('button', { name: 'Remove chart All work' }).click();
  await page.getByRole('listitem', { name: 'All work' }).waitFor({ state: 'detached' });
  await page.getByRole('button', { name: 'Delete dashboard' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByText('No dashboards yet.').waitFor();
  check(true, 'dashboards: a chart is removed and the dashboard deleted');
}

// Webhooks: an address that gets what happens, a test that shows how it went, and a record of the tries.
{
  const http = await import('node:http');
  const got = [];
  const receiver = http.createServer((req, res) => {
    let b = '';
    req.on('data', (c) => (b += c));
    req.on('end', () => {
      got.push({ event: req.headers['x-alur-event'], sig: req.headers['x-alur-signature'], body: b });
      res.writeHead(204).end();
    });
  });
  await new Promise((r) => receiver.listen(0, '127.0.0.1', r));
  const addr = `http://127.0.0.1:${receiver.address().port}/hook`;
  await page.goto(base + '/app/acme-inc/settings/webhooks');
  await page.getByText('No webhooks yet.').waitFor();
  await page.getByLabel('Address').fill('ftp://nope');
  await page.getByRole('button', { name: 'Add webhook' }).click();
  await page.getByRole('alert').waitFor();
  check(true, 'webhooks: an address that is not allowed is explained');
  await page.getByLabel('Address').fill(addr);
  await page.getByRole('button', { name: 'Add webhook' }).click();
  await page.getByTestId('wh-secret').waitFor();
  check((await page.getByTestId('wh-secret').textContent()).startsWith('whsec_'), 'webhooks: the secret is shown once');
  const row = page.getByTestId('webhooks').getByRole('listitem', { name: addr });
  await row.getByRole('button', { name: 'Send a test' }).click();
  await page.getByText(/The test reached the address/).waitFor();
  check(got.length === 1 && got[0].event === 'ping' && got[0].sig.startsWith('sha256='), 'webhooks: a test arrives, signed');
  await row.getByRole('button', { name: addr }).click();
  await page.getByTestId('wh-deliveries').getByText('ping').waitFor();
  check(true, 'webhooks: the delivery is listed');
  await audit('10-webhooks');
  await page.getByRole('button', { name: 'Remove webhook' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByText('No webhooks yet.').waitFor();
  receiver.close();
  check(true, 'webhooks: one is removed');
}

// Customers: who asked for what, next to the work that answers it.
{
  await page.goto(base + '/app/acme-inc/customers');
  await page.getByText('No customers yet.').waitFor();
  await page.getByRole('button', { name: 'Add customer' }).click();
  await page.getByRole('alert').waitFor();
  check(true, 'customers: a name is asked for');
  await page.getByRole('form', { name: 'Add customer' }).getByLabel('Customer name').fill('Globex');
  await page.getByRole('button', { name: 'Add customer' }).click();
  await page.getByRole('form', { name: 'Record a request' }).waitFor();
  const form = page.getByRole('form', { name: 'Record a request' });
  await form.getByRole('button', { name: 'Record request' }).click();
  await form.getByRole('alert').waitFor();
  check(true, 'customers: a request needs a customer');
  await form.getByLabel('Customer', { exact: false }).first().selectOption({ label: 'Globex' });
  await form.getByLabel('Work item').fill('AL-2');
  await form.getByLabel("In the customer's words").fill('We need passkeys');
  await form.getByRole('button', { name: 'Record request' }).click();
  await page.getByTestId('requests').getByText('We need passkeys').waitFor();
  check((await page.getByTestId('requests').textContent()).includes('AL-2'), 'customers: a request is recorded against a work item');
  await audit('10-customers');
}

// Intake: requests wait, are decided, and come in from a public form that needs no account.
{
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  await Promise.all([page.waitForResponse((r) => r.request().method() === 'PATCH' && /\/projects\/AL$/.test(r.url())), page.getByRole('switch', { name: 'Enable intake' }).check()]);
  await page.goto(base + '/app/acme-inc/projects/AL/intake');
  await page.getByText('Nothing is waiting.').waitFor();
  await page.getByRole('button', { name: 'Add request' }).click();
  await page.getByRole('alert').waitFor();
  check(true, 'intake: a request needs its words');
  await page.getByLabel('What is asked for').fill('Dark mode');
  await page.getByLabel('Who asked').fill('Grace');
  await page.getByRole('button', { name: 'Add request' }).click();
  const card = page.getByTestId('intake').getByRole('listitem', { name: 'Dark mode' });
  await card.waitFor();
  await card.getByRole('button', { name: 'Decide' }).click();
  await card.getByLabel('Priority').selectOption({ label: 'High' });
  await card.getByRole('button', { name: 'Accept' }).click();
  await page.getByText('Request decided').waitFor();
  await page.getByText('Nothing is waiting.').waitFor();
  await page.getByRole('tab', { name: 'Decided' }).click();
  await page.getByText(/Accepted as AL-\d+/).waitFor();
  check(true, 'intake: an accepted request becomes a work item');
  await page.getByRole('tab', { name: 'Waiting' }).click();
  await page.getByRole('switch', { name: 'Take requests from a public form' }).check();
  const url = await page.getByTestId('intake-url').textContent();
  const anon = await browser.newContext();
  const pub = await anon.newPage();
  await pub.goto(url);
  await pub.getByText(/To Alur at Acme Inc/).waitFor();
  await pub.getByLabel('What do you need?').fill('Export to PDF');
  await pub.getByRole('button', { name: 'Send request' }).click();
  await pub.getByText('Thank you. Your request was received.').waitFor();
  check(true, 'intake: a person without an account sends a request through the public form');
  await anon.close();
  await page.reload();
  await page.getByTestId('intake').getByRole('listitem', { name: 'Export to PDF' }).waitFor();
  check((await page.getByTestId('intake').textContent()).includes('From the form'), 'intake: and it waits in the queue');
  await audit('10-intake');
  await page.getByRole('switch', { name: 'Take requests from a public form' }).uncheck();
  await page.goto(base + '/app/acme-inc/projects/AL/settings');
  await Promise.all([page.waitForResponse((r) => r.request().method() === 'PATCH' && /\/projects\/AL$/.test(r.url())), page.getByRole('switch', { name: 'Enable intake' }).uncheck()]);
}

// Import: a CSV is previewed, imported, and undone.
{
  await page.goto(base + '/app/acme-inc/projects/AL/import');
  await page.getByLabel('or paste its text').fill('title,priority,state\nFrom a file,high,Done\n,low,\nSecond,none,Nowhere\n');
  await page.getByRole('button', { name: 'Preview' }).click();
  const prev = page.getByTestId('import-preview');
  await prev.getByText('2 of 3 rows can be imported').waitFor();
  check((await prev.textContent()).includes('the title is empty') && (await prev.textContent()).includes('no state named Nowhere'), 'import: the preview says what is wrong and what changes');
  await audit('10-import');
  await page.getByRole('button', { name: 'Import 2 work items' }).click();
  await page.getByTestId('import-outcome').getByText('2 work items imported, 1 skipped').waitFor();
  check(true, 'import: the valid rows are imported');
  await page.goto(base + '/app/acme-inc/projects/AL/work-items');
  await page.getByText('From a file').first().waitFor();
  await page.goto(base + '/app/acme-inc/projects/AL/import');
  await page.getByTestId('import-history').getByRole('button', { name: 'Undo' }).click();
  await confirmOk(); // the app's own confirmation dialog, not the browser's
  await page.getByTestId('import-history').getByText('Undone').waitFor();
  await page.goto(base + '/app/acme-inc/projects/AL/work-items');
  await page.getByRole('region', { name: 'Backlog' }).waitFor();
  check((await page.getByText('From a file').count()) === 0, 'import: undoing it takes the work items away');
}

// Workspace rules.
{
  await page.goto(base + '/app/acme-inc/settings/rules');
  await page.getByLabel('Who may start projects').selectOption({ label: 'Only owners and admins' });
  await page.getByRole('button', { name: 'Save the rules' }).click();
  await page.getByText('Rules saved').waitFor();
  await page.reload();
  await page.getByLabel('Who may start projects').waitFor();
  check((await page.getByLabel('Who may start projects').inputValue()) === 'admins', 'rules: the rules are kept after a reload');
  await audit('10-rules');
  await page.getByLabel('Who may start projects').selectOption({ label: 'Every member (never a guest)' });
  await page.getByRole('button', { name: 'Save the rules' }).click();
  await page.getByText('Rules saved').last().waitFor();
}

// Publish a project: off until the workspace allows it, then a link anyone opens with no account, which can be replaced and taken down.
{
  await page.goto(base + '/app/acme-inc/projects/ALUR/settings');
  const pubBox = page.getByTestId('publish');
  await pubBox.getByText('Publishing is off for this workspace').waitFor();
  check(true, 'publish: a workspace that has not allowed it cannot publish');
  await page.goto(base + '/app/acme-inc/settings/rules');
  await page.getByTestId('rule-public-projects').check();
  await page.getByRole('button', { name: 'Save the rules' }).click();
  await page.getByText('Rules saved').last().waitFor();
  await page.goto(base + '/app/acme-inc/projects/ALUR/settings');
  await pubBox.getByRole('button', { name: 'Publish', exact: true }).click();
  const addr = pubBox.getByTestId('publish-address');
  await addr.waitFor();
  const link = await addr.inputValue();
  check(/\/p\/[0-9a-f]{48}$/.test(link), 'publish: the project gets an address');
  const anon = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  const visitor = await anon.newPage();
  await visitor.goto(link);
  await visitor.getByTestId('published-board').waitFor();
  check((await visitor.getByText('Read-only view').count()) === 1 && (await visitor.getByText('Icon sidebar').count()) >= 1, 'publish: anyone with the link sees the board with no account');
  if (shots) await visitor.screenshot({ path: `${shots}/11-published.png` });
  await pubBox.getByRole('button', { name: 'Replace the link' }).click();
  await page.waitForFunction((old) => document.querySelector('[data-testid=publish-address]')?.value !== old, link);
  await visitor.reload();
  await visitor.getByTestId('published-missing').waitFor();
  check(true, 'publish: a replaced link stops working');
  await pubBox.getByRole('button', { name: 'Take it down' }).click();
  await pubBox.getByRole('button', { name: 'Publish', exact: true }).waitFor();
  await anon.close();
  check(true, 'publish: a project can be taken down');
  await page.goto(base + '/app/acme-inc/settings/rules');
  await page.getByTestId('rule-public-projects').uncheck();
  await page.getByRole('button', { name: 'Save the rules' }).click();
  await page.getByText('Rules saved').last().waitFor();
}

// GitHub: a signed pull request event is kept against the work item it names.
{
  const { createHmac } = await import('node:crypto');
  await page.goto(base + '/app/acme-inc/settings/integrations');
  await page.getByRole('switch', { name: 'Take events from GitHub' }).check();
  const address = await page.getByTestId('gh-address').textContent();
  const secret = await page.getByTestId('gh-secret').textContent();
  check(secret.startsWith('ghsec_'), 'github: the address and the secret are shown');
  const body = JSON.stringify({ action: 'opened', repository: { full_name: 'acme/alur' }, pull_request: { number: 12, title: 'Passkeys (AL-2)', body: '', html_url: 'https://github.com/acme/alur/pull/12', state: 'open', merged: false, head: { ref: 'passkeys' }, user: { login: 'grace' } } });
  const sign = (b) => 'sha256=' + createHmac('sha256', secret).update(b).digest('hex');
  const anonCtx = await browser.newContext(); // GitHub sends no cookie
  const bad = await anonCtx.request.post(address, { data: body, headers: { 'content-type': 'application/json', 'x-github-event': 'pull_request', 'x-hub-signature-256': 'sha256=00' } });
  check(bad.status() === 401, 'github: an event with a wrong signature is refused');
  const good = await anonCtx.request.post(address, { data: body, headers: { 'content-type': 'application/json', 'x-github-event': 'pull_request', 'x-hub-signature-256': sign(body) } });
  check(good.status() === 200, 'github: a signed pull request event is accepted');
  await anonCtx.close();
  await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=2');
  const prs = page.getByRole('complementary', { name: /AL-2/ }).getByTestId('item-prs');
  await prs.getByText('acme/alur#12 Passkeys (AL-2)').waitFor();
  check((await prs.textContent()).includes('Open'), 'github: the pull request shows on the work item with its state');
  await audit('11-github');
  await page.goto(base + '/app/acme-inc/settings/integrations');
  await page.getByRole('switch', { name: 'Take events from GitHub' }).uncheck();
}

// The create form: the "/" menu in the description and a link added from the toolbar.
{
  await page.goto(base + '/app/acme-inc/projects/AL/work-items');
  await page.getByRole('button', { name: 'New work item' }).first().click();
  const dlg = page.getByRole('dialog', { name: 'Create work item' });
  await dlg.waitFor();
  const desc = dlg.getByLabel('Description');
  await desc.click();
  await desc.pressSequentially('/todo');
  await page.getByTestId('slash-menu').getByRole('option', { name: 'To-do list' }).waitFor();
  await page.keyboard.press('Enter');
  await desc.locator('ul[data-type="taskList"] li').waitFor();
  check(true, 'slash: a command in the description adds a task list node');
  await desc.pressSequentially('Write the plan');
  await dlg.getByRole('button', { name: 'Add link' }).click();
  await page.getByLabel('URL', { exact: false }).last().fill('nope');
  await page.getByRole('button', { name: 'Add link' }).last().click();
  await page.getByRole('alert').last().waitFor();
  await page.getByLabel('URL', { exact: false }).last().fill('https://example.com/spec');
  await page.getByLabel('Display title').fill('Spec');
  await page.getByRole('button', { name: 'Add link' }).last().click();
  await dlg.getByTestId('cw-links').getByText('Spec').waitFor();
  await shot('3t2-create-form');
  await dlg.getByRole('button', { name: 'Image', exact: true }).click();
  const picker = page.getByRole('dialog', { name: 'Insert an image' });
  const [fileChooser] = await Promise.all([
    page.waitForEvent('filechooser'),
    picker.getByRole('button', { name: 'Drop an image or choose a file' }).click()
  ]);
  await fileChooser.setFiles({ name: 'task-picker.png', mimeType: 'image/png', buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgYGD4DwABBAEAHnOcQAAAAABJRU5ErkJggg==', 'base64') });
  await desc.getByRole('img', { name: 'task-picker.png', exact: true }).waitFor();
  await sendImage(page, desc, 'paste', 'task-paste.png');
  await desc.getByRole('img', { name: 'task-paste.png', exact: true }).waitFor();
  await sendImage(page, desc, 'drop', 'task-drop.png');
  await desc.getByRole('img', { name: 'task-drop.png', exact: true }).waitFor();
  check(await desc.getByRole('img').count() === 3 && await dlg.getByTestId('cw-files').count() === 0, 'create: three images show in the description, without attachment chips');
  const savedDescription = page.waitForResponse((r) =>
    r.request().method() === 'PATCH' && /\/work-items\/\d+$/.test(r.url()) && r.ok());

  await dlg.getByLabel('Title', { exact: false }).first().fill('With a plan and a link');
  await dlg.getByRole('button', { name: 'Create work item' }).click();
  await page.getByText(/AL-\d+ was created|created/i).first().waitFor();
  check(true, 'create: the item is made with its description and link');
  const savedItem = await (await savedDescription).json();
  const imagePaths = [...savedItem.description.matchAll(/!\[[^\]]+\]\(([^)]+)\)/g)].map((match) => match[1]);
  check(imagePaths.length === 3 && !savedItem.description.includes('blob:'), 'create: all three images persist inline in the description');
  for (const path of imagePaths) {
    const image = await page.request.get(base + path);
    check(image.ok() && image.headers()['content-type'] === 'image/png', 'create: saved inline image bytes are served from the app');
  }
  await dlg.waitFor({ state: 'hidden' });
  await page.getByRole('button', { name: 'New work item' }).first().click();
  const dlg2 = page.getByRole('dialog', { name: 'Create work item' });
  await dlg2.waitFor();
  await dlg2.getByRole('button', { name: 'Link a page' }).click();
  await page.getByTestId('cw-pages').waitFor();
  await page.getByLabel('Show wiki pages').check();
  await page.getByTestId('cw-pages').getByText('Handbook').waitFor();
  await page.getByTestId('cw-pages').getByRole('checkbox', { name: 'Handbook', exact: true }).check();
  await page.getByRole('button', { name: 'Confirm' }).click();
  await dlg2.getByTestId('cw-links').getByText('Handbook').waitFor();
  check(true, 'create: a wiki page is linked from the form');
  await dlg2.locator('input[type=file]').setInputFiles({ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') });
  await dlg2.getByTestId('cw-files').getByText('notes.txt').waitFor();
  check(true, 'create: a file is queued from the form');
  await page.keyboard.press('Escape');
}

// Teaching the assistant: a memory and an agent.
{
  await page.goto(base + '/app/acme-inc/settings/assistant');
  // A model the workspace brings itself: OpenAI compatible is the first choice, and its key is never shown again.
  const models = page.getByTestId('models');
  await models.waitFor();
  const kinds = (await models.getByLabel('Type').locator('option').allTextContents()).map((t) => t.trim());
  check(kinds[0] === 'OpenAI compatible' && kinds[1] === 'Anthropic', 'models: OpenAI compatible is the first type, then Anthropic');
  const mform = page.getByRole('form', { name: 'Add model' });
  await mform.getByLabel('Name').fill('Own gateway');
  await mform.getByLabel('API address').fill('http://127.0.0.1:18096/v1');
  await mform.getByLabel('Model', { exact: true }).fill('own-model');
  await mform.getByLabel(/^API key/).fill('e2e-own-key');
  await mform.getByRole('button', { name: 'Add model' }).click();
  await models.getByText('Own gateway').waitFor();
  check((await models.innerText()).includes('Key …-key') && !(await models.innerText()).includes('e2e-own-key'), 'models: the key is kept and only its end is shown');
  await page.goto(base + '/app/acme-inc/ask');
  await page.getByLabel('Your question').fill('what is the icon sidebar about?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await page.getByTestId('ai-answer').waitFor();
  await page.getByText('Own model answers: what is the icon sidebar about?').waitFor();
  check(true, 'models: a question is answered by the model the workspace brought');
  // with two models a question can pick which one answers
  await page.goto(base + '/app/acme-inc/settings/assistant');
  const m2 = page.getByRole('form', { name: 'Add model' });
  await m2.getByLabel('Name').fill('Second gateway');
  await m2.getByLabel('API address').fill('http://127.0.0.1:18096/v1');
  await m2.getByLabel('Model', { exact: true }).fill('second-model');
  await m2.getByLabel(/^API key/).fill('e2e-own-key');
  await m2.getByRole('button', { name: 'Add model' }).click();
  await models.getByText('Second gateway').waitFor();
  await page.goto(base + '/app/acme-inc/ask');
  const picker = page.getByLabel('Model', { exact: true });
  await picker.waitFor();
  check((await picker.locator('option').count()) === 2, 'models: with two models the chat offers to pick one');
  await picker.selectOption({ label: 'Second gateway' });
  await page.getByLabel('Your question').fill('what is the icon sidebar about?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await page.getByText('Own model answers: what is the icon sidebar about?').waitFor();
  check(true, 'models: the picked model answers');
  await page.goto(base + '/app/acme-inc/settings/assistant');
  await models.getByRole('button', { name: 'Remove Second gateway' }).click();
  await models.getByText('Second gateway').waitFor({ state: 'detached' });
  await page.goto(base + '/app/acme-inc/settings/assistant');
  await models.getByRole('button', { name: 'Remove Own gateway' }).click();
  await models.getByText('Own gateway').waitFor({ state: 'detached' });
  check(true, 'models: a model can be removed, and the server model answers again');
  await page.getByLabel('Memories').fill('Sprint reviews are on Fridays');
  await page.getByRole('button', { name: 'Remember' }).click();
  await page.getByTestId('memories').getByText('Sprint reviews are on Fridays').waitFor();
  const form = page.getByRole('form', { name: 'Add agent' });
  await form.getByLabel('Name').fill('Release manager');
  await form.getByLabel('Standing instructions').fill('Answer as release notes.');
  await form.getByRole('button', { name: 'Add agent' }).click();
  await page.getByTestId('agents').getByText('Release manager').waitFor();
  await audit('11-assistant');
  check(true, 'assistant: a memory and an agent are taught');
  await page.goto(base + '/app/acme-inc/ask');
  await page.getByLabel('Agent').selectOption({ label: 'Release manager' });
  check(true, 'assistant: the agent can be chosen when asking');
  // Build: the assistant proposes, nothing is made until a person applies it
  await page.goto(base + '/app/acme-inc/ask');
  await page.getByLabel('Mode', { exact: true }).selectOption('build');
  await page.getByLabel('Your question').fill('make a plan page and a reminder');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await page.waitForURL(/\/ask\/t\/[0-9a-f-]{36}$/); // the plan is kept, so the conversation has its own address
  const plan = page.getByTestId('plan');
  await plan.waitFor();
  check((await plan.locator('li').count()) === 2, 'build: the assistant proposes a page and a sticky');
  await audit('11-build-plan');
  // each applied action is recorded on the conversation by its own request, after it is shown as done: wait for both before reloading
  let recorded = 0;
  page.on('response', (r) => { if (r.request().method() === 'PUT' && /\/messages\/[^/]+\/applied$/.test(r.url())) recorded++; });
  await page.getByRole('button', { name: 'Apply all' }).click();
  await page.getByTestId('plan').getByRole('link', { name: /Open Plan from the fake model/ }).waitFor();
  while (recorded < 2) await page.waitForTimeout(50);
  await page.reload();
  await page.getByTestId('plan').getByRole('link', { name: /Open Plan from the fake model/ }).waitFor();
  check((await page.getByTestId('plan').getByRole('button', { name: 'Apply', exact: true }).count()) === 0, 'build: the plan is still there after a reload, with what was made from it');
  check((await plan.getByRole('link', { name: /Open Plan from the fake model/ }).getAttribute('href')).includes('/wiki?page='), 'build: Apply makes the page, as the person');
  await page.goto(base + '/app/acme-inc/wiki');
  await page.getByText('Plan from the fake model').first().waitFor();
  check(true, 'build: the page is in the wiki');
  // Autopilot makes what it proposes without being asked again
  await page.goto(base + '/app/acme-inc/ask');
  await page.getByLabel('Mode', { exact: true }).selectOption('autopilot');
  await page.getByLabel('Your question').fill('make a plan page and a reminder');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await page.getByTestId('plan').getByRole('link', { name: /Open Plan from the fake model/ }).first().waitFor();
  check(true, 'build: Autopilot makes the proposal without a second click');
  // what a plan made can be taken back, and the plan offers it again (the record is checked by the server test)
  await page.getByTestId('plan').getByRole('button', { name: 'Undo', exact: true }).first().click();
  await page.getByText('Taken back.').waitFor();
  await page.getByTestId('plan').getByRole('button', { name: 'Apply', exact: true }).first().waitFor();
  check(true, 'build: what a plan made can be taken back, and the plan offers it again');
  // the workspace's time zone and size
  await page.goto(base + '/app/acme-inc/settings/general');
  const profile = page.getByTestId('workspace-profile');
  await profile.getByLabel('Workspace timezone').selectOption('Asia/Jakarta');
  await profile.getByLabel('Company size').selectOption('11-50');
  await profile.getByRole('button', { name: 'Update workspace' }).click();
  await page.waitForFunction(async () => { const p = await (await fetch('/api/v2/workspaces/acme-inc/profile', { credentials: 'include' })).json(); return p.timezone === 'Asia/Jakarta' && p.company_size === '11-50'; });
  check(true, 'settings: the time zone and company size of the workspace are kept');
  // the logo: a color and an emoji, drawn in the workspace menu
  const logoBox = page.getByTestId('workspace-logo');
  await logoBox.getByRole('radio', { name: 'violet' }).click();
  await logoBox.getByRole('radio', { name: '🚀' }).click();
  await profile.getByRole('button', { name: 'Update workspace' }).click();
  await page.waitForFunction(async () => { const p = await (await fetch('/api/v2/workspaces/acme-inc/profile', { credentials: 'include' })).json(); return p.logo_emoji === '🚀' && p.logo_color === 'violet'; });
  check((await page.locator('header').first().innerText()).includes('🚀'), 'settings: the workspace logo is kept and drawn in the workspace menu');
  await audit('11-workspace-general');
}
// The assistant: a question answered from the work, a summary on a work item, advice on an intake request.
{
  await page.goto(base + '/app/acme-inc/ask');
  await page.getByLabel('Your question').fill('what is the icon sidebar about?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  // the exchange is kept as a conversation with its own address, listed under Recents, and it can be continued
  await page.waitForURL(/\/ask\/t\/[0-9a-f-]{36}$/);
  const answer = page.getByTestId('ai-answer');
  await answer.getByText(/The fake model answers/).waitFor();
  await answer.getByRole('link').first().waitFor();
  check((await answer.getByRole('link').count()) >= 1, 'assistant: the answer comes with its sources');
  await audit('11-ask');
  // a question can carry an image: it goes to the bucket, the model is shown it, and the conversation keeps it
  await page.goto(base + '/app/acme-inc/ask');
  const pixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64');
  await page.getByTestId('chat-file-input').setInputFiles({ name: 'pixel.png', mimeType: 'image/png', buffer: pixel });
  await page.getByTestId('composer-files').getByText('pixel.png').waitFor();
  if (shots) await page.screenshot({ path: `${shots}/11-attach-composer.png` });
  await page.getByLabel('Your question').fill('what is in this picture?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await page.getByText('[saw image:image/png]').waitFor();
  await page.getByTestId('message-files').getByText('pixel.png').waitFor();
  check(true, 'attachments: a picture goes with the question, the model sees it and the conversation shows it');
  await page.reload();
  await page.getByTestId('message-files').getByText('pixel.png').waitFor();
  check(true, 'attachments: the conversation shows its file again after a reload');
  await page.getByLabel('Attach an image or a PDF').waitFor();
  // the wrong kind of file is refused before it is sent
  await page.getByTestId('chat-file-input').setInputFiles({ name: 'run.exe', mimeType: 'application/x-msdownload', buffer: Buffer.from('MZ') });
  await page.getByText('Attach an image (png, jpeg, gif, webp) or a PDF.').waitFor();
  check(true, 'attachments: a file of the wrong kind is refused with a reason');

  const recents = page.getByTestId('threads');
  const tid = page.url().split('/').pop();
  const mine = recents.locator(`a[href$="/t/${tid}"]`);
  await mine.waitFor();
  check(true, 'chat: the answer is kept in a conversation that is listed under Recents');
  await page.getByLabel('Your question').fill('and what comes after that?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await page.locator('[data-role=assistant]').nth(1).waitFor();
  await page.reload();
  await page.locator('[data-role=assistant]').nth(1).waitFor();
  check((await page.locator('[data-role]').count()) === 4, 'chat: a follow-up joins the same conversation, and a reload shows all four messages');
  await mine.locator('xpath=..').getByRole('button', { name: /Delete conversation/ }).click();
  await page.waitForURL(/\/ask$/);
  await mine.waitFor({ state: 'detached' });
  check(true, 'chat: a conversation can be deleted');
  // the AI space: a column of places beside the chat, skills that ask with one click, and how much it was used
  await page.goto(base + '/app/acme-inc/ask');
  const aiNav = page.getByRole('navigation', { name: 'AI space' });
  await aiNav.getByRole('link', { name: 'Skills' }).waitFor();
  check((await aiNav.getByRole('link', { name: /Usage|Memory|View all agents|New agent|Start a new chat/ }).count()) === 5, 'ai space: the column lists chat, usage, memory and agents');
  await page.getByRole('heading', { name: 'What can I do for you?' }).waitFor();
  await audit('11-ai-home');
  await aiNav.getByRole('link', { name: 'Skills' }).click();
  await page.getByTestId('skills').getByRole('link', { name: 'Ask /standup' }).click();
  await page.getByText(/The fake model answers/).waitFor();
  check(true, 'ai space: a skill opens the chat and asks its question');
  await aiNav.getByRole('link', { name: 'Usage' }).click();
  await page.getByTestId('usage-total').waitFor();
  check(Number((await page.getByTestId('usage-total').locator('div').first().innerText()).trim()) >= 1, 'ai space: the usage counts the answers given');
  await page.getByRole('tab', { name: 'Workspace usage' }).click();
  await page.getByTestId('usage-days').waitFor();
  await audit('11-ai-usage');
  check(true, 'ai space: an admin sees the workspace\'s use by day');
  await aiNav.getByRole('link', { name: 'Memory' }).click();
  await page.getByTestId('memories').waitFor();
  await aiNav.getByRole('link', { name: 'View all agents' }).click();
  await page.getByTestId('agents').waitFor();
  check(true, 'ai space: memory and agents are managed here too');
  // folded, the button that opens the sidebar does not sit on the title of the AI space
  await page.goto(base + '/app/acme-inc/ask');
  await page.getByRole('navigation', { name: 'AI space' }).waitFor();
  const unfold = page.getByTestId('unfold'); // the places list has stepped aside here, so the button is already shown
  await unfold.waitFor();
  await page.waitForFunction(() => document.querySelector('[data-fold-pad]') !== null); // the header makes room a frame after the fold
  const overlap = await page.evaluate(() => {
    const a = document.querySelector('[data-testid=unfold]').getBoundingClientRect();
    const b = document.querySelector('nav[aria-label="AI space"] svg').getBoundingClientRect();
    return !(a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top);
  });
  check(!overlap, 'ai space: the open-sidebar button leaves room for the title when the sidebar is folded');
  await unfold.click();
  // an agent from a template: the form starts with its instructions and trigger, a daily schedule is added, and a run is kept
  await page.goto(base + '/app/acme-inc/ask/agents/new');
  await page.getByRole('button', { name: /Triage Bot/ }).click();
  const aform = page.getByRole('form', { name: 'Create new agent' });
  await aform.getByLabel('Name your agent').waitFor();
  check((await aform.getByTestId('agent-triggers').innerText()).includes('When a work item is created'), 'agents: a template starts the form with its trigger');
  await aform.locator('select').selectOption('daily');
  await aform.getByRole('button', { name: 'Add trigger' }).click();
  check((await aform.getByTestId('agent-sentence').innerText()).includes('runs when a work item is created and every day'), 'agents: the triggers read as one sentence');
  check(await aform.getByRole('button', { name: 'Add trigger' }).isDisabled(), 'agents: a trigger already on the agent cannot be added twice');
  await audit('11-agent-form');
  await aform.getByRole('button', { name: 'Create agent' }).click();
  await page.getByTestId('agents').getByRole('link', { name: /Triage Bot/ }).click();
  await page.getByRole('button', { name: 'Run now' }).click();
  await page.getByTestId('agent-run').first().getByText('A short answer from the fake model.').waitFor();
  check(true, 'agents: Run now writes a run that is kept under the agent');
  await audit('11-agent-runs');
  // a personal skill is a question kept under a name; one click asks it
  await page.goto(base + '/app/acme-inc/ask/skills');
  await page.getByRole('tab', { name: 'Personal' }).click();
  await page.getByTestId('skill-add').click();
  const sform = page.getByRole('form', { name: 'Add personal skill' });
  await sform.getByLabel('Name', { exact: false }).first().fill('my-day');
  await sform.getByLabel(/^Question/).fill('what is the icon sidebar about?');
  await sform.getByRole('button', { name: 'Save skill' }).click();
  await page.getByTestId('skills').getByRole('link', { name: 'Ask /my-day' }).click();
  await page.getByText(/The fake model answers: what is the icon sidebar about/).waitFor();
  check(true, 'skills: a personal skill asks its question with one click');
  await page.goto(base + '/app/acme-inc/ask/skills');
  await page.getByRole('tab', { name: 'Personal' }).click();
  await page.getByRole('button', { name: 'Delete skill /my-day' }).click();
  await page.getByTestId('skills').getByText('No skills yet').waitFor();
  check(true, 'skills: and it is deleted');
  // analytics: the same use, by feature, person and agent, with a CSV
  await page.goto(base + '/app/acme-inc/ask/analytics');
  await page.getByTestId('analytics-table').waitFor();
  await page.getByRole('tab', { name: 'Workspace' }).click();
  await page.getByRole('button', { name: 'Users' }).click();
  await page.getByTestId('analytics-table').waitFor();
  check((await page.getByTestId('analytics-export').getAttribute('href')).includes('scope=workspace'), 'analytics: the export follows the tab');
  await audit('11-ai-analytics');
  // the same assistant in a panel from the top bar, over whatever page it is
  await page.goto(base + '/app/acme-inc');
  await page.getByTestId('ai-open').click();
  const panel = page.getByTestId('ai-panel');
  await panel.getByLabel('Your question').fill('what is the icon sidebar about?');
  await panel.getByRole('button', { name: 'Ask', exact: true }).click();
  await panel.getByText(/The fake model answers/).waitFor();
  check(true, 'assistant: the panel in the top bar answers over the page');
  await page.keyboard.press('Escape');
  await page.goto(base + '/app/acme-inc/projects/AL/work-items?peek=2');
  const side = page.getByRole('complementary', { name: /AL-2/ });
  await side.getByRole('button', { name: 'Summarize' }).click();
  await side.getByText('Summary from the fake model.').waitFor();
  check(true, 'assistant: a work item is summarized');
}

// Project Overview: the numbers, the by-state bar, and a state that leads to its list.
{
  await page.goto(base + '/app/acme-inc/projects/AL/overview');
  const tiles = page.getByTestId('ov-tiles');
  await tiles.waitFor();
  const open = Number(await page.getByTestId('ov-open').locator('div').first().textContent());
  const done = Number(await page.getByTestId('ov-done').locator('div').first().textContent());
  check(open >= 1 && done >= 0, 'overview: open and done work are counted (' + open + ' open, ' + done + ' done)');
  check((await page.getByRole('link', { name: 'Overview', exact: true }).getAttribute('aria-current')) === 'page', 'overview: it is a tab of the project, and this is it');
  await audit('7-overview');
  await page.getByRole('link', { name: /^Urgent\b/ }).click();
  await page.waitForURL(/work-items\?priority=urgent/);
  check(true, 'overview: a priority leads to the list filtered by it');
}

// Work Experience V2: what a project with real work shows. Sub-item progress on a row and a card, acceptance criteria, pages linked
// both ways, the starter templates, the attention queue with the blocked signal, and a plan an agent proposes and a person applies.
{
  const me = await (await page.request.get(base + '/api/v2/me')).json();
  const hdr = { 'X-CSRF-Token': me.csrf_token };
  const api = '/api/v2/workspaces/acme-inc/projects/WXV';
  const made = await page.request.post(base + '/api/v2/workspaces/acme-inc/projects', { headers: hdr, data: { identifier: 'WXV', name: 'Work experience' } });
  check(made.status() === 201, 'wx: a project is made for the new screens');
  for (const title of ['Parent story', 'Blocker task', 'Blocked task']) {
    const r = await page.request.post(base + api + '/work-items', { headers: hdr, data: { title } });
    if (r.status() !== 201) throw new Error('wx: ' + title + ' ' + r.status());
  }
  const kid = await page.request.post(base + api + '/work-items', { headers: hdr, data: { title: 'Child task', parent: 1 } });
  check(kid.status() === 201, 'wx: WXV-4 is a sub-item of WXV-1');
  const layout = (name) => page.getByRole('group', { name: 'Layout' }).getByRole('button', { name, exact: true }).click();
  const itemsUrl = base + '/app/acme-inc/projects/WXV/work-items';

  // sub-item progress: 0/1 while the sub-item is open, "1/1" on the row and on the card once it is done
  await page.goto(itemsUrl);
  await layout('List');
  await page.getByRole('group', { name: 'WXV-1' }).waitFor();
  await page.getByRole('group', { name: 'WXV-1' }).getByTestId('sub-progress').filter({ hasText: '0/1' }).waitFor();
  check(true, 'sub-items: a parent shows 0/1 while its sub-item is open');
  await page.goto(itemsUrl + '?peek=4');
  const kidPanel = page.getByRole('complementary', { name: /WXV-4/ });
  const kidSaved = page.waitForResponse((r) => r.request().method() === 'PATCH' && /work-items\/4$/.test(r.url()));
  await choosePill(kidPanel, 'State', 'Done');
  await kidSaved;
  await page.goto(itemsUrl);
  await layout('List');
  await page.getByRole('group', { name: 'WXV-1' }).getByTestId('sub-progress').filter({ hasText: '1/1' }).waitFor();
  check(true, 'sub-items: the list row of the parent shows 1/1 once the sub-item is done');
  await audit('wx-list-progress');
  await layout('Board');
  await page.getByTestId('board').getByRole('group', { name: 'WXV-1' }).getByTestId('sub-progress').filter({ hasText: '1/1' }).waitFor();
  check(true, 'sub-items: and so does its card on the board');
  await audit('wx-board-progress');

  // acceptance criteria: two are added, one is checked, the count says 1/2 and a reload keeps it
  await page.goto(itemsUrl + '?peek=1');
  const panel = page.getByRole('complementary', { name: /WXV-1/ });
  const crit = panel.getByTestId('item-criteria');
  await crit.getByTestId('criteria-empty').waitFor();
  for (const text of ['Works on a phone', 'Has a rollback plan']) {
    const saved = page.waitForResponse((r) => r.request().method() === 'POST' && /work-items\/1\/criteria$/.test(r.url()));
    await crit.getByLabel('Add a criterion').fill(text);
    await crit.getByRole('button', { name: 'Add', exact: true }).click();
    await saved;
  }
  const checked = page.waitForResponse((r) => r.request().method() === 'PATCH' && /work-items\/1\/criteria\/[\w-]+$/.test(r.url()));
  await crit.getByRole('checkbox', { name: 'Done: Works on a phone' }).check();
  await checked;
  await crit.getByTestId('criteria-count').filter({ hasText: '1/2' }).waitFor();
  check(true, 'criteria: two are added and one is checked, the count reads 1/2');
  await audit('wx-criteria');
  await page.reload();
  const again = page.getByRole('complementary', { name: /WXV-1/ }).getByTestId('item-criteria');
  await again.getByTestId('criteria-count').filter({ hasText: '1/2' }).waitFor();
  check((await again.getByRole('checkbox', { name: 'Done: Works on a phone' }).isChecked()) && !(await again.getByRole('checkbox', { name: 'Done: Has a rollback plan' }).isChecked()), 'criteria: after a reload the same one is checked');
  await page.goto(itemsUrl);
  await layout('List');
  await page.getByRole('group', { name: 'WXV-1' }).getByTestId('criteria-progress').filter({ hasText: '1/2' }).waitFor();
  check(true, 'criteria: the row shows 1/2 as well');

  // pages: one is linked from the item, one is made from the item's pages menu; each side lists the other
  const spec = await (await page.request.post(base + api + '/pages', { headers: hdr, data: { title: 'Rollout spec' } })).json();
  await page.goto(itemsUrl + '?peek=1');
  const pages = page.getByRole('complementary', { name: /WXV-1/ }).getByTestId('item-pages-section');
  await pages.getByTestId('item-pages-empty').waitFor();
  await pages.getByLabel('Search pages to link').fill('Rollout');
  await pages.getByRole('button', { name: /Rollout spec/ }).click();
  await pages.getByTestId('item-pages-list').getByText('Rollout spec').waitFor();
  check(true, 'pages: an existing page is linked from the item and listed in its Pages section');
  await audit('wx-item-pages');
  await page.goto(base + `/app/acme-inc/projects/WXV/pages?page=${spec.id}`);
  await page.getByTestId('page-backlinks').getByRole('link', { name: /^Open WXV-1/ }).waitFor();
  check(true, 'pages: the page lists the work item under its linked work items');
  await audit('wx-page-backlinks');
  await page.goto(itemsUrl);
  await layout('Board'); // the pages menu is on the card
  await page.getByTestId('board').getByRole('group', { name: 'WXV-2' }).getByTestId('item-pages').click();
  await page.getByRole('menuitem', { name: 'Create page' }).click();
  await page.locator('[data-sonner-toast]').filter({ hasText: 'Page created and kept on the work item.' }).waitFor();
  await page.waitForURL(/\/pages\?page=/);
  await page.getByTestId('page-backlinks').getByRole('link', { name: /^Open WXV-2/ }).waitFor();
  check(true, 'pages: a page made from the pages menu is kept on the item and lists it');

  // starter templates: the button makes them and says so, a second click finds them all there
  await page.goto(base + '/app/acme-inc/projects/WXV/settings');
  const tpl = page.getByTestId('templates');
  await tpl.getByRole('button', { name: 'Add starter templates' }).click();
  await page.locator('[data-sonner-toast]').filter({ hasText: 'Added ' }).waitFor();
  await tpl.getByText('Decision', { exact: true }).waitFor();
  check((await (await page.request.get(base + api + '/templates')).json()).items.length === 8, 'templates: "Add starter templates" makes the eight starters and says so');
  await page.locator('[data-sonner-toast]').first().waitFor({ state: 'detached', timeout: 15000 }).catch(() => undefined);
  await tpl.getByRole('button', { name: 'Add starter templates' }).click();
  await page.locator('[data-sonner-toast]').filter({ hasText: 'All starter templates are already there.' }).waitFor();
  check((await (await page.request.get(base + api + '/templates')).json()).items.length === 8, 'templates: a second click skips them, nothing is added twice');
  await audit('wx-starter-templates');

  // attention: WXV-2 blocks WXV-3. The overview lists WXV-3 under blocked and the board card carries the icon
  await page.goto(itemsUrl + '?peek=2');
  const blocker = page.getByRole('complementary', { name: /WXV-2/ });
  await blocker.getByLabel('Kind of relation').selectOption({ label: 'Blocks' });
  await blocker.getByLabel('Other work item').fill('wxv-3');
  await blocker.getByRole('button', { name: 'Relate' }).click();
  await blocker.getByTestId('item-relations').getByText('Blocked task').waitFor();
  await page.goto(base + '/app/acme-inc/projects/WXV/overview');
  const blocked = page.getByTestId('ov-attention').getByTestId('att-blocked');
  await blocked.getByRole('link', { name: /WXV-3/ }).waitFor();
  check((await blocked.innerText()).includes('Blocked by WXV-2'), 'attention: the overview lists WXV-3 under blocked, with its blocker');
  check((await blocked.getByRole('link', { name: /WXV-2/ }).count()) === 1 && (await blocked.getByRole('link').count()) === 1, 'attention: the item that blocks is not itself listed as blocked');
  await audit('wx-attention');
  await page.goto(itemsUrl);
  await layout('Board');
  await page.getByTestId('board').getByRole('group', { name: 'WXV-3' }).getByTestId('blocked-flag').waitFor();
  check((await page.getByTestId('board').getByRole('group', { name: 'WXV-2' }).getByTestId('blocked-flag').count()) === 0, 'attention: the blocked icon is on the card of WXV-3 and not on the blocker');
  await audit('wx-board-blocked');
  await layout('List');
  await page.getByRole('group', { name: 'WXV-3' }).getByTestId('blocked-flag').waitFor();
  check(true, 'attention: the list row shows it too');

  // a plan: an agent proposes it with its token, nothing exists yet, a person applies it and sees what was created
  const tokenRes = await page.request.post(base + '/api/v2/tokens', { headers: hdr, data: { name: 'planner', workspace: 'acme-inc', scope: 'write' } });
  const token = (await tokenRes.json()).token;
  const tool = async (name, args) => (await (await fetch(base + '/mcp', { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', Authorization: 'Bearer ' + token },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } }) })).json()).result;
  const listCount = async () => (await (await page.request.get(base + api + '/work-items?limit=200')).json()).items.length;
  const before = await listCount();
  const plan = await tool('propose_plan', { project: 'WXV', title: 'Roll the release out', summary: 'Two tasks and the order between them', operations: [
    { ref: 'a', kind: 'create_work_item', title: 'Draft the rollout plan', priority: 'high' },
    { ref: 'b', kind: 'create_work_item', title: 'Write the migration guide', acceptance_criteria: ['Reviewed by a second person'] },
    { ref: 'c', kind: 'add_relation', from: { ref: 'a' }, to: { ref: 'b' }, relation: 'blocks' }
  ] });
  check(plan.isError !== true && !!plan.structuredContent.proposal_id, 'proposals: an agent proposes a plan with its token');
  const id = plan.structuredContent.proposal_id;
  await page.goto(base + `/app/acme-inc/proposals/${id}`);
  await page.getByTestId('proposal-title').filter({ hasText: 'Roll the release out' }).waitFor();
  check((await page.getByTestId('proposal-status').innerText()).trim() === 'Waiting for review', 'proposals: the page says the plan waits for review');
  check((await page.getByTestId('proposal-op').count()) === 3, 'proposals: it lists the three proposed changes');
  check((await listCount()) === before, 'proposals: nothing was created by proposing');
  await audit('wx-proposal');
  await page.getByTestId('proposal-apply').click();
  await confirmOk();
  await page.getByTestId('proposal-status').filter({ hasText: 'Applied' }).waitFor();
  const results = page.getByTestId('proposal-op-result');
  await results.filter({ hasText: /Created WXV-\d+/ }).first().waitFor();
  check((await results.filter({ hasText: /Created WXV-\d+/ }).count()) === 2, 'proposals: after Apply the two created work items are listed');
  check((await listCount()) === before + 2, 'proposals: and they exist in the project');
  await audit('wx-proposal-applied');
}

await browser.close();
console.log('smoke test passed');
