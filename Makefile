.PHONY: build build-frontend build-go build-probes lint lint-go lint-frontend lint-app run-watcher run-web migrate clean \
	app app-bundle install-app archive-app test-app app-not-running

# Build everything
build: build-frontend build-go build-probes

# Build frontend and copy to internal/web
build-frontend:
	cd web/frontend && npm ci && npm run build
	mkdir -p internal/web/frontend
	cp -r web/frontend/dist internal/web/frontend/

# Build Go binary (requires frontend to be built first)
build-go:
	go build -o monitor .

# Build probe executables
build-probes:
	go build -o probes/disk-space/disk-space ./probes/disk-space
	go build -o probes/command/command ./probes/command

# Lint everything
lint: lint-go lint-frontend lint-app

# Lint Go code (version pinned in tools/go.mod)
lint-go:
	go tool -modfile=./tools/go.mod golangci-lint run ./...

# Lint frontend code
lint-frontend:
	cd web/frontend && npm run lint

# Lint the Swift code (macOS only)
lint-app:
	swift format lint --strict --recursive app/Package.swift app/Sources app/Tests

# Test the menu bar app's logic (macOS only)
test-app:
	swift test --package-path app

# macOS stores UserDefaults, keychain items and permissions under the bundle
# identifier, so the dev build has its own. The identifier must not be
# com.jandubois.monitor, which is the label of the watcher's LaunchAgent.
# install-app and archive-app override all three variables.
APP_BUNDLE_ID = com.jandubois.monitor.app.dev
APP_BUNDLE_NAME = Monitor (dev)
APP = build/$(APP_BUNDLE_NAME).app
# The signature is ad hoc unless you name a certificate. With either an ad hoc
# signature or a self-signed certificate, macOS asks for the keychain password
# after each update, because the keychain ties the token to one exact build.
CODESIGN_IDENTITY ?= -
# The keychain that has the certificate, if it isn't in the search list
CODESIGN_KEYCHAIN ?=
# CFBundleShortVersionString can contain only digits and periods. The release
# workflow sets the version from the tag.
APP_VERSION ?= 0.0.0
# CFBundleVersion can contain only digits and periods, not a commit hash, so the
# build number is the number of commits.
APP_BUILD_NUMBER = $(shell git rev-list --count HEAD 2>/dev/null || echo 0)
APP_INSTALL_DIR ?= $(HOME)/Applications
APP_ARCHIVE = build/monitor-app-darwin-arm64.zip
LSREGISTER = /System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister

# Replacing the bundle under a running app would leave the old code running.
app-not-running:
	@test -z "$$(lsappinfo find bundleid=$(APP_BUNDLE_ID))" || \
		{ echo "$(APP_BUNDLE_NAME) is running; quit it and run make $(MAKECMDGOALS) again" >&2; exit 1; }

# LaunchServices keeps a deleted bundle registered, so unregister the bundle
# before deleting it. lsregister fails if the bundle was never registered.
define delete-app-bundle
"$(LSREGISTER)" -u "$(APP)" 2>/dev/null || true
rm -rf "$(APP)"
endef

# Build the menu bar app. archive-app uses app-bundle, which skips the check for
# a running app, because it doesn't replace an app that could be running.
app: app-not-running
app app-bundle:
	swift build --package-path app --configuration release --product MonitorApp
	rm -rf "$(APP)"
	mkdir -p "$(APP)/Contents/MacOS"
	sed -e 's/@BUNDLE_ID@/$(APP_BUNDLE_ID)/g' -e 's/@BUNDLE_NAME@/$(APP_BUNDLE_NAME)/g' \
		-e 's/@VERSION@/$(APP_VERSION)/g' -e 's/@BUILD_NUMBER@/$(APP_BUILD_NUMBER)/g' \
		app/Info.plist.in > "$(APP)/Contents/Info.plist"
	cp "$$(swift build --package-path app --configuration release --show-bin-path)/MonitorApp" "$(APP)/Contents/MacOS/"
	codesign --force $(if $(CODESIGN_KEYCHAIN),--keychain "$(CODESIGN_KEYCHAIN)") --sign "$(CODESIGN_IDENTITY)" "$(APP)"
	codesign --verify --deep --strict "$(APP)"

install-app archive-app: APP_BUNDLE_ID = com.jandubois.monitor.app
install-app archive-app: APP_BUNDLE_NAME = Monitor

# Build the menu bar app and install it in APP_INSTALL_DIR. Copy the new app next
# to the old one before deleting the old one, so that a failed copy leaves the
# old app in place.
install-app: APP = build/install/$(APP_BUNDLE_NAME).app
install-app: app
	mkdir -p "$(APP_INSTALL_DIR)"
	rm -rf "$(APP_INSTALL_DIR)/Monitor.app.installing"
	cp -R "$(APP)" "$(APP_INSTALL_DIR)/Monitor.app.installing"
	rm -rf "$(APP_INSTALL_DIR)/Monitor.app"
	mv "$(APP_INSTALL_DIR)/Monitor.app.installing" "$(APP_INSTALL_DIR)/Monitor.app"
	$(delete-app-bundle)

# Build the menu bar app and archive it for the Homebrew cask
archive-app: APP = build/archive/$(APP_BUNDLE_NAME).app
archive-app: app-bundle
	rm -f "$(APP_ARCHIVE)"
	ditto -c -k --norsrc --keepParent "$(APP)" "$(APP_ARCHIVE)"
	$(delete-app-bundle)

# Run watcher locally (requires a web server at http://localhost:8080)
run-watcher:
	go run . watcher --probes-dir ./probes

# Run web server locally (requires AUTH_TOKEN and a database; set DATABASE_PATH and run "make migrate" first)
run-web:
	go run . web

# Run database migrations
migrate:
	go run . migrate

# Clean build artifacts
clean:
	rm -rf monitor
	rm -rf build app/.build
	rm -rf internal/web/frontend/dist
	rm -f probes/disk-space/disk-space
	rm -f probes/command/command

# Docker build
docker-build:
	docker compose build

# Docker up
docker-up:
	docker compose up -d

# Docker down
docker-down:
	docker compose down
