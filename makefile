# Native make shim. The canonical build is the GNU Makefile.
GMAKE ?= gmake

.PHONY: all build test run clean liboqs embedded test-embedded test-integration compression-bench

.MAIN: all

all:
	$(GMAKE) -f Makefile $@

build test run clean liboqs embedded test-embedded test-integration compression-bench:
	$(GMAKE) -f Makefile $@
