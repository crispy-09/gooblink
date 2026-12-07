# Third-party licences

GoobLink itself is under the MIT licence (`LICENSE`). These are its **direct** dependencies, with the licence each declares in the copy used here (the module's `LICENSE` file for Go, `package.json` / the licence file for npm, the published POM for Maven). Their own dependencies are not listed; `go mod graph`, `npm ls --all` and `./gradlew :app:dependencies` show them.

## Go (`go.mod`)

| Module | Version | Licence |
| --- | --- | --- |
| `github.com/wailsapp/wails/v3` | v3.1.0 | MIT |
| `tinygo.org/x/bluetooth` | v0.17.0 | BSD-3-Clause |
| `github.com/zalando/go-keyring` | v0.2.8 | MIT |
| `golang.org/x/sys` | v0.48.0 | BSD-3-Clause |
| `goobkit/mediasource`, `goobkit/theme` (GoobKit, `../GoobKit/go`) | local | MIT |

## npm (`frontend/package.json`; versions from `package-lock.json`)

| Package | Version | Licence |
| --- | --- | --- |
| `@goobkit/ui` (GoobKit, `../GoobKit/ui`) | 0.1.0 | MIT |
| `@lucide/svelte` | 1.88.0 | ISC |
| `@wailsio/runtime` | 3.1.0 | MIT (declared in `package.json`; the package ships no licence file) |
| `svelte` (build) | 5.60.2 | MIT |
| `vite` (build) | 8.4.1 | MIT |
| `@sveltejs/vite-plugin-svelte` (build) | 7.3.3 | MIT |

## Android (`android/`)

| Dependency | Version | Licence |
| --- | --- | --- |
| Jetpack Compose (`compose-bom`; `ui`, `foundation`, `material3`, `ui-tooling-preview`) | BOM 2026.11.01 | Apache-2.0 |
| `androidx.activity:activity-compose` | 1.13.0 | Apache-2.0 |
| `androidx.core:core-ktx` | 1.19.1 | Apache-2.0 |
| Nothing Glyph Matrix SDK (`glyph-matrix-sdk-2.0.aar`, **not in this repository**: its licence doesn't allow redistribution, so you download it yourself, see `android/README.md`) | 2.0 | Proprietary: Nothing's "Glyph SDK End User License Agreement" (from the SDK's repository; the `.aar` itself carries no licence file) |
| `junit:junit` (tests) | 4.13.2 | EPL-1.0 |
| `org.robolectric:robolectric` (tests) | 4.18.1 | MIT |
| `androidx.compose.ui:ui-test-junit4`, `ui-test-manifest` (tests) | from the BOM | Apache-2.0 |

Build plugins: Android Gradle Plugin 9.5.3 and the Kotlin Compose compiler plugin 2.4.21 (both Apache-2.0); the Gradle wrapper (`gradle-wrapper.jar`, Apache-2.0).

## Code ported into this repository

`android/goobkit` contains ports whose licences are kept in `android/goobkit/licenses/`:

- `Icons.kt`: icon paths from [Lucide](https://lucide.dev), ISC (`lucide.txt`).
- `Hct.kt`, `Palette.kt`: from Google's [Material Color Utilities](https://github.com/material-foundation/material-color-utilities), Apache-2.0 (`material-color-utilities.txt`).
