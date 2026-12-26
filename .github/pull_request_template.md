## Summary

## Verification

- [ ] `go test ./...`
- [ ] `go test -race ./...`
- [ ] `go vet ./...`
- [ ] `cd website && npm run docs:build` (if docs changed)
- [ ] No secrets, session files or QQ module binaries committed
- [ ] Commit subjects use Gitmoji + conventional type prefix

## Compatibility / Security

- [ ] PC/Android unified-module boundary respected
- [ ] Signing fail-closed / no implicit unsigned fallback
- [ ] CHANGELOG and docs updated if user-visible
