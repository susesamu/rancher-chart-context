.PHONY: all fmt vet test cover fixtures

CHARTS_REPO ?= ../charts

all: fmt vet test

fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

test:
	go test -race -count=1 ./...

cover:
	go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out | tail -1

# Refresh chart fixtures from a local rancher/charts clone.
fixtures:
	python3 -I scripts/refresh-fixtures.py $(CHARTS_REPO)
