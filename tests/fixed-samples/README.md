# Fixed flight samples

Independent of the frozen `tests/golden/v6` and `tests/golden/v7` fixtures. They were introduced on 2026-12-22 for the 2026-12-21 unified-solver task to compare entries and inputs without touching the existing golden gates or tolerances.

- `samples.json`: fixed inputs covering a normal fold, an asymmetric crease offset (`2:0`), varied angles/speeds/sheets/grammage, and boundary launches (75°, 28 m/s, crosswind ±4 m/s).
- `baseline-go.json`: Go `legacy-empirical-v7` summary recorded before the unification changes. It is a regression/cross-entry reference, not an independent physical oracle.

Run `make test` to compare the native flight results against `baseline-go.json` at the frozen tolerance of `1e-8`. For inspection, `go run ./cmd/tools/sim-samples` prints the current samples. Invalid launches are tested in `internal/aero` and `internal/flight`.

## W3 case matrix (2026-12-23)

42 baseline cases (`w3-<plane>-<paper>-<gsm>`: 7 planes × A4/A3 × 70/80/100 gsm at 20°/15mps) plus 14 deep cases (`w3deep-<plane>-asym|crosswind`). All run through the same pipeline; the Go baseline was regenerated for the whole set.

One known cross-implementation divergence is pinned, not hidden: `w3deep-nakamura-asym` differs between the Go kernel and the frozen TS by ~7.7e-2 m in distance. Root cause (verified by probes): after the `2:0` crease shift, the near-degenerate body-side outline unions differently — Go `geomunion.Merge` vs TS `polygonClipping.union` with snap retries — shifting `bodySideArea` (0.004588 vs 0.005002), `wettedArea`, and `bodyFrictionChord`. Extracted `mass/cg/span/wingArea` agree to the last bit. The Go output is the baseline of record (it is the production kernel); the TS number is retained here as the divergence witness. Do not relax the 1e-8 band to absorb it.
