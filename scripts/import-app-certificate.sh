#!/usr/bin/env bash
# Imports the certificate that signs the menu bar app into a new keychain on a
# GitHub runner, and sets CODESIGN_IDENTITY for the job's later steps. Don't run
# it on your own Mac, because it replaces the keychain search list.
#
# APP_CERTIFICATE_P12 has the base64-encoded certificate and private key, and
# APP_CERTIFICATE_PASSWORD has their password.
set -o errexit -o nounset -o pipefail

if [[ -z ${APP_CERTIFICATE_P12:-} || -z ${APP_CERTIFICATE_PASSWORD:-} ]]; then
	echo "::error::Set the secrets APP_CERTIFICATE_P12 and APP_CERTIFICATE_PASSWORD"
	exit 1
fi

certificate="${RUNNER_TEMP:?}/app-signing.p12"
keychain="${RUNNER_TEMP}/app-signing.keychain-db"
keychain_password=$(openssl rand -hex 32)

base64 --decode <<<"${APP_CERTIFICATE_P12}" >"${certificate}"
security create-keychain -p "${keychain_password}" "${keychain}"
# Without options, this turns off the timeout that locks the keychain.
security set-keychain-settings "${keychain}"
security import "${certificate}" -k "${keychain}" -P "${APP_CERTIFICATE_PASSWORD}" -T /usr/bin/codesign

# find-identity prints a list of all identities and a list of the valid ones, so
# the same identity can appear twice.
identity=$(security find-identity -p codesigning "${keychain}" |
	awk '$1 ~ /^[0-9]+\)$/ { print $2 }' | sort -u)
if [[ ! ${identity} =~ ^[0-9A-F]{40}$ ]]; then
	echo "::error::APP_CERTIFICATE_P12 must have exactly one code signing identity"
	exit 1
fi

# Let codesign use the key without a password dialog.
security set-key-partition-list -S apple-tool:,apple: -s -k "${keychain_password}" "${keychain}" >/dev/null
# codesign didn't find the identity when only its --keychain option named this
# keychain, so put the keychain on the search list.
security list-keychains -d user -s "${keychain}"

echo "CODESIGN_IDENTITY=${identity}" >>"${GITHUB_ENV:?}"
