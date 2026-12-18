// MOB-01 checks for the Capacitor shell: the native projects in ios/ and android/ wrap the
// Angular build under one app id, with icons and splash screens, and no signing secrets.
// Run with `npm run test:mobile` (also part of `make test`). The device check itself
// (`npm run android:build`, Xcode) runs in CI and by hand: see web/README.md.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const web = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const read = (p) => readFileSync(join(web, p), 'utf8');
const json = (p) => JSON.parse(read(p));

const APP_ID = 'com.petinvet.app';
const APP_NAME = 'petInVet';

// Resolved config as the Capacitor CLI sees it (capacitor.config.ts is TypeScript).
function capConfig() {
  return JSON.parse(execFileSync('npx', ['cap', 'config', '--json'], { cwd: web, encoding: 'utf8' })).app.extConfig;
}

test('capacitor.config.ts sets the app id, name and points at the Angular build output', () => {
  const config = capConfig();
  assert.equal(config.appId, APP_ID);
  assert.equal(config.appName, APP_NAME);
  // @angular/build:application writes to dist/<project>/browser unless outputPath says otherwise.
  const [project, def] = Object.entries(json('angular.json').projects)[0];
  assert.equal(def.architect.build.options.outputPath, undefined, 'outputPath changed: update webDir too');
  assert.equal(config.webDir, `dist/${project}/browser`);
});

test('Capacitor packages are on major version 8 and the CLI is a dev dependency', () => {
  const pkg = json('package.json');
  for (const name of ['@capacitor/core', '@capacitor/android', '@capacitor/ios', '@capacitor/splash-screen']) {
    assert.match(pkg.dependencies[name] ?? '', /^\^?8\./, `${name} must be Capacitor 8`);
  }
  assert.match(pkg.devDependencies['@capacitor/cli'] ?? '', /^\^?8\./);
  assert.equal(pkg.dependencies['@capacitor/cli'], undefined);
});

test('package.json has build scripts for both platforms', () => {
  const { scripts } = json('package.json');
  for (const s of ['cap:sync', 'cap:assets', 'android:build', 'android:run', 'ios:run']) {
    assert.ok(scripts[s], `npm script ${s} is missing`);
  }
  assert.match(scripts['android:build'], /ng build.*cap sync android.*gradlew assembleDebug/);
});

test('the Android project uses the same app id and name', () => {
  const gradle = read('android/app/build.gradle');
  assert.match(gradle, new RegExp(`applicationId "${APP_ID.replaceAll('.', '\\.')}"`));
  assert.match(gradle, new RegExp(`namespace = "${APP_ID.replaceAll('.', '\\.')}"`));
  const strings = read('android/app/src/main/res/values/strings.xml');
  assert.match(strings, new RegExp(`<string name="app_name">${APP_NAME}</string>`));
});

test('Android sources and tests live in the app id package, not the template one', () => {
  const pkgDir = APP_ID.replaceAll('.', '/');
  const tracked = execFileSync('git', ['ls-files', 'android/app/src'], { cwd: web, encoding: 'utf8' })
    .split('\n')
    .filter((f) => f.endsWith('.java') || f.endsWith('.kt'));
  assert.ok(tracked.length > 0, 'no Android sources found');
  for (const f of tracked) {
    assert.ok(f.includes(`/java/${pkgDir}/`), `${f} is outside package ${APP_ID}`);
    assert.match(read(f), new RegExp(`^package ${APP_ID.replaceAll('.', '\\.')};`, 'm'), `${f} declares the wrong package`);
  }
  // The instrumented test checks the installed package name: it must match the applicationId.
  const instrumented = read(`android/app/src/androidTest/java/${pkgDir}/ExampleInstrumentedTest.java`);
  const asserted = [...instrumented.matchAll(/assertEquals\("([^"]+)",\s*appContext\.getPackageName\(\)\)/g)].map((m) => m[1]);
  assert.deepEqual(asserted, [APP_ID]);
});

test('the iOS project uses the same bundle id and display name', () => {
  const pbx = read('ios/App/App.xcodeproj/project.pbxproj');
  const ids = [...pbx.matchAll(/PRODUCT_BUNDLE_IDENTIFIER = ([^;]+);/g)].map((m) => m[1]);
  assert.ok(ids.length >= 2, 'Debug and Release need a bundle id');
  assert.deepEqual([...new Set(ids)], [APP_ID]);
  assert.match(read('ios/App/App/Info.plist'), new RegExp(`<key>CFBundleDisplayName</key>\\s*<string>${APP_NAME}</string>`));
});

test('icons and splash screens are generated for both platforms', () => {
  for (const f of ['assets/paw-mark.svg', 'assets/icon-only.png', 'assets/icon-foreground.png', 'assets/icon-background.png', 'assets/splash.png', 'assets/splash-dark.png']) {
    assert.ok(existsSync(join(web, f)), `${f} is missing: run npm run cap:assets`);
  }
  for (const density of ['mdpi', 'hdpi', 'xhdpi', 'xxhdpi', 'xxxhdpi']) {
    for (const f of ['ic_launcher.png', 'ic_launcher_round.png', 'ic_launcher_foreground.png']) {
      assert.ok(existsSync(join(web, `android/app/src/main/res/mipmap-${density}/${f}`)), `android ${density}/${f} missing`);
    }
  }
  assert.ok(existsSync(join(web, 'android/app/src/main/res/drawable/splash.png')));
  assert.ok(existsSync(join(web, 'android/app/src/main/res/drawable-night/splash.png')));

  const icons = json('ios/App/App/Assets.xcassets/AppIcon.appiconset/Contents.json').images;
  for (const img of icons.filter((i) => i.filename)) {
    assert.ok(existsSync(join(web, 'ios/App/App/Assets.xcassets/AppIcon.appiconset', img.filename)), `iOS icon ${img.filename} missing`);
  }
  assert.ok(icons.some((i) => i.filename), 'iOS app icon set is empty');
  const splash = json('ios/App/App/Assets.xcassets/Splash.imageset/Contents.json').images;
  for (const img of splash) {
    assert.ok(existsSync(join(web, 'ios/App/App/Assets.xcassets/Splash.imageset', img.filename)), `iOS splash ${img.filename} missing`);
  }
});

test('no signing keys, provisioning profiles or Firebase config are tracked', () => {
  const tracked = execFileSync('git', ['ls-files', 'android', 'ios'], { cwd: web, encoding: 'utf8' }).split('\n');
  const secret = /(\.jks|\.keystore|\.p12|\.mobileprovision|\.cer|google-services\.json|GoogleService-Info\.plist|keystore\.properties)$/;
  assert.deepEqual(tracked.filter((f) => secret.test(f)), []);
  assert.match(read('android/.gitignore'), /^google-services\.json$/m);
  assert.match(read('android/.gitignore'), /^\*\.jks$/m);
  assert.match(read('ios/.gitignore'), /^GoogleService-Info\.plist$/m);
  assert.match(read('ios/.gitignore'), /^\*\.mobileprovision$/m);
});

test('web assets copied by cap sync are not committed', () => {
  assert.match(read('android/.gitignore'), /^app\/src\/main\/assets\/public$/m);
  assert.match(read('ios/.gitignore'), /^App\/App\/public$/m);
});
