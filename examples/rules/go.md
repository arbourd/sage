---
globs:
  - "**/*.go"
  - "**/go.mod"
---

# Go Verification Rule

Before finishing any Go change, run:

```bash
gofmt -l .
go vet ./...
go test -race -count=1 ./...
```
