LIBOQS_DIR ?= vendor/liboqs
BUILD_DIR := build
LIBOQS_BUILD_DIR := $(BUILD_DIR)/liboqs
LIBOQS_PREFIX := $(LIBOQS_BUILD_DIR)/install
LIBOQS_A := $(LIBOQS_PREFIX)/lib/liboqs.a

GO ?= go
CMAKE ?= cmake
GOFLAGS ?= -mod=mod
VERSION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
SOURCE_COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
LIBOQS_COMMIT ?= $(shell git -C $(LIBOQS_DIR) rev-parse HEAD 2>/dev/null || echo unknown)
DEPLOYMENT_MANIFEST := $(BUILD_DIR)/mesh.manifest.json
LIBOQS_CMAKE_OPTIONS := -DCMAKE_INSTALL_PREFIX=$(abspath $(LIBOQS_PREFIX)) \
	-DCMAKE_INSTALL_LIBDIR=lib -DBUILD_SHARED_LIBS=OFF \
	-DOQS_BUILD_ONLY_LIB=ON -DOQS_USE_OPENSSL=OFF \
	-DOQS_MINIMAL_BUILD=SIG_ml_dsa_44

CGO_ENV := CGO_ENABLED=1 \
	GOFLAGS="$(GOFLAGS)" \
	CGO_CFLAGS="-I$(abspath $(LIBOQS_PREFIX))/include" \
	CGO_LDFLAGS="-L$(abspath $(LIBOQS_PREFIX))/lib -loqs"

.PHONY: all build test run clean liboqs embedded test-embedded test-integration compression-bench

all: build

TEST_PACKAGES := . ./internal/... ./native ./testdata/binary_field_oracle ./testdata/ml_dsa44 ./testdata/token_oracle
# make test                 every Go test, internal/server split over 4 processes
# make test T=TestName      the tests matching TestName in internal/server
# make test T=TestName P=./internal/transport
P ?= ./internal/server
ifdef T
TEST_PACKAGES := $(P)
TEST_FLAGS := -timeout=30m -run '$(T)'
endif
# Flags such as -run and -coverprofile need one process, so only the plain
# command splits the tests.
ifeq ($(origin TEST_FLAGS)$(origin GOFLAGS),undefinedfile)
TEST_SHARDS ?= 4
endif
TEST_FLAGS ?= -timeout=30m
TEST_SHARDS ?= 1

embedded: liboqs
	$(CGO_ENV) $(GO) build -tags mesh_embedded -buildmode=c-shared -ldflags "-extldflags=-Wl,--version-script=$(abspath native/mesh_embedded.map),-soname,libmesh_embedded.so" -o $(BUILD_DIR)/libmesh_embedded.so .

test-embedded: embedded
	$(CGO_ENV) $(GO) test -tags mesh_embedded -run ^TestEmbedded ./internal/server
	$(CC) $(CPPFLAGS) $(CFLAGS) -std=c11 -Wall -Wextra -Werror -Inative tests/native/embedded_host.c \
		$(LDFLAGS) -L$(BUILD_DIR) -lmesh_embedded -o $(BUILD_DIR)/embedded_host
	LD_LIBRARY_PATH="$(abspath $(BUILD_DIR))$${LD_LIBRARY_PATH:+:$$LD_LIBRARY_PATH}" \
		python3 -B tests/native/check_embedded_host.py $(BUILD_DIR)/embedded_host

test-integration: build
	$(CGO_ENV) $(GO) build -o $(BUILD_DIR)/signing_oracle ./testdata/ml_dsa44
	python3 -B tests/native/check_account_2fa.py ./mesh $(BUILD_DIR)/signing_oracle
	MESH_TEST_BUILD_VERSION="$(VERSION)" python3 -B tests/native/check_http_listener.py ./mesh $(BUILD_DIR)/signing_oracle --server

compression-bench:
	mkdir -p $(BUILD_DIR)/compression-bench
	cd bench/compression && $(GO) build -o $(abspath $(BUILD_DIR))/compression-bench/compression-bench .

liboqs:
	set -e; \
	status=0; \
	python3 -B scripts/verify_deployment_inputs.py check-native-build \
		--source-dir "$(LIBOQS_DIR)" --build-dir "$(LIBOQS_BUILD_DIR)" \
		--artifact "$(LIBOQS_A)" --cmake "$(CMAKE)" \
		--cmake-options "$(LIBOQS_CMAKE_OPTIONS)" || status=$$?; \
	if [ "$$status" -eq 0 ]; then \
		:; \
	elif [ "$$status" -eq 2 ]; then \
		rm -rf "$(LIBOQS_BUILD_DIR)"; \
		$(CMAKE) -S $(LIBOQS_DIR) -B $(LIBOQS_BUILD_DIR) $(LIBOQS_CMAKE_OPTIONS); \
		$(CMAKE) --build $(LIBOQS_BUILD_DIR) --target install; \
		python3 -B scripts/verify_deployment_inputs.py record-native-build \
			--source-dir "$(LIBOQS_DIR)" --build-dir "$(LIBOQS_BUILD_DIR)" \
			--artifact "$(LIBOQS_A)" --cmake "$(CMAKE)" \
			--cmake-options "$(LIBOQS_CMAKE_OPTIONS)"; \
	else \
		exit "$$status"; \
	fi

build: liboqs
	$(CGO_ENV) $(GO) build -ldflags "-X main.BuildVersion=$(VERSION)" -o mesh .
	$(CGO_ENV) python3 -B scripts/verify_deployment_inputs.py record-artifact-manifest \
		--output mesh --manifest "$(DEPLOYMENT_MANIFEST)" \
		--source-commit "$(SOURCE_COMMIT)" --liboqs-commit "$(LIBOQS_COMMIT)" \
		--native-metadata "$(LIBOQS_BUILD_DIR)/.mesh-native-build.json"

test: liboqs
ifeq ($(TEST_SHARDS),1)
	$(CGO_ENV) $(GO) test $(TEST_FLAGS) $(TEST_PACKAGES)
else
	$(CGO_ENV) $(GO) run ./internal/testshards -shards=$(TEST_SHARDS) -split=./internal/server -flags="$(TEST_FLAGS)" $(TEST_PACKAGES)
endif

run: liboqs
	$(CGO_ENV) $(GO) run .

clean:
	rm -rf $(BUILD_DIR) mesh ksync
