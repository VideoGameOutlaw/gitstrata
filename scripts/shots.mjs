#!/usr/bin/env node
// Render the tracked SVGs and the interactive HTML to PNGs for docs/.
// Playwright is installed outside the repository; see README.

import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const args = process.argv.slice(2);
function opt(name, fallback) {
  const i = args.indexOf(name);
  if (i >= 0 && i + 1 < args.length) return args[i + 1];
  return fallback;
}

const docs = path.resolve(opt('--docs', 'docs'));
const hero = path.resolve(opt('--hero', path.join(docs, 'hero.svg')));
const night = path.resolve(opt('--night', path.join(docs, 'night.svg')));
const terminal = path.resolve(opt('--terminal', path.join(docs, 'terminal.svg')));
const html = opt('--html', '');
const modulePath = process.env.PLAYWRIGHT_MODULE || path.join(process.env.PLAYWRIGHT_DIR || '', 'playwright', 'index.mjs');
if (!fs.existsSync(modulePath)) {
  console.error('shots: Playwright module not found at', modulePath);
  console.error('Set PLAYWRIGHT_MODULE to .../node_modules/playwright/index.mjs.');
  process.exit(2);
}
const { chromium } = await import(pathToFileURL(modulePath).href);

const browser = await chromium.launch({
  args: ['--use-angle=swiftshader', '--enable-unsafe-swiftshader'],
});

async function svgSize(file) {
  const text = fs.readFileSync(file, 'utf8');
  const m = text.match(/<svg[^>]*\swidth="(\d+(?:\.\d+)?)"[^>]*\sheight="(\d+(?:\.\d+)?)"/);
  if (!m) return { w: 1440, h: 900 };
  return { w: Math.ceil(parseFloat(m[1])), h: Math.ceil(parseFloat(m[2])) };
}

async function renderSVG(file, out) {
  const { w, h } = await svgSize(file);
  const page = await browser.newPage({ viewport: { width: w, height: h } });
  await page.goto(pathToFileURL(file).href, { timeout: 120000 });
  await page.waitForTimeout(700);
  await page.screenshot({ path: out, clip: { x: 0, y: 0, width: w, height: h }, timeout: 120000 });
  await page.close();
  console.log('wrote', out, `${w}x${h}`);
}

fs.mkdirSync(docs, { recursive: true });
await renderSVG(hero, path.join(docs, 'hero.png'));
await renderSVG(night, path.join(docs, 'night.png'));
await renderSVG(terminal, path.join(docs, 'terminal.png'));

if (html) {
  const file = pathToFileURL(path.resolve(html)).href;
  const desktop = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  await desktop.goto(file, { timeout: 120000 });
  await desktop.waitForTimeout(500);
  await desktop.screenshot({ path: path.join(docs, 'interactive.png'), timeout: 120000 });
  await desktop.close();
  console.log('wrote', path.join(docs, 'interactive.png'), '1440x900');

  const mobile = await browser.newPage({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1 });
  await mobile.goto(file, { timeout: 120000 });
  await mobile.waitForTimeout(500);
  await mobile.screenshot({ path: path.join(docs, 'mobile.png'), timeout: 120000 });
  await mobile.close();
  console.log('wrote', path.join(docs, 'mobile.png'), '390x844');
}

await browser.close();
