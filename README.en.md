# FoldFly

[中文](README.md) | English

FoldFly is a paper-airplane workshop and flight simulator: pick real paper → fold classic plane designs step by step → launch → get flight results from a geometry-driven aerodynamic simulation.

## Standalone desktop app · 0.9.0 (build 13)

Open FoldFly.app to play offline. Godot 4.8 draws the workshop and flight scenes. The bundled Go library computes folds, simulates flight and manages local saves. Players need no separate engine, compiler or server.

Pick a plane in the hangar or start with the classic dart. The toolbar switches between day and night and can disable interface motion. The results chart plots altitude over time and marks the peak in orange.

## What actually works

- **Real paper and materials**: 7 paper sizes (A4 / A3 / A6 / A5 / B5 / Letter / square), GSM weights, and 8 material profiles; fold compatibility is pre-checked and material differences feed into crease setting and aerodynamic extraction.
- **Seven classic planes and fold sequences**: Classic Dart, Suzanne, Mach 5, Sky King, Zero Fighter and more, driven by `data/planes/*.json`; step-by-step folding, undo/redo, auto demo, crease dragging, and crease offsets entering geometry.
- **Geometry-driven aerodynamics and flight**: `internal/aero` computes mass, center of gravity, wing area, aspect ratio, etc. from folded geometry + paper weight (aerodynamic parameters are not hand-tuned); flight model v7, fold engine v6; wind/crosswind/gusts, launch angle/speed and trims (dihedral, winglet, trailing edge), and an optional 3D flight view (Godot SubViewport).
- **Gameplay and records**: free flight, daily challenges (distance / accuracy / duration with deterministic seeds and wind), flight history, and plane catalog.
- **Local persistence and safety**: `internal/platform/desktopstore` uses an exclusive OS `flock`, temp-file → `fsync` → verify → atomic replace → directory sync → read-back confirmation, identity/byte checks of main/backup/marker before and after confirmation barriers, backup rotation, corrupt-evidence archiving, a durable pending marker, and two explicit recovery choices (`Accept current` / `Restore backup`). Saves written by newer versions are opened read-only and downgrade writes are blocked. Tests use only private `0700` synthetic workspaces (`FOLDFLY_SAVE_DIR` / controlled `TMPDIR`) and never touch real user saves.
- **Three calibration anchors match in order of magnitude**: Suzanne 69.14 m, Mach 5 88 m (historical milestone 88.31 m), duration 27.9 s / 29.2 s (Sky King / Zero Fighter engineering approximation targeting the 2009 / 2010 milestones). Use `make calibrate-go` below. Formulas, coordinates and audits: [docs/AERO-FORMULAS.md](docs/AERO-FORMULAS.md), [docs/COORDINATES.md](docs/COORDINATES.md), [docs/AERO-VALIDATION.md](docs/AERO-VALIDATION.md), [docs/MATERIALS.md](docs/MATERIALS.md), [docs/FOLD-TOPOLOGY.md](docs/FOLD-TOPOLOGY.md), [docs/DESIGN.md](docs/DESIGN.md).

## Local build and test

On Apple Silicon, install Go 1.27.4 or later, Xcode command line tools, Godot 4.8 and its matching export templates. The bridge build uses a private patched copy of godot-go. See [desktop notes](godot/README.md) for import diagnostics and Windows targets.

```sh
make godot-bridge-macos
make godot-import-macos
make gate
make godot-dmg-macos
```

Run `make test` for Go tests or `make gate-go` to also run the geometry probe, calibration and 3D validation. On Apple Silicon, `make gate` adds native bridge, storage and playthrough tests. The exported app and `FoldFly-macOS-arm64-v0.9.0.dmg` are in `build/desktop-macos/`. Local ad hoc signing only. No Developer ID or notarization.

## Storage lock, recovery and migration notes

- **Transactions and locks**: only one writer may hold a save directory at a time, via an exclusive OS `flock`; the writer does temp file → `fsync` → atomic `rename` → directory sync → read-back confirmation. Readers/contenders open read-only and never delete, install transaction markers, archive, or modify the main or backup files.
- **Confirmation barrier**: `Save` / `AcceptCurrent` / `RestoreBackup` / `Recover` re-verify existence, identity and bytes of main, backup and pending marker around marker clear, archive, publish and rollback. Any mismatch freezes the store, preserves the external bytes and traceable archive, never reports `saved` / `recovered`, and never auto-overwrites. Against an external program that ignores the lock, arbitrary race atomicity cannot be guaranteed.
- **Pending recovery**: an unconfirmed transaction marker keeps the store frozen; the user must explicitly choose `Accept current` (verify the current main digest and accept) or `Restore backup` (restore the verified backup and archive the conflicting main), both preserving transaction evidence; a read-only instance cannot recover.
- **Newer-version saves**: when the main save's `schema` is higher than supported (currently schema 1), it opens read-only with a notice, writes nothing and archives nothing; write requests are explicitly refused ("downgrade write-back blocked"). Note: packages *older than* `v0.7.3` may, in the specific "future-schema main + valid backup" case, fall back to the backup and archive the future main as `.corrupt-*`; that is an old-package limitation and `0.7.3` blocks that path.
- **Scope of migration evidence**: verified only in isolated `0700` synthetic directories under `/tmp` for `v1.5.0`/`0.7.0`/`0.7.1`/`0.7.2`/`0.7.3` business-snapshot equivalence, byte-for-byte preservation of unknown keys, write-back/reopen/replay/backup rotation, the two explicit pending choices and future-schema blocking. `SIGKILL` was used to simulate abnormal termination and reopen — **not real power loss**; real power loss / filesystem corruption was not tested. Importing or overwriting real user saves requires separate authorization and is out of scope for this round.

## License

**There is no `LICENSE` file in the repository root.** No open-source license has been attached to this project yet; until the repository owner explicitly decides and adds a license file, no open-source license is granted (do not treat it as MIT, Apache-2.0 or any other license). This README does not invent a license.
