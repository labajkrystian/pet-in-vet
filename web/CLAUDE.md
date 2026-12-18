# web/ — Angular app (and Capacitor mobile shell)

See `.factory/areas/UI.md` and `.factory/areas/Mobile.md`. Short version:

- Standalone components, lazy feature routes, signals, typed reactive forms, Angular Material.
- `src/app/api/` is generated from `openapi/openapi.yaml`: never edit it by hand.
- Tokens never go in localStorage. Mobile keeps the refresh token in Keychain/Keystore.
- Run: `npm run lint && npm test -- --watch=false && npm run build`
