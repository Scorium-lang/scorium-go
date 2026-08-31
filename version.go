package scorium

// SCORIUM_LANGUAGE_VERSION is the Scorium language version this package
// implements and reports (scorium-spec §0), independent of this
// package's own module version.
const SCORIUM_LANGUAGE_VERSION = "0.2.1"

// PackageVersion is this module's own release version -- independent of
// SCORIUM_LANGUAGE_VERSION above, the same way scorium-rs's Cargo.toml
// version and scorium-js's package.json version are independent of the
// language version they implement. Bumped by hand for each release; the
// release workflow tags "v" + PackageVersion once this value changes
// (see CONTRIBUTING.md "Maintainer release process").
const PackageVersion = "0.1.0"
