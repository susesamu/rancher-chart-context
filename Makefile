.PHONY: all fmt vet test cover fixtures render

CHARTS_REPO ?= ../charts
OB_CHARTS_REPO ?= ../ob-team-charts

all: fmt vet test

fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

test:
	go test -race -count=1 ./...

cover:
	go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out | tail -1

# Refresh chart fixtures from local rancher/charts and ob-team-charts clones.
fixtures:
	python3 -I scripts/refresh-fixtures.py $(CHARTS_REPO) $(OB_CHARTS_REPO)

# Render real charts with the library's values (needs a rancher/charts clone).
render:
	cd test/render && CHARTS_REPO=$(abspath $(CHARTS_REPO)) go test -count=1 ./...
