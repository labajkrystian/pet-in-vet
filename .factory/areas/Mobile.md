**Mobile (Capacitor 8 around the Angular app) — native projects in `web/ios` and `web/android`**

- The mobile app is the Angular app in `web/`, wrapped by Capacitor. Put shared logic in Angular; native code only when a plugin cannot do it.
- Use official plugins: `@capacitor/camera`, `@capacitor/push-notifications`, a secure-storage plugin for the refresh token (Keychain/Keystore). Sent as a header on mobile, not a cookie.
- Detect platform with `Capacitor.isNativePlatform()` and keep the web path working.
- After changing web code that mobile uses, run `npx cap sync`.
- CI runners here are Linux: you cannot run the iOS simulator. Make sure `npm run build && npx cap sync android` works and `./gradlew assembleDebug` builds in `web/android` when the Android SDK is present; describe manual device checks in the result summary.
- Never commit signing keys, provisioning profiles, `google-services.json` or `GoogleService-Info.plist` with real values. Use placeholders and document the secret names.
