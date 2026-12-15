.PHONY: all proto proto-generate proto-lint proto-clean service service-build service-run service-test service-lint service-clean frontend frontend-build frontend-preview frontend-test frontend-lint lint test icons icons-clean docs integration-test it screenshots

all: proto-generate frontend-build service-build

lint: proto-lint service-lint frontend-lint

test: service-test frontend-test

proto:
	$(MAKE) -wC proto

proto-generate:
	$(MAKE) -wC proto generate

proto-lint:
	$(MAKE) -wC proto lint

proto-clean:
	$(MAKE) -wC proto clean


# Service targets
service:
	$(MAKE) -wC service

service-build:
	$(MAKE) -wC service build

service-run:
	$(MAKE) -wC service run

service-test:
	$(MAKE) -wC service test

service-lint:
	$(MAKE) -wC service lint

service-clean:
	$(MAKE) -wC service clean

service-prep:
	$(MAKE) -wC service prep

# Frontend targets
frontend:
	$(MAKE) -wC frontend

frontend-build:
	$(MAKE) -wC frontend build

frontend-preview:
	$(MAKE) -wC frontend preview

frontend-test:
	$(MAKE) -wC frontend test

frontend-lint:
	$(MAKE) -wC frontend lint

# PWA icons: icon.svg is a plain-SVG export of the logo; the PNGs are rendered from it.
ICON_SIZES = 72 96 128 144 152 192 384 512
ICON_DIR = frontend/public/icons
LOGO_SVG = logo.svg

icons: $(ICON_DIR)/icon.svg $(foreach size,$(ICON_SIZES),$(ICON_DIR)/icon-$(size)x$(size).png)

$(ICON_DIR)/icon.svg: $(LOGO_SVG)
	@mkdir -p $(ICON_DIR)
	inkscape --export-plain-svg --export-filename="$@" "$<"

$(ICON_DIR)/icon-%.png: $(ICON_DIR)/icon.svg
	@echo "Generating icon: $@"
	@mkdir -p $(ICON_DIR)
	@size=$$(echo $* | sed 's/x.*//'); \
	if [ -z "$$size" ]; then \
		echo "Error: Could not extract size from pattern $*"; \
		exit 1; \
	fi; \
	inkscape --export-filename="$@" --export-width=$$size --export-height=$$size "$<"

icons-clean:
	@echo "Cleaning generated icons..."
	@rm -f $(foreach size,$(ICON_SIZES),$(ICON_DIR)/icon-$(size)x$(size).png)
	@echo "Icons cleaned."

docs:
	$(MAKE) -wC docs
	./docs/node_modules/.bin/antora antora-playbook.yml

integration-test: service-build frontend-build
	$(MAKE) -wC integration-tests

it: integration-test

# Marketing screenshots: needs podman (or CONTAINER=docker) and repo-helper,
# so it is not part of `all`.
screenshots:
	$(MAKE) -wC var/marketing/screenshots
