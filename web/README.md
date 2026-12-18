# petInVet web app

Angular (standalone components, zoneless, signals) with Angular Material 3. The same build runs in the
browser and inside Capacitor on iOS and Android.

## Commands

| Command | What it does |
| --- | --- |
| `npm start` | Dev server on http://localhost:4200 |
| `npm run lint` | ESLint (angular-eslint, including template accessibility rules) |
| `npm test -- --watch=false` | Unit tests (Vitest + Angular Testing Library) |
| `npm run build` | Production build into `dist/petinvet` |

From the repo root, `make lint` and `make test` run the same checks. CI runs lint, tests and build on every
push and pull request (`.github/workflows/ci.yml`).

## Runtime config

The API base URL is not baked into the build. `src/main.ts` loads `config.json` before bootstrapping and
provides it as `RUNTIME_CONFIG` (`src/app/core/runtime-config.ts`). `public/config.json` holds the local
default (`http://localhost:8080`); the container image serves its own `/config.json` from the
`API_BASE_URL` env var.

## Container image

`Dockerfile` builds the app with Node and serves it with unprivileged nginx on port 8080 (config in
`nginx/`). `make web-image` from the repo root builds it and runs `scripts/container-smoke.sh`.
Details and an exercise: `docs/devops/00-containers.md`.

## Layout

- `src/app/layout/` the app shell: toolbar, side navigation on wide screens, bottom tabs on phones
  (below 600px). Destinations are listed once in `nav-items.ts`.
- `src/app/features/<feature>/` one folder per feature, each with a `<feature>.routes.ts` that
  `app.routes.ts` lazy-loads.
- `src/app/api/` generated API client (from `openapi/openapi.yaml`, via `make gen`). Never edit by hand.

Fonts (Roboto, Material Symbols) are bundled from npm rather than loaded from a CDN, so the app works
offline inside Capacitor.

## Mobile (Capacitor 8)

`ios/` and `android/` are the native projects. They load the Angular build (`dist/petinvet/browser`,
copied in by `cap sync`). App id `com.petinvet.app`, name `petInVet`, set in `capacitor.config.ts`.

| Command | What it does |
| --- | --- |
| `npm run cap:sync` | Build the web app and copy it into both native projects. Run after any web change. |
| `npm run android:build` | Build, sync and `./gradlew assembleDebug` (APK in `android/app/build/outputs/apk/debug`) |
| `npm run android:run` | Build and run on an Android emulator or device (`cap run android`) |
| `npm run ios:run` | Build and run on an iOS simulator or device (`cap run ios`, macOS + Xcode only) |
| `npm run android:open` / `ios:open` | Open the project in Android Studio / Xcode |
| `npm run cap:assets` | Regenerate app icons and splash screens from `assets/paw-mark.svg` |
| `npm run test:mobile` | Checks for the native projects: ids, icons, splash, no committed secrets |

Requirements: Node 22+, JDK 21 and the Android SDK (API 36) for Android; macOS with Xcode 26+ for iOS.
iOS uses Swift Package Manager, so CocoaPods is not needed. CI builds the debug APK on every pull request
(`android` job in `.github/workflows/ci.yml`); the iOS build is checked by hand.

### Checking it on a simulator or emulator

1. `npm ci`
2. Android: start an emulator from Android Studio's Device Manager, then `npm run android:run` and pick it.
3. iOS: `npm run ios:run` and pick an iPhone simulator (or `npm run ios:open` and press Run in Xcode).
4. You should see the cyan paw splash, then the petInVet shell: toolbar, bottom tabs (Pets, Reminders,
   Account) on a phone, with the content clear of the notch and home indicator.

### Icons and splash screens

`assets/paw-mark.svg` is the source. `npm run cap:assets` renders `assets/*.png` from it
(`scripts/render-app-assets.mjs`) and then `@capacitor/assets` writes every size into `ios/` and
`android/`. Commit the results.

### Secrets

Signing keys, provisioning profiles, `google-services.json` and `GoogleService-Info.plist` are git-ignored
and never committed. Release builds will read them from CI secrets (to be added with the release
pipeline): `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`,
`ANDROID_KEY_PASSWORD`, `GOOGLE_SERVICES_JSON`, `IOS_CERTIFICATE_P12_BASE64`, `IOS_CERTIFICATE_PASSWORD`,
`IOS_PROVISIONING_PROFILE_BASE64`, `GOOGLE_SERVICE_INFO_PLIST`.
