# Everything runs in containers: no Go toolchain is needed on the host.
BIN_NAME ?= bkp
VERSION  ?= dev
# Where modules get installed on the server: <BASE_DIR>/<module>.
BASE_DIR ?= /opt/bkp/modules

.PHONY: tidy test build

# (Re)generate go.mod / go.sum.
tidy:
	docker build --target tidy --output type=local,dest=. .

test:
	docker build --target test --progress=plain .

build:
	docker build --no-cache --target artifact --build-arg BIN_NAME=$(BIN_NAME) --build-arg BASE_DIR=$(BASE_DIR) --build-arg VERSION=$(VERSION) \
		--output type=local,dest=bin .
	@ls -lh bin/
