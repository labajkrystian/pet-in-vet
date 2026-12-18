// Renders the Capacitor icon and splash sources in assets/ from assets/paw-mark.svg.
// (Not named logo.svg on purpose: @capacitor/assets would pick that up as a second source.)
// `npm run cap:assets` runs this, then @capacitor/assets turns the PNGs into every
// iOS and Android size. Re-run it after changing the logo or the brand colour.
import { readFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';

const BRAND = '#006874'; // Material 3 cyan primary (tone 40), as in src/styles.scss.
const BRAND_DARK = '#00363d'; // cyan tone 20, for dark-mode splash.

const assetsDir = join(dirname(fileURLToPath(import.meta.url)), '..', 'assets');
const logo = await readFile(join(assetsDir, 'paw-mark.svg'));

async function render(file, size, logoSize, background) {
  const mark = await sharp(logo, { density: 1200 }).resize(logoSize, logoSize).png().toBuffer();
  const canvas = sharp({
    create: { width: size, height: size, channels: 4, background: background ?? { r: 0, g: 0, b: 0, alpha: 0 } },
  });
  await canvas
    .composite([{ input: mark, gravity: 'centre' }])
    .png()
    .toFile(join(assetsDir, file));
}

// Full-bleed icon for iOS and legacy Android.
await render('icon-only.png', 1024, 720, BRAND);
// Android adaptive icon: the foreground keeps inside the 66% safe zone.
await render('icon-foreground.png', 1024, 560);
await sharp({ create: { width: 1024, height: 1024, channels: 4, background: BRAND } })
  .png()
  .toFile(join(assetsDir, 'icon-background.png'));
// Splash screens (centre-cropped by each platform).
await render('splash.png', 2732, 600, BRAND);
await render('splash-dark.png', 2732, 600, BRAND_DARK);

console.log(`Rendered icon and splash sources into ${assetsDir}`);
