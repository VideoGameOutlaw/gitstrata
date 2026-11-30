#!/usr/bin/env node
// Browser checks for the generated interactive HTML. Requires Playwright
// installed outside the repository (see README). This deliberately uses one
// page and resizes it, because software rendering is slow and multiple large SVG
// pages can starve the headless browser.

import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const args = process.argv.slice(2);
const html = path.resolve(args[0] || 'section.html');
const modulePath = process.env.PLAYWRIGHT_MODULE || path.join(process.env.PLAYWRIGHT_DIR || '', 'playwright', 'index.mjs');
if (!fs.existsSync(modulePath)) {
  console.error('browser-check: Playwright module not found at', modulePath);
  process.exit(2);
}
const { chromium } = await import(pathToFileURL(modulePath).href);
const browser = await chromium.launch({ args: ['--use-angle=swiftshader', '--enable-unsafe-swiftshader'] });
const errors = [];
const external = [];
let failed = false;
function check(cond, message) {
  if (!cond) { console.error('FAIL:', message); failed = true; }
  else { console.log('ok:', message); }
}

const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
page.on('console', m => { if (m.type() === 'error') errors.push(m.text()); });
page.on('pageerror', e => errors.push(String(e)));
page.on('request', r => { if (!r.url().startsWith('file:') && !r.url().startsWith('data:')) external.push(r.url()); });
await page.goto(pathToFileURL(html).href, { timeout: 120000 });
await page.waitForTimeout(500);
check(errors.length === 0, 'no console errors on load');
check(external.length === 0, 'no external requests');

const svg = page.locator('.gitstrata-svg');
const box = await svg.boundingBox();
check(!!box, 'SVG is laid out');
if (box) {
  await page.mouse.move(box.x + box.width * 0.55, box.y + box.height * 0.6);
  await page.waitForTimeout(150);
  const visible = await page.locator('#gs-hover').evaluate(el => getComputedStyle(el).display !== 'none');
  const title = await page.locator('#gs-hover-title').textContent();
  check(visible && /lines/.test(title || ''), 'pointer hover shows a reading');
}

const options = await page.locator('#layer-select option').count();
await page.selectOption('#layer-select', String(options > 3 ? 3 : 1));
await page.waitForTimeout(100);
check((await page.evaluate(() => location.hash)).startsWith('#layer='), 'isolate writes the URL hash');
const firstOpacity = await page.locator('.stratum').first().evaluate(el => el.style.opacity);
check(firstOpacity === '0.08', 'isolate dims other strata');

// Warm up requestAnimationFrame, then observe the clip width while replay runs.
await page.evaluate(() => new Promise(resolve => requestAnimationFrame(resolve)));
const full = await page.locator('#gs-growth-rect').evaluate(el => parseFloat(el.getAttribute('width')));
await page.evaluate(() => {
  const el = document.getElementById('gs-growth-rect');
  window.__gsWidths = [];
  new MutationObserver(() => {
    window.__gsWidths.push(parseFloat(el.getAttribute('width')));
  }).observe(el, { attributes: true, attributeFilter: ['width'] });
});
await page.evaluate(() => document.getElementById('replay').click());
async function waitWidth(predicate, timeoutMs) {
  const deadline = Date.now() + timeoutMs;
  let last = 0;
  while (Date.now() < deadline) {
    last = await page.locator('#gs-growth-rect').evaluate(el => parseFloat(el.getAttribute('width')));
    if (predicate(last)) return last;
    await page.waitForTimeout(200);
  }
  return last;
}
const end = await waitWidth(w => Math.abs(w - full) < 0.01, 40000);
const widths = await page.evaluate(() => window.__gsWidths);
check(widths.includes(0), 'replay restarts the deposit');
check(Math.abs(end - full) < 0.01, 'replay restores the full section');

await page.evaluate(() => document.getElementById('reset').click());
check((await page.evaluate(() => location.hash)) === '', 'reset clears the hash');
await svg.focus();
await page.keyboard.press('ArrowRight');
await page.waitForTimeout(100);
check(await page.locator('#gs-hover').evaluate(el => getComputedStyle(el).display !== 'none'), 'keyboard shows the reading');

// Exercise the same hash parser used on load, without reloading the heavy page.
const lastLayer = await page.locator('#layer-select option').last().getAttribute('value');
await page.evaluate(() => { location.hash = '#layer=999999'; });
await page.waitForTimeout(150);
check((await page.locator('#layer-select').inputValue()) === lastLayer, 'hash values clamp to the last layer');
await page.evaluate(() => { location.hash = '#layer=nonsense'; });
await page.waitForTimeout(150);
check((await page.locator('#layer-select').inputValue()) === '', 'invalid hash values are ignored');

// Responsive layout at both narrow widths, using the same rendered sheet.
await page.setViewportSize({ width: 390, height: 844 });
await page.waitForTimeout(500);
const layout390 = await page.evaluate(() => ({
  page: document.documentElement.scrollWidth,
  viewport: window.innerWidth,
  sheet: document.getElementById('sheet').scrollWidth,
  sheetBox: document.getElementById('sheet').getBoundingClientRect().width,
}));
check(layout390.page <= layout390.viewport, 'no page-level horizontal overflow at 390px');
check(layout390.sheet >= layout390.sheetBox, 'the section itself remains pannable on mobile');

await page.setViewportSize({ width: 360, height: 740 });
await page.waitForTimeout(500);
const layout360 = await page.evaluate(() => ({
  page: document.documentElement.scrollWidth,
  viewport: window.innerWidth,
  controlsRight: document.querySelector('.controls').getBoundingClientRect().right,
}));
check(layout360.page <= layout360.viewport, 'no page-level horizontal overflow at 360px');
check(layout360.controlsRight <= layout360.viewport + 0.5, 'controls fit at 360px');

// The app reads the motion preference at replay time.
await page.emulateMedia({ reducedMotion: 'reduce' });
const instant = await page.evaluate(() => {
  const rect = document.getElementById('gs-growth-rect');
  rect.setAttribute('width', '0');
  document.getElementById('replay').click();
  return parseFloat(rect.getAttribute('width'));
});
check(instant > 0, 'reduced motion skips the growth animation');

check(errors.length === 0, 'no console errors after interaction');
check(external.length === 0, 'no external requests after interaction');
await page.close();
await browser.close();
if (failed) process.exit(1);
