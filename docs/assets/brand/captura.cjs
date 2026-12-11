// Portada y diagramas con Chromium dentro de nxy-docs (cwd = raiz del repo).
//   node docs/assets/brand/captura.cjs banner                 portada -> docs/assets/brand/banner.png (2560x1440)
//   node docs/assets/brand/captura.cjs diagrama <nombres...>  diagramas -> docs/assets/diagrams/<n>.png (2560x1440)
// Falla (exit 1) si no cargo una fuente de la marca: nada de fuente de reemplazo en silencio.
const fs = require('fs');
const path = require('path');
const { pathToFileURL } = require('url');

const ASSETS = path.resolve('docs/assets');

function fail(msg) { console.error('captura: ' + msg); process.exit(1); }

async function listo(page) {
  await page.evaluate(async () => {
    await Promise.all([
      document.fonts.load('900 30px Archivo'),
      document.fonts.load('16px "JetBrains Mono"'),
      document.fonts.load('700 16px "JetBrains Mono"'),
    ]);
    await document.fonts.ready;
    await Promise.all([...document.images].map((i) => i.decode()));
  });
  const ok = await page.evaluate(() => {
    const cargada = (n) => [...document.fonts].some((f) => f.family.replace(/["']/g, '').includes(n) && f.status === 'loaded');
    return cargada('Archivo') && cargada('JetBrains Mono');
  });
  if (!ok) fail('la fuente Archivo o JetBrains Mono no cargo (Google Fonts sin red?)');
}

async function main() {
  const [modo, ...nombres] = process.argv.slice(2);
  if (!['banner', 'diagrama'].includes(modo)) fail('uso: captura.cjs banner|diagrama [nombres...]');
  if (modo !== 'banner' && nombres.length === 0) fail('uso: captura.cjs ' + modo + ' <nombres...>');
  const puppeteer = require('/opt/docs/node_modules/puppeteer-core');
  const browser = await puppeteer.launch({ executablePath: '/usr/bin/chromium', args: ['--no-sandbox'] });
  try {
    if (modo === 'banner') {
      const page = await browser.newPage();
      await page.setViewport({ width: 1280, height: 720, deviceScaleFactor: 2 });
      await page.goto(pathToFileURL(path.join(ASSETS, 'brand', 'banner.html')).href, { waitUntil: 'networkidle0' });
      await listo(page);
      await page.screenshot({ path: path.join(ASSETS, 'brand', 'banner.png') });
      await page.close();
      console.log('captura: banner');
    } else {
      for (const n of nombres) {
        const html = path.join(ASSETS, 'diagrams', n + '.html');
        if (!fs.existsSync(html)) fail('no existe ' + html);
        const page = await browser.newPage();
        await page.setViewport({ width: 1280, height: 720, deviceScaleFactor: 2 });
        await page.goto(pathToFileURL(html).href, { waitUntil: 'networkidle0' });
        await listo(page);
        await page.screenshot({ path: path.join(ASSETS, 'diagrams', n + '.png') });
        await page.close();
        console.log('captura: diagrama ' + n);
      }
    }
  } finally {
    await browser.close();
  }
}

main().catch((e) => fail(e.stack || String(e)));
