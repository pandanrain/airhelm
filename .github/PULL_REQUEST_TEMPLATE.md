## Summary

<!-- Describe what this PR changes and why. -->

## Type of Change

- [ ] Bug fix
- [ ] New feature / engine adapter
- [ ] Documentation / ops / CI
- [ ] Refactoring (no functional changes)

## Verification

- [ ] Ran `make test` (`vue-tsc` + `vite build` + `npm --prefix web test` + `go test -count=1 ./...`)
- [ ] Verified `gofmt -l .` is empty and `go vet ./...` passes
- [ ] Verified `TestModuleBoundary` passes cleanly
- [ ] Verified `make build-all` if cross-platform build or OS service logic changed
- [ ] Updated `README.md` or `CHANGELOG.md` if user-facing behavior changed
