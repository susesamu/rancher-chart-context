.PHONY: all fmt vet test cover fuzz fixtures render cli plugin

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

# Fuzz each target (FUZZTIME per target). Seed inputs already run in `make test`.
FUZZTIME ?= 30s
fuzz:
	go test -run='^$$' -fuzz='^FuzzParsePath$$' -fuzztime=$(FUZZTIME) ./internal/values
	go test -run='^$$' -fuzz='^FuzzDecodeRecord$$' -fuzztime=$(FUZZTIME) .
	go test -run='^$$' -fuzz='^FuzzResolveWithDeployedRecord$$' -fuzztime=$(FUZZTIME) .

# Refresh chart fixtures from local rancher/charts and ob-team-charts clones.
fixtures:
	python3 -I scripts/refresh-fixtures.py $(CHARTS_REPO) $(OB_CHARTS_REPO)

# Render real charts with the library's values (needs a rancher/charts clone).
render:
	cd test/render && CHARTS_REPO=$(abspath $(CHARTS_REPO)) go test -count=1 ./...

# The CLI (separate module): vet, test and build bin/chartcontext.
cli:
	cd cmd/chartcontext && go vet ./... && go test -race -count=1 ./... && go build -o ../../bin/chartcontext .

# Install the CLI as a Helm plugin from source (helm rancher ...), for the helm on PATH.
plugin: cli
	rm -rf build/plugin && mkdir -p build/plugin/rancher/bin
	cp bin/chartcontext build/plugin/rancher/bin/
	cp plugin/plugin.yaml build/plugin/rancher/
	-helm plugin uninstall rancher >/dev/null 2>&1
	helm plugin install build/plugin/rancher
