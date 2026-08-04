.PHONY: check test lint cover smoke

# Everything CI gates on, in one command.
check: test lint cover

test:
	go test ./... -race -count=1

lint:
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...

# Coverage over the library only. The examples carry no tests by design, and
# including them drags the total below the gate for no useful reason — CI
# excludes them the same way.
cover:
	go test -covermode=atomic -coverprofile=cover.out $$(go list ./... | grep -v /examples)
	@go tool cover -func=cover.out | tail -1

# Smoke test against a live API. REQUIRED BEFORE TAGGING A RELEASE.
#
# This is the only check that reads a response body the SDK did not write.
# Unit tests assert against bodies the tests themselves fabricate, so they
# cannot see a wrong wire contract — three separate response-shape bugs
# reached the eve of v0.1.0 that way, and this test caught the last of them
# on its first run. Run it before every tag, and read the failures rather
# than the exit code alone.
#
#   OMNISTREAM_API_KEY=os_... OMNISTREAM_BASE_URL=https://host make smoke
#
# Read-only. Pass SEND=1 to also deliver one real message to the first open
# conversation — that reaches a real customer, so it is opt-in.
smoke:
	@test -n "$$OMNISTREAM_API_KEY" || (echo "set OMNISTREAM_API_KEY" && exit 2)
	@test -n "$$OMNISTREAM_BASE_URL" || (echo "set OMNISTREAM_BASE_URL" && exit 2)
	go run ./examples/smoke $(if $(SEND),-send,)
